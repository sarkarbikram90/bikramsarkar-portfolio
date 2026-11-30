variable "project_id" {
  type        = string
  description = "GCP project ID."
}

variable "region" {
  type        = string
  description = "GCP region for the KMS key ring."
  default     = "us-central1"
}

variable "name_prefix" {
  type        = string
  description = "Resource naming prefix."
  default     = "portfolio"
}

variable "ci_service_account_email" {
  type        = string
  description = "GitHub Actions CI service account granted KMS signing and Container Analysis note attach rights."
}

variable "infrastructure_image_allowlist" {
  type        = list(string)
  description = "Pinned third-party cluster infrastructure image patterns exempt from custom CI attestation."
  default = [
    "quay.io/argoproj/argocd:v2.*",
    "public.ecr.aws/docker/library/redis:7.*",
    "docker.io/nginx/nginx-prometheus-exporter:1.4.1",
    "nginx/nginx-prometheus-exporter:1.4.1"
  ]
}

variable "labels" {
  type        = map(string)
  description = "Resource labels."
  default = {
    managed-by = "terraform"
    project    = "portfolio-ops"
  }
}
