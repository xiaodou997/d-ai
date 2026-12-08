-- Use psql -X -v window_start=... -v window_end=... -f performance_baseline.sql.
-- All queries share one snapshot. Missing execution details are reported, not
-- assigned a zero duration or inferred to be an upstream or permission failure.
\set ON_ERROR_STOP on
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL statement_timeout = '30s';
SET LOCAL lock_timeout = '1s';
SET LOCAL TIME ZONE 'UTC';

WITH sample AS (
    SELECT coalesce(r.end_reason, 'details_expired') AS outcome,
           s.dimensions->>'request_source' AS source,
           s.dimensions->>'stream' AS streamed,
           (s.dimensions->>'request_total_ms')::bigint AS total_ms,
           (s.dimensions->>'request_setup_ms')::bigint AS setup_ms,
           (s.dimensions->>'first_token_latency_ms')::bigint AS final_attempt_first_ms,
           (s.dimensions->>'first_response_byte_ms')::bigint AS first_byte_ms
    FROM bill_settlements s
    LEFT JOIN ai_requests r USING (created_at, request_id)
    WHERE s.created_at >= :'window_start'::timestamptz AND s.created_at < :'window_end'::timestamptz
)
SELECT source, streamed, outcome, count(*) AS requests,
       count(*) FILTER (WHERE total_ms > 0) AS positive_total_samples,
       percentile_disc(ARRAY[0.5,0.95,0.99]) WITHIN GROUP (ORDER BY total_ms) FILTER (WHERE total_ms > 0) AS total_ms_p50_p95_p99,
       percentile_disc(0.95) WITHIN GROUP (ORDER BY setup_ms) FILTER (WHERE setup_ms IS NOT NULL) AS setup_ms_p95,
       percentile_disc(0.95) WITHIN GROUP (ORDER BY final_attempt_first_ms) FILTER (WHERE final_attempt_first_ms > 0) AS final_attempt_first_ms_p95,
       percentile_disc(0.95) WITHIN GROUP (ORDER BY first_byte_ms) FILTER (WHERE first_byte_ms > 0) AS gateway_first_byte_ms_p95
FROM sample GROUP BY source, streamed, outcome ORDER BY requests DESC;

-- This counts only retained typed errors. A routing refusal can be correct.
SELECT e.stage, e.code, count(*) AS requests, count(DISTINCT s.tenant_id) AS affected_tenants
FROM ai_request_errors e JOIN bill_settlements s USING (created_at, request_id)
WHERE e.created_at >= :'window_start'::timestamptz AND e.created_at < :'window_end'::timestamptz
GROUP BY e.stage, e.code ORDER BY requests DESC;

-- The gate is global, including older partitions outside the sample window.
SELECT count(*) FILTER (WHERE state='pending') AS pending,
       count(*) FILTER (WHERE state='review') AS review,
       max(now()-sealed_at) FILTER (WHERE state='pending') AS oldest_pending_age
FROM bill_settlements WHERE state IN ('pending','review');
COMMIT;
