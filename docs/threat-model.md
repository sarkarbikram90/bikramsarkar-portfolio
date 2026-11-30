# PortfolioOps — Threat Model & Trust Boundaries

## 1. System Trust Boundaries

```mermaid
flowchart LR
    subgraph TB1["Untrusted: Public Internet"]
        User["Browser Visitor"]
        Attacker["Bot / Scanner"]
    end

    subgraph TB2["Edge Boundary: GCP Global Load Balancing"]
        GW["GKE Gateway (HTTPS 443 + 301 Redirect)\nCertificate Manager TLS"]
    end

    subgraph TB3["Cluster Boundary: Private GKE Autopilot (us-central1)"]
        subgraph NS1["Namespace: portfolio"]
            Web["Nginx Portfolio\nUID 10101 · ReadOnlyFS · Zero Egress\nStrict Zero-unsafe-inline CSP"]
            API["Go analytics-api\nUID 65532 · Distroless · O(1) LRU Limiter\nRight-to-Left GCLB XFF · Origin Check"]
        end
        subgraph NS2["Namespace: argocd"]
            Argo["Lean Argo CD\nClusterIP TLS Only · Scoped AppProject"]
        end
    end

    subgraph TB4["GCP Data & Control Plane"]
        AR["Artifact Registry\nImmutable Tags · Repo-Scoped IAM"]
        PS["Pub/Sub Topic + Monitored DLQ"]
        BQ["BigQuery\nPartitioned · Zero PII"]
        MON["Cloud Monitoring & Trace"]
    end

    subgraph TB5["Supply Chain: GitHub"]
        GH["GitHub Actions (SHA-Pinned)\nOIDC WIF (main-only) · Cosign · Trivy · Syft"]
    end

    User & Attacker --> GW
    GW -->|"/"| Web
    GW -->|"/api/*"| API
    API -->|"Workload Identity\npubsub.publisher only"| PS
    PS -->|"Native BQ Sub"| BQ
    API -.->|"OTLP"| MON
    GH -->|"WIF: artifactregistry.writer only"| AR
    GH -->|"Promotion PR (@sha256)"| Argo
    Argo -->|"Reconciles"| NS1
```

## 2. STRIDE Threat Analysis

| Category | Threat Scenario | Implemented Control | Location | Residual Risk / Next Hardening |
| --- | --- | --- | --- | --- |
| **Spoofing** | Forged GitHub CI token pushes malicious image to Artifact Registry | Workload Identity Federation restricted at **both** the OIDC provider `attribute_condition` and the IAM `principalSet` (`attribute.repository_ref`) to `sarkarbikram90/bikramsarkar-portfolio:refs/heads/main`; zero static keys | [workload-identity-github/main.tf](../infra/terraform/modules/workload-identity-github/main.tf) | Enforce GitHub branch ruleset + required CI checks on `main` |
| **Spoofing** | Cross-site or spoofed-IP beacon pollution against `POST /api/v1/events` | Right-to-left GCLB `X-Forwarded-For` hop parsing (`TRUSTED_PROXY_HOPS=2` + `net.ParseIP`), `Sec-Fetch-Site: cross-site` blocking, `ALLOWED_ORIGINS` allowlist, strict ISO-3166 country header sanitization, and trailing-JSON rejection | [privacy.go](../services/analytics-api/internal/privacy/privacy.go), [handler.go](../services/analytics-api/internal/handler/handler.go) | Attach Cloud Armor Standard WAF/rate-limiting if public traffic scales beyond personal portfolio volume |
| **Tampering** | Compromised container image deployed to GKE | Immutable tags in Artifact Registry, `@sha256` digest pinning in GitOps values, Cosign keyless OIDC signing + SPDX SBOM attestation, **GKE Binary Authorization (`ENFORCED_BLOCK_AND_AUDIT_LOG`)** backed by Cloud KMS asymmetric attestor with version-pinned infra allowlist, and **40-char SHA-pinned GitHub Actions** | [release.yaml](../.github/workflows/release.yaml), [binary-authorization/main.tf](../infra/terraform/modules/binary-authorization/main.tf), [artifact-registry/main.tf](../infra/terraform/modules/artifact-registry/main.tf) | Periodically rotate KMS signing key version and audit the 4-entry infrastructure image allowlist |
| **Tampering** | XSS or script injection in browser frontend | Zero inline `<script>` / `<style>` blocks; strict `Content-Security-Policy` (`script-src 'self'; style-src 'self' https://fonts.googleapis.com`), `Cross-Origin-Opener-Policy: same-origin`, `Cross-Origin-Resource-Policy: same-origin`, `X-Frame-Options: DENY`, verified in CI smoke tests | [security-headers.conf](../deploy/docker/nginx/security-headers.conf), [ci.yaml](../.github/workflows/ci.yaml) | Self-host Inter/JetBrains Mono fonts if eliminating external font CDN requests is ever required |
| **Tampering** | Unauthorized manual cluster mutation (`kubectl edit`) | Argo CD `selfHeal: true` + `prune: true`; CI publisher SA has **zero** GKE IAM permissions; `master_authorized_networks_config` restricts API server access | [portfolio-app.yaml](../deploy/gitops/envs/prod/apps/portfolio-app.yaml), [gke-autopilot/main.tf](../infra/terraform/modules/gke-autopilot/main.tf) | Add GCP Audit Log alert on direct `kubectl` write verbs in `portfolio` namespace |
| **Repudiation** | Inability to trace who deployed a change or correlate logs with traces | Signed Git commits / promotion PRs; OCI revision labels + Sigstore Rekor transparency log; GCP-native `logging.googleapis.com/trace` structured Nginx logs; OTel trace-correlated JSON logs in Go | [release.yaml](../.github/workflows/release.yaml), [nginx.conf](../deploy/docker/nginx/nginx.conf), [handler.go](../services/analytics-api/internal/handler/handler.go) | Retain Cloud Audit Logs in a dedicated log bucket if compliance retention > 30d is needed |
| **Information Disclosure** | Leaked secrets in Git/Terraform/Cloud Run or PII stored in analytics | Gitleaks full-history CI gate; digest webhook stored in **Google Secret Manager** (`secret_key_ref`); daily-rotating HMAC salt (`SessionID`, optional shared K8s secret or ephemeral in-memory); raw IPs never logged or stored; referrer paths/queries stripped; `Cache-Control: no-store` on API responses | [ci.yaml](../.github/workflows/ci.yaml), [digest-scheduler/main.tf](../infra/terraform/modules/digest-scheduler/main.tf), [privacy.go](../services/analytics-api/internal/privacy/privacy.go) | Periodically audit BigQuery schema before adding new event fields |
| **Information Disclosure** | Public exposure of Argo CD admin UI or Nginx metrics | Argo CD served over TLS on internal `ClusterIP` only (`kubectl port-forward`); Nginx `/stub_status` bound to `127.0.0.1:8081`; port `9113` `NetworkPolicy` restricted strictly to `gmp-system` | [values-lean.yaml](../deploy/gitops/bootstrap/argocd/values-lean.yaml), [networkpolicy.yaml](../deploy/charts/portfolio/templates/networkpolicy.yaml) | Add SSO (OIDC) if multiple operators ever manage the cluster |
| **Denial of Service** | Memory exhaustion, payload flood, or silent pipeline backpressure | Hard-capped O(1) LRU per-IP token bucket (`maxEntries=10000`), `http.MaxBytesReader` (`2 KiB`), pinned `worker_processes 1` in Nginx, panic recovery middleware, Pub/Sub DLQ backlog alert + runbook, and GCP billing budget (`50%`/`80%`/`100%`) | [limiter.go](../services/analytics-api/internal/ratelimit/limiter.go), [nginx.conf](../deploy/docker/nginx/nginx.conf), [observability/main.tf](../infra/terraform/modules/observability/main.tf) | Attach Cloud Armor Standard edge rate-limiting policy if traffic grows beyond personal portfolio scale |
| **Elevation of Privilege** | Container escape or lateral movement from compromised pod | Non-root UIDs `> 10000` (`10101` Nginx, `65532` distroless Go), `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `seccompProfile: RuntimeDefault`, `automountServiceAccountToken: false`, dedicated GKE node SA with repository-scoped AR reader IAM, default-deny egress on Nginx, scoped Argo CD `AppProject`, and enforced Binary Authorization | [Dockerfile](../deploy/docker/Dockerfile), [services/analytics-api/Dockerfile](../services/analytics-api/Dockerfile), [gke-autopilot/main.tf](../infra/terraform/modules/gke-autopilot/main.tf), [project-portfolio.yaml](../deploy/gitops/bootstrap/argocd/project-portfolio.yaml) | Enable GKE Autopilot confidential nodes if handling regulated customer workloads |
