-- PortfolioOps — Sample BigQuery Analytics Queries
-- Table: `<PROJECT_ID>.portfolio_analytics.visitor_events`
-- Note: All queries filter on the DAY-partitioned `timestamp` column to minimize bytes scanned.

-- 1. Daily visitor summary (last 30 days)
SELECT
  DATE(timestamp, 'UTC') AS visit_date,
  COUNTIF(event_type = 'page_view') AS page_views,
  COUNT(DISTINCT session_id) AS approx_unique_visitors,
  COUNTIF(event_type = 'resume_download') AS resume_downloads,
  COUNTIF(event_type = 'outbound_click') AS outbound_clicks
FROM `portfolio_analytics.visitor_events`
WHERE timestamp >= TIMESTAMP_SUB(CURRENT_TIMESTAMP(), INTERVAL 30 DAY)
GROUP BY visit_date
ORDER BY visit_date DESC;

-- 2. Top referral domains (last 14 days)
SELECT
  COALESCE(referrer_domain, 'direct') AS referrer_domain,
  COUNT(*) AS events,
  COUNT(DISTINCT session_id) AS approx_unique_visitors
FROM `portfolio_analytics.visitor_events`
WHERE timestamp >= TIMESTAMP_SUB(CURRENT_TIMESTAMP(), INTERVAL 14 DAY)
  AND event_type = 'page_view'
GROUP BY referrer_domain
ORDER BY approx_unique_visitors DESC
LIMIT 20;

-- 3. Device category breakdown (last 30 days)
SELECT
  device_category,
  COUNT(*) AS page_views,
  ROUND(100.0 * COUNT(*) / SUM(COUNT(*)) OVER (), 2) AS pct_share
FROM `portfolio_analytics.visitor_events`
WHERE timestamp >= TIMESTAMP_SUB(CURRENT_TIMESTAMP(), INTERVAL 30 DAY)
  AND event_type = 'page_view'
GROUP BY device_category
ORDER BY page_views DESC;

-- 4. Hourly traffic anomaly detection (last 24h vs clean 0-filled 7-day baseline excluding last 24h)
WITH anchor AS (
  SELECT TIMESTAMP_TRUNC(CURRENT_TIMESTAMP(), HOUR) AS current_hour
),
baseline_hours AS (
  SELECT h AS hour_bucket
  FROM anchor,
  UNNEST(GENERATE_TIMESTAMP_ARRAY(
    TIMESTAMP_SUB(current_hour, INTERVAL 192 HOUR), -- -8d
    TIMESTAMP_SUB(current_hour, INTERVAL 25 HOUR),  -- -24h exclusive
    INTERVAL 1 HOUR
  )) AS h
),
baseline_counts AS (
  SELECT
    TIMESTAMP_TRUNC(timestamp, HOUR) AS hour_bucket,
    COUNT(*) AS views
  FROM `portfolio_analytics.visitor_events`, anchor
  WHERE timestamp >= TIMESTAMP_SUB(current_hour, INTERVAL 192 HOUR)
    AND timestamp < TIMESTAMP_SUB(current_hour, INTERVAL 24 HOUR)
    AND event_type = 'page_view'
  GROUP BY hour_bucket
),
baseline AS (
  SELECT
    AVG(COALESCE(bc.views, 0)) AS avg_hourly_views,
    STDDEV_POP(COALESCE(bc.views, 0)) AS stddev_hourly_views
  FROM baseline_hours bh
  LEFT JOIN baseline_counts bc ON bh.hour_bucket = bc.hour_bucket
),
recent_24h AS (
  SELECT
    TIMESTAMP_TRUNC(timestamp, HOUR) AS hour_bucket,
    COUNT(*) AS views
  FROM `portfolio_analytics.visitor_events`, anchor
  WHERE timestamp >= TIMESTAMP_SUB(current_hour, INTERVAL 24 HOUR)
    AND event_type = 'page_view'
  GROUP BY hour_bucket
)
SELECT
  r.hour_bucket,
  r.views,
  ROUND(b.avg_hourly_views, 2) AS baseline_avg,
  ROUND(b.stddev_hourly_views, 2) AS baseline_stddev,
  r.views >= 10 AND r.views > (b.avg_hourly_views + 3 * b.stddev_hourly_views) AS is_anomaly
FROM recent_24h r
CROSS JOIN baseline b
ORDER BY r.hour_bucket DESC;

-- 5. Top outbound clicks & resume conversion rate (last 30 days)
SELECT
  page_path AS outbound_target,
  COUNT(*) AS clicks,
  COUNT(DISTINCT session_id) AS unique_clickers
FROM `portfolio_analytics.visitor_events`
WHERE timestamp >= TIMESTAMP_SUB(CURRENT_TIMESTAMP(), INTERVAL 30 DAY)
  AND event_type = 'outbound_click'
GROUP BY outbound_target
ORDER BY clicks DESC
LIMIT 20;
