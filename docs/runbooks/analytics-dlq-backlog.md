# Runbook: Analytics Pub/Sub DLQ Backlog

## Trigger
- **Alert**: `[Warning] PortfolioOps Analytics Pub/Sub DLQ Backlog`
- **Condition**: `pubsub.googleapis.com/subscription/num_undelivered_messages > 0` for `5m` on `portfolio-visitor-events-dlq-sub`.

## Impact
Visitor analytics events are not landing in BigQuery (`portfolio_analytics.visitor_events`). Public portfolio availability (`bikramsarkar.space`) is **unaffected**.

## Triage Steps
1. **Inspect Dead-Letter Messages** (peek without acking first):
   ```bash
   gcloud pubsub subscriptions pull portfolio-visitor-events-dlq-sub --limit=5 --format=json
   ```
2. **Check Native BigQuery Subscription State**:
   ```bash
   gcloud pubsub subscriptions describe portfolio-visitor-events-bq-sink
   ```
   Verify `state == ACTIVE` and check `bigqueryConfig.state` for schema mismatch or IAM permission errors.
3. **Check `analytics-api` Schema & Logs**:
   ```bash
   kubectl -n portfolio logs -l app.kubernetes.io/name=analytics-api --tail=100
   ```
   Confirm published JSON fields match the BigQuery table schema (`event_id`, `event_type`, `timestamp`, `page_path`, `referrer_domain`, `session_id`, `device_category`, `country_hint`).
4. **Verify Pub/Sub Service Agent IAM**:
   Confirm `service-<PROJECT_NUMBER>@gcp-sa-pubsub.iam.gserviceaccount.com` still holds `roles/bigquery.dataEditor` and `roles/bigquery.metadataViewer` on `visitor_events`.

## Mitigation & Recovery
- If caused by a schema regression in `analytics-api`, roll back via GitOps revert PR on `deploy/gitops/envs/prod/values-analytics-api.yaml`.
- If caused by transient BigQuery IAM drift, run `terraform apply` on `infra/terraform/environments/prod`.
- After verifying live events stream cleanly into BigQuery, drain or replay the DLQ messages and confirm the alert clears.
