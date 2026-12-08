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
       percentile_disc(0.95) WITHIN GROUP (ORDER BY first_byte_ms) FILTER (WHERE first_byte_ms > 0) AS gateway_first_byte_ms_p95,
       count(*) FILTER (WHERE final_attempt_first_ms > 0) AS final_attempt_first_samples,
       percentile_disc(0.99) WITHIN GROUP (ORDER BY final_attempt_first_ms) FILTER (WHERE final_attempt_first_ms > 0) AS final_attempt_first_ms_p99,
       count(*) FILTER (WHERE first_byte_ms > 0) AS gateway_first_byte_samples,
       percentile_disc(0.99) WITHIN GROUP (ORDER BY first_byte_ms) FILTER (WHERE first_byte_ms > 0) AS gateway_first_byte_ms_p99
FROM sample GROUP BY source, streamed, outcome ORDER BY requests DESC;

-- This counts only retained typed errors. A routing refusal can be correct.
SELECT e.stage, e.code, count(*) AS requests, count(DISTINCT s.tenant_id) AS affected_tenants
FROM ai_request_errors e JOIN bill_settlements s USING (created_at, request_id)
WHERE e.created_at >= :'window_start'::timestamptz AND e.created_at < :'window_end'::timestamptz
GROUP BY e.stage, e.code ORDER BY requests DESC;

-- Measure the duration of earlier actual attempts, separately from the final
-- attempt. An absent attempt partition, gap or missing timing is not zero.
-- Classify by the last retained send; this does not reveal how many routes
-- were considered or whether an account had a capacity limit at that time.
WITH sends AS (
    SELECT created_at, request_id, ordinal, upstream_kind, stream,
           (facts->>'TotalMs')::bigint AS duration_ms,
           max(ordinal) OVER (PARTITION BY created_at, request_id) AS last_ordinal
    FROM ai_request_attempts
    WHERE created_at >= :'window_start'::timestamptz AND created_at < :'window_end'::timestamptz AND ordinal > 0
), per_request AS (
    SELECT max(upstream_kind) FILTER (WHERE ordinal=last_ordinal) AS last_kind,
           bool_or(stream) FILTER (WHERE ordinal=last_ordinal) AS streamed,
           max(last_ordinal) AS last_send,
           CASE WHEN max(last_ordinal)>1
                  AND count(*) FILTER (WHERE ordinal<last_ordinal AND duration_ms>0)=max(last_ordinal)-1
                THEN sum(duration_ms) FILTER (WHERE ordinal<last_ordinal) END AS prior_ms
    FROM sends GROUP BY created_at,request_id
)
SELECT COALESCE(last_kind,'unknown') AS last_retained_upstream_kind, streamed,
       count(*) AS requests_with_sends, count(*) FILTER (WHERE last_send>1) AS requests_with_retry_evidence,
       count(prior_ms) AS complete_prior_timing_samples,
       percentile_disc(ARRAY[0.5,0.95,0.99]) WITHIN GROUP (ORDER BY prior_ms)
           FILTER (WHERE prior_ms IS NOT NULL) AS prior_attempts_ms_p50_p95_p99
FROM per_request GROUP BY last_kind,streamed ORDER BY requests_with_sends DESC;

-- Instantaneous sample of registered, unsealed work, oldest live leases
-- first. Registration prices precede credential expansion. This measures
-- priced candidate keys, not the final number of credential/health checks.
WITH live AS MATERIALIZED (
    SELECT request_id, registered_at FROM ai_request_keys
    WHERE sealed_at IS NULL AND lease_until>now() ORDER BY lease_until LIMIT 256
), sizes AS (
    SELECT CASE WHEN jsonb_typeof(r.facts->'pricing')='object' THEN
        (SELECT count(*) FROM jsonb_object_keys(r.facts->'pricing')) END AS candidates
    FROM live LEFT JOIN ai_requests r ON r.request_id=live.request_id AND r.created_at=live.registered_at
)
SELECT count(*) AS sampled_live_registrations, count(candidates) AS registrations_with_price_map,
       percentile_disc(ARRAY[0.5,0.95,0.99]) WITHIN GROUP (ORDER BY candidates)
           FILTER (WHERE candidates IS NOT NULL) AS priced_candidates_p50_p95_p99
FROM sizes;

-- The gate is global, including older partitions outside the sample window.
SELECT count(*) FILTER (WHERE state='pending') AS pending,
       count(*) FILTER (WHERE state='review') AS review,
       max(now()-sealed_at) FILTER (WHERE state='pending') AS oldest_pending_age
FROM bill_settlements WHERE state IN ('pending','review');

-- Open cash obligations by payer, before posting. Never net across accounts
-- or add tenant and retail obligations. Missing balance rows are unknown.
WITH payer AS (
    SELECT s.tenant_id, x.kind, x.account_id, sum(x.due) AS due
    FROM bill_settlements s
    CROSS JOIN LATERAL (VALUES (1,s.tenant_id,s.tenant_due),(2,s.user_id,s.user_due)) x(kind,account_id,due)
    WHERE s.state IN ('pending','review') AND x.due > 0
    GROUP BY s.tenant_id, x.kind, x.account_id
)
SELECT CASE p.kind WHEN 1 THEN 'tenant' ELSE 'user' END AS payer_kind,
       count(*) AS accounts_with_open_due, sum(p.due) AS open_due_micro,
       count(*) FILTER (WHERE a.account_id IS NULL) AS missing_accounts,
       COALESCE(sum(p.due) FILTER (WHERE a.account_id IS NULL),0) AS due_without_balance_row_micro,
       COALESCE(sum(GREATEST(p.due-GREATEST(a.balance_micro,0),0))
                FILTER (WHERE a.account_id IS NOT NULL),0) AS known_uncovered_micro
FROM payer p LEFT JOIN bill_accounts a ON a.account_id=p.account_id
    AND a.tenant_id=p.tenant_id AND a.account_kind=p.kind
GROUP BY p.kind ORDER BY p.kind;
COMMIT;
