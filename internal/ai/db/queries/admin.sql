-- ============================================================================
-- Upstream Account CRUD (一个供应商账号 + 一把 API Key)
-- ============================================================================

-- name: CreateUpstreamAccount :one
INSERT INTO ai_upstream_accounts (
  name,
  description,
  tenant_display_name,
  tenant_access_mode,
  api_key_ciphertext,
  concurrency_limit,
  price_book_id,
  tenant_multiplier,
  status
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING
  id,
  name,
  description,
  tenant_display_name,
  tenant_access_mode,
  concurrency_limit,
  price_book_id,
  tenant_multiplier,
  status,
  invalid_reason,
  invalid_at,
  created_at,
  updated_at;

-- name: ListUpstreamAccounts :many
SELECT
  id,
  name,
  description,
  tenant_display_name,
  tenant_access_mode,
  concurrency_limit,
  price_book_id,
  tenant_multiplier,
  status,
  invalid_reason,
  invalid_at,
  created_at,
  updated_at
FROM ai_upstream_accounts
ORDER BY name ASC;

-- name: GetUpstreamAccount :one
SELECT
  id,
  name,
  description,
  tenant_display_name,
  tenant_access_mode,
  api_key_ciphertext,
  concurrency_limit,
  price_book_id,
  tenant_multiplier,
  status,
  invalid_reason,
  invalid_at,
  created_at,
  updated_at
FROM ai_upstream_accounts
WHERE id = $1;

-- name: UpdateUpstreamAccount :one
UPDATE ai_upstream_accounts
SET name = $2,
    description = $3,
    tenant_display_name = $4,
    tenant_access_mode = $5,
    api_key_ciphertext = $6,
    concurrency_limit = $7,
    price_book_id = $8,
    tenant_multiplier = $9,
    status = $10,
    invalid_reason = CASE WHEN $10 = 'invalid' THEN invalid_reason ELSE '' END,
    invalid_at = CASE WHEN $10 = 'invalid' THEN invalid_at ELSE NULL END,
    updated_at = now()
WHERE id = $1
RETURNING
  id,
  name,
  description,
  tenant_display_name,
  tenant_access_mode,
  concurrency_limit,
  price_book_id,
  tenant_multiplier,
  status,
  invalid_reason,
  invalid_at,
  created_at,
  updated_at;

-- name: UpdateUpstreamAccountStatus :one
UPDATE ai_upstream_accounts
SET status = $2,
    invalid_reason = '',
    invalid_at = NULL,
    updated_at = now()
WHERE id = $1
RETURNING
  id,
  name,
  description,
  tenant_display_name,
  tenant_access_mode,
  concurrency_limit,
  price_book_id,
  tenant_multiplier,
  status,
  invalid_reason,
  invalid_at,
  created_at,
  updated_at;

-- name: MarkUpstreamAccountInvalid :one
UPDATE ai_upstream_accounts
SET status = CASE WHEN status = 'disabled' THEN status ELSE 'invalid' END,
    invalid_reason = CASE WHEN status = 'disabled' THEN invalid_reason ELSE $2 END,
    invalid_at = CASE WHEN status = 'disabled' THEN invalid_at ELSE now() END,
    updated_at = now()
WHERE id = $1
RETURNING
  id,
  name,
  description,
  tenant_display_name,
  tenant_access_mode,
  concurrency_limit,
  price_book_id,
  tenant_multiplier,
  status,
  invalid_reason,
  invalid_at,
  created_at,
  updated_at;

-- name: DeleteUpstreamAccount :exec
DELETE FROM ai_upstream_accounts WHERE id = $1;

-- ============================================================================
-- Upstream Account Endpoint CRUD
-- ============================================================================

-- name: ListAllUpstreamAccountEndpoints :many
SELECT id, account_id, api_format, base_url, path_override, auth_scheme,
       auth_header, extra_headers, status, health_status, last_error,
       last_checked_at, created_at, updated_at
FROM ai_upstream_account_endpoints
ORDER BY account_id, api_format;

-- name: ListUpstreamAccountEndpoints :many
SELECT id, account_id, api_format, base_url, path_override, auth_scheme,
       auth_header, extra_headers, status, health_status, last_error,
       last_checked_at, created_at, updated_at
FROM ai_upstream_account_endpoints
WHERE account_id = $1
ORDER BY api_format ASC;

-- name: GetUpstreamAccountEndpoint :one
SELECT id, account_id, api_format, base_url, path_override, auth_scheme,
       auth_header, extra_headers, status, health_status, last_error,
       last_checked_at, created_at, updated_at
FROM ai_upstream_account_endpoints
WHERE id = $1 AND account_id = $2;

-- name: CreateUpstreamAccountEndpoint :one
INSERT INTO ai_upstream_account_endpoints (
  account_id, api_format, base_url, path_override, auth_scheme, auth_header,
  extra_headers, status
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, account_id, api_format, base_url, path_override, auth_scheme,
          auth_header, extra_headers, status, health_status, last_error,
          last_checked_at, created_at, updated_at;

-- name: UpdateUpstreamAccountEndpoint :one
UPDATE ai_upstream_account_endpoints
SET api_format = $3,
    base_url = $4,
    path_override = $5,
    auth_scheme = $6,
    auth_header = $7,
    extra_headers = $8,
    status = $9,
    health_status = 'unknown',
    last_error = '',
    last_checked_at = NULL,
    updated_at = now()
WHERE id = $1 AND account_id = $2
RETURNING id, account_id, api_format, base_url, path_override, auth_scheme,
          auth_header, extra_headers, status, health_status, last_error,
          last_checked_at, created_at, updated_at;

-- name: UpdateUpstreamAccountEndpointHealth :one
UPDATE ai_upstream_account_endpoints
SET health_status = $3,
    last_error = $4,
    last_checked_at = now(),
    updated_at = now()
WHERE id = $1 AND account_id = $2
RETURNING id, account_id, api_format, base_url, path_override, auth_scheme,
          auth_header, extra_headers, status, health_status, last_error,
          last_checked_at, created_at, updated_at;

-- name: DeleteUpstreamAccountEndpoint :execrows
DELETE FROM ai_upstream_account_endpoints WHERE id = $1 AND account_id = $2;

-- ============================================================================
-- Group Target CRUD (分组 → 上游目标 直连关联；替代 Group Route)
-- 目标多态：target_kind + target_id。绑定即上架；候选/调度见运行时。
-- ============================================================================

-- name: AddGroupTarget :one
INSERT INTO ai_group_targets (
  group_id,
  target_kind,
  target_id,
  priority,
  status
) SELECT
  sqlc.arg(group_id), sqlc.arg(target_kind), sqlc.arg(target_id),
  sqlc.arg(priority), sqlc.arg(status)
FROM ai_groups g
WHERE g.id = sqlc.arg(group_id) AND g.tenant_id = sqlc.arg(tenant_id)
  AND EXISTS (
    SELECT 1
    FROM ai_upstream_resources r
    WHERE r.resource_kind = sqlc.arg(target_kind)
      AND r.id = sqlc.arg(target_id)
      AND (
        r.tenant_access_mode = 'public'
        OR EXISTS (
          SELECT 1 FROM ai_upstream_resource_tenant_policies rg
          WHERE rg.resource_kind = r.resource_kind
            AND rg.resource_id = r.id
            AND rg.tenant_id = g.tenant_id
            AND rg.access_granted
        )
      )
  )
RETURNING
  id,
  group_id,
  target_kind,
  target_id,
  priority,
  status,
  created_at,
  updated_at;

-- name: UpdateGroupTarget :one
-- priority 传 NULL 时保留原值（partial update 语义）。
UPDATE ai_group_targets AS gt
SET status = sqlc.arg(status),
    priority = COALESCE(sqlc.narg(priority), gt.priority),
    updated_at = now()
WHERE gt.id = sqlc.arg(id)
  AND EXISTS (
    SELECT 1 FROM ai_groups g
    WHERE g.id = gt.group_id AND g.tenant_id = sqlc.arg(tenant_id)
  )
RETURNING
  id,
  group_id,
  target_kind,
  target_id,
  priority,
  status,
  created_at,
  updated_at;

-- name: DeleteGroupTarget :exec
DELETE FROM ai_group_targets gt
WHERE gt.id = $1
  AND EXISTS (SELECT 1 FROM ai_groups g WHERE g.id = gt.group_id AND g.tenant_id = $2);

-- name: ListGroupTargets :many
-- 某分组关联的全部上游目标（账号或池），附目标展示信息；同组内按人工优先级排序。
SELECT
  gt.id,
  gt.group_id,
  gt.target_kind,
  gt.target_id,
  gt.priority,
  gt.status,
  gt.created_at,
  gt.updated_at,
  COALESCE(a.tenant_display_name, '')  AS account_name,
  CASE WHEN a.id IS NOT NULL THEN ARRAY(
    SELECT ae.api_format
    FROM ai_upstream_account_endpoints ae
    WHERE ae.account_id = a.id AND ae.status = 'active'
    ORDER BY ae.api_format
  ) WHEN cp.id IS NOT NULL THEN ARRAY[CASE
    WHEN cp.fixed_provider_type = 'codex' THEN 'openai_responses'
    WHEN cp.fixed_provider_type = 'claude_oauth' THEN 'anthropic_messages'
    WHEN cp.fixed_provider_type IN ('gemini_cli', 'antigravity') THEN 'gemini_generate'
    ELSE 'openai_chat'
  END] ELSE ARRAY[]::text[] END AS api_formats,
  COALESCE(cp.tenant_display_name, '') AS pool_name,
  COALESCE(cp.fixed_provider_type, '') AS fixed_provider_type
FROM ai_group_targets gt
LEFT JOIN ai_upstream_accounts a
  ON gt.target_kind = 'direct_upstream' AND a.id = gt.target_id
LEFT JOIN ai_credential_pools cp
  ON gt.target_kind = 'oauth_pool' AND cp.id = gt.target_id
WHERE gt.group_id = $2
  AND EXISTS (SELECT 1 FROM ai_groups g WHERE g.id = gt.group_id AND g.tenant_id = $1)
ORDER BY gt.priority ASC, account_name ASC, pool_name ASC, gt.id ASC;

-- name: ListGroupModels :many
-- 分组对外可售模型 = 该组售价价格表 entries 去重 by model_code。
SELECT DISTINCT
  e.model_code,
  e.capability_type
FROM ai_groups g
JOIN ai_price_book_entries e ON e.price_book_id = g.retail_price_book_id
WHERE g.id = $2 AND g.tenant_id = $1
ORDER BY e.model_code ASC;

-- ============================================================================
-- Group CRUD (分组)
-- ============================================================================

-- name: CreateGroup :one
INSERT INTO ai_groups (
  tenant_id,
  name,
  description,
  retail_price_book_id,
  default_user_multiplier,
  user_default_visible,
  allow_protocol_conversion,
  route_policy,
  sort_order,
  status
) VALUES (
  sqlc.arg('tenant_id')::text,
  sqlc.arg('name')::text,
  sqlc.arg('description')::text,
  (
    SELECT pb.id
    FROM ai_price_books pb
    WHERE pb.id = sqlc.arg('retail_price_book_id')::uuid
      AND pb.status = 'active'
      AND (
        pb.owner_type = 'platform'
        OR (pb.owner_type = 'tenant' AND pb.owner_tenant_id = sqlc.arg('tenant_id')::text)
      )
  ),
  sqlc.arg('default_user_multiplier')::numeric,
  sqlc.arg('user_default_visible')::boolean,
  sqlc.arg('allow_protocol_conversion')::boolean,
  sqlc.arg('route_policy')::text,
  sqlc.arg('sort_order')::integer,
  sqlc.arg('status')::text
)
RETURNING
  id, tenant_id, name, description, retail_price_book_id, default_user_multiplier,
  user_default_visible, allow_protocol_conversion,
  route_policy, route_policy_version,
  sort_order, status, created_at, updated_at;

-- name: ListGroups :many
SELECT
  g.id, g.tenant_id, g.name, g.description, g.retail_price_book_id, g.default_user_multiplier,
  g.user_default_visible, g.allow_protocol_conversion,
  g.route_policy, g.route_policy_version, g.sort_order, g.status,
  g.created_at, g.updated_at,
  COALESCE(pb.name, '') AS retail_price_book_name
FROM ai_groups g
LEFT JOIN ai_price_books pb ON pb.id = g.retail_price_book_id
WHERE g.tenant_id = $1
ORDER BY g.sort_order ASC, g.name ASC;

-- name: GetGroup :one
SELECT
  id, tenant_id, name, description, retail_price_book_id, default_user_multiplier,
  user_default_visible, allow_protocol_conversion, route_policy, route_policy_version,
  sort_order, status, created_at, updated_at
FROM ai_groups
WHERE id = $2 AND tenant_id = $1;

-- name: UpdateGroup :one
UPDATE ai_groups
SET name = $2,
    description = $3,
    retail_price_book_id = $4,
    default_user_multiplier = $5,
    user_default_visible = $6,
    allow_protocol_conversion = $7,
    route_policy = $8,
    route_policy_version = route_policy_version + 1,
    sort_order = $9,
    status = $10,
    updated_at = now()
FROM ai_price_books pb
WHERE ai_groups.id = $1
  AND ai_groups.tenant_id = $11
  AND pb.id = $4
  AND pb.status = 'active'
  AND (
    pb.owner_type = 'platform'
      OR (pb.owner_type = 'tenant' AND pb.owner_tenant_id = $11)
  )
RETURNING
  ai_groups.id, ai_groups.tenant_id, ai_groups.name, ai_groups.description,
  ai_groups.retail_price_book_id, ai_groups.default_user_multiplier,
  ai_groups.user_default_visible, ai_groups.allow_protocol_conversion,
  ai_groups.route_policy, ai_groups.route_policy_version,
  ai_groups.sort_order, ai_groups.status, ai_groups.created_at, ai_groups.updated_at;

-- name: UpdateGroupRoutePolicy :one
UPDATE ai_groups
SET route_policy = sqlc.arg(route_policy),
    route_policy_version = route_policy_version + 1,
    updated_at = now()
WHERE id = sqlc.arg(id)
  AND tenant_id = sqlc.arg(tenant_id)
  AND route_policy_version = sqlc.arg(route_policy_version)
RETURNING
  id, tenant_id, name, description, retail_price_book_id, default_user_multiplier,
  user_default_visible, allow_protocol_conversion, route_policy, route_policy_version,
  sort_order, status, created_at, updated_at;

-- name: UpdateGroupStatus :one
UPDATE ai_groups
SET status = $2,
    route_policy_version = route_policy_version + 1,
    updated_at = now()
WHERE id = $1 AND tenant_id = $3
RETURNING
  id, tenant_id, name, description, retail_price_book_id, default_user_multiplier,
  user_default_visible, allow_protocol_conversion, route_policy, route_policy_version,
  sort_order, status, created_at, updated_at;

-- name: DeleteGroup :exec
DELETE FROM ai_groups WHERE id = $2 AND tenant_id = $1;

-- ============================================================================
-- Group Model Dispatch Rules CRUD (分组级请求模型调度策略)
-- ============================================================================

-- name: AddGroupDispatchRule :one
INSERT INTO ai_group_model_dispatch_rules (
  group_id,
  client_surface,
  match_type,
  match_value,
  target_model_code,
  priority,
  status,
  notes
) VALUES (
  sqlc.arg(group_id),
  sqlc.arg(client_surface),
  sqlc.arg(match_type),
  sqlc.arg(match_value),
  sqlc.arg(target_model_code),
  sqlc.arg(priority),
  sqlc.arg(status),
  sqlc.arg(notes)
)
RETURNING
  id, group_id, client_surface, match_type, match_value, target_model_code,
  priority, status, notes, created_at, updated_at;

-- name: ListGroupDispatchRules :many
SELECT
  id, group_id, client_surface, match_type, match_value, target_model_code,
  priority, status, notes, created_at, updated_at
FROM ai_group_model_dispatch_rules
WHERE group_id = $1
ORDER BY priority ASC, created_at ASC;

-- name: UpdateGroupDispatchRule :one
UPDATE ai_group_model_dispatch_rules
SET client_surface = sqlc.arg(client_surface),
    match_type = sqlc.arg(match_type),
    match_value = sqlc.arg(match_value),
    target_model_code = sqlc.arg(target_model_code),
    priority = sqlc.arg(priority),
    status = sqlc.arg(status),
    notes = sqlc.arg(notes),
    updated_at = now()
WHERE id = sqlc.arg(id) AND group_id = sqlc.arg(group_id)
RETURNING
  id, group_id, client_surface, match_type, match_value, target_model_code,
  priority, status, notes, created_at, updated_at;

-- name: DeleteGroupDispatchRule :exec
DELETE FROM ai_group_model_dispatch_rules WHERE id = $1 AND group_id = $2;

-- name: ListVisibleGroupsForTenant :many
-- 租户自有 active 分组。
SELECT
  g.id, g.tenant_id, g.name, g.description, g.retail_price_book_id,
  g.default_user_multiplier, g.user_default_visible, g.allow_protocol_conversion,
  g.route_policy, g.route_policy_version, g.sort_order, g.status,
  g.created_at, g.updated_at,
  g.default_user_multiplier::numeric(10,4) AS effective_user_multiplier
FROM ai_groups g
WHERE g.tenant_id = $1 AND g.status = 'active'
ORDER BY g.name ASC;

-- ============================================================================
-- User Group CRUD (租户→用户：分组限制 + 覆盖倍率)
-- ============================================================================

-- name: UpsertUserGroup :one
INSERT INTO ai_user_groups (
  tenant_id, user_id, group_id, user_multiplier_override, created_by
) SELECT $1, $2, $3, $4, $5
FROM ai_groups g
WHERE g.id = $3 AND g.tenant_id = $1
ON CONFLICT (tenant_id, user_id, group_id) DO UPDATE SET
  user_multiplier_override = EXCLUDED.user_multiplier_override,
  updated_at          = now()
RETURNING id, tenant_id, user_id, group_id, user_multiplier_override, created_by, created_at, updated_at;

-- name: ListUserGroups :many
SELECT
  ug.id, ug.tenant_id, ug.user_id, ug.group_id, ug.user_multiplier_override,
  ug.created_by, ug.created_at, ug.updated_at,
  g.name AS group_name, g.default_user_multiplier AS group_default_user_multiplier
FROM ai_user_groups ug
JOIN ai_groups g ON g.id = ug.group_id AND g.tenant_id = ug.tenant_id
WHERE ug.tenant_id = $1 AND ug.user_id = $2
ORDER BY g.name ASC;

-- name: HasUserGroups :one
SELECT EXISTS(
  SELECT 1 FROM ai_user_groups
  WHERE tenant_id = $1 AND user_id = $2
) AS has_groups;

-- name: GetUserGroup :one
SELECT id, tenant_id, user_id, group_id, user_multiplier_override, created_by, created_at, updated_at
FROM ai_user_groups
WHERE tenant_id = $1 AND user_id = $2 AND group_id = $3;

-- name: DeleteUserGroup :exec
DELETE FROM ai_user_groups WHERE tenant_id = $1 AND user_id = $2 AND group_id = $3;

-- ============================================================================
-- Usage Logs
-- ============================================================================

-- name: ListUsageLogs :many
SELECT
  id,
  request_id,
  trace_id,
  api_key_id,
  COALESCE((SELECT k.name::text FROM ai_api_keys k WHERE k.id = ai_consumption_projection.api_key_id AND k.tenant_id = ai_consumption_projection.tenant_id), '')::text AS api_key_name,
  (SELECT k.last_four FROM ai_api_keys k WHERE k.id = ai_consumption_projection.api_key_id AND k.tenant_id = ai_consumption_projection.tenant_id) AS api_key_last_four,
  key_owner_type,
  auth_method,
  request_source,
  tenant_id,
  user_id,
  COALESCE((SELECT NULLIF(u.username, '')
            FROM iam_accounts u
            WHERE u.user_id = ai_consumption_projection.user_id
              AND u.tenant_id = ai_consumption_projection.tenant_id
              AND u.user_type = 4), '')::text AS username,
  client_user_agent,
  external_user_id,
  group_id,
  group_name_snapshot,
  group_default_user_multiplier_snapshot,
    user_multiplier_override_snapshot,
  effective_user_multiplier_snapshot,
  billing_group_label_snapshot,
  model_code,
  requested_model,
  matched_dispatch_rule_id,
  matched_dispatch_rule_summary,
  resolved_logical_model,
  resolved_provider_family,
  capability_type,
  group_target_id,
  upstream_account_id,
  COALESCE((SELECT a.name::text FROM ai_upstream_accounts a WHERE a.id = ai_consumption_projection.upstream_account_id), '')::text AS upstream_account_name,
  COALESCE((SELECT a.tenant_display_name::text FROM ai_upstream_accounts a WHERE a.id = ai_consumption_projection.upstream_account_id), '')::text AS upstream_tenant_display_name,
  endpoint_id,
  credential_pool_id,
  provider_code,
  upstream_model,
  conversation_id,
  stream,
  prompt_tokens,
  completion_tokens,
  cache_write_tokens,
  cache_read_tokens,
  reasoning_tokens,
  reasoning_effort,
  total_tokens,
  billable_unit_type,
  billable_units,
  resolution,
  catalog_base,
  tenant_payable,
  retail_base,
  user_payable,
  user_charged,
  api_key_quota_cost,
  service_tier,
  billing_breakdown,
  billing_status,
  settlement_error,
  refund_status,
  refund_reason,
  refund_operator_id,
  settled_at,
  refunded_at,
  request_status,
  http_status,
  upstream_status,
  latency_ms,
  first_token_latency_ms,
  request_total_ms,
  request_setup_ms,
  first_response_byte_ms,
  response_tail_ms,
  final_attempt_header_ms,
  final_attempt_total_ms,
  error_code,
  error_message,
  attempts_count,
  protocol_conversion_enabled,
  upstream_model_mapping_applied,
  public_response_model,
  usage_estimated,
  token_usage_source,
	provider_terminal_state,
	client_delivery_state,
	cancellation_origin,
	billing_reason,
	response_summary_state,
	  billing_source,
	  created_at
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id')::text)
  AND (sqlc.narg('tenant_name')::text IS NULL OR EXISTS (SELECT 1 FROM iam_tenants t WHERE t.tenant_id = ai_consumption_projection.tenant_id AND t.tenant_name ILIKE '%' || sqlc.narg('tenant_name')::text || '%'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id')::text)
  AND (sqlc.narg('user_name')::text IS NULL OR EXISTS (SELECT 1 FROM iam_accounts u WHERE u.user_id = ai_consumption_projection.user_id AND u.tenant_id = ai_consumption_projection.tenant_id AND u.user_type = 4 AND (u.username ILIKE '%' || sqlc.narg('user_name')::text || '%' OR u.nickname ILIKE '%' || sqlc.narg('user_name')::text || '%')))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code')::text)
  AND (sqlc.narg('request_status')::text IS NULL OR request_status = sqlc.narg('request_status')::text)
  AND (NOT sqlc.arg('errors_only')::boolean OR (COALESCE(provider_terminal_state, '') = 'failed'
    OR (COALESCE(http_status, 0) >= 400 AND http_status <> 499)
    OR (COALESCE(request_status, '') <> 'success'
      AND COALESCE(cancellation_origin, '') <> 'client'
      AND COALESCE(error_code, '') NOT IN ('client_disconnected', 'stream_write_error')
      AND COALESCE(http_status, 0) <> 499
      AND (COALESCE(error_code, '') <> '' OR COALESCE(error_message, '') <> ''))))
  AND (sqlc.narg('request_source')::text IS NULL OR request_source = sqlc.narg('request_source')::text)
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz)
ORDER BY created_at DESC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: CountUsageLogs :one
SELECT COUNT(*) AS count
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id')::text)
  AND (sqlc.narg('tenant_name')::text IS NULL OR EXISTS (SELECT 1 FROM iam_tenants t WHERE t.tenant_id = ai_consumption_projection.tenant_id AND t.tenant_name ILIKE '%' || sqlc.narg('tenant_name')::text || '%'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id')::text)
  AND (sqlc.narg('user_name')::text IS NULL OR EXISTS (SELECT 1 FROM iam_accounts u WHERE u.user_id = ai_consumption_projection.user_id AND u.tenant_id = ai_consumption_projection.tenant_id AND u.user_type = 4 AND (u.username ILIKE '%' || sqlc.narg('user_name')::text || '%' OR u.nickname ILIKE '%' || sqlc.narg('user_name')::text || '%')))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code')::text)
  AND (sqlc.narg('request_status')::text IS NULL OR request_status = sqlc.narg('request_status')::text)
  AND (NOT sqlc.arg('errors_only')::boolean OR (COALESCE(provider_terminal_state, '') = 'failed'
    OR (COALESCE(http_status, 0) >= 400 AND http_status <> 499)
    OR (COALESCE(request_status, '') <> 'success'
      AND COALESCE(cancellation_origin, '') <> 'client'
      AND COALESCE(error_code, '') NOT IN ('client_disconnected', 'stream_write_error')
      AND COALESCE(http_status, 0) <> 499
      AND (COALESCE(error_code, '') <> '' OR COALESCE(error_message, '') <> ''))))
  AND (sqlc.narg('request_source')::text IS NULL OR request_source = sqlc.narg('request_source')::text)
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz);

-- name: GetUsageLogByRequestID :one
SELECT
  id,
  request_id,
  trace_id,
  api_key_id,
  COALESCE((SELECT k.name::text FROM ai_api_keys k WHERE k.id = ai_consumption_projection.api_key_id AND k.tenant_id = ai_consumption_projection.tenant_id), '')::text AS api_key_name,
  (SELECT k.last_four FROM ai_api_keys k WHERE k.id = ai_consumption_projection.api_key_id AND k.tenant_id = ai_consumption_projection.tenant_id) AS api_key_last_four,
  key_owner_type,
  auth_method,
  request_source,
  tenant_id,
  user_id,
  COALESCE((SELECT NULLIF(u.username, '')
            FROM iam_accounts u
            WHERE u.user_id = ai_consumption_projection.user_id
              AND u.tenant_id = ai_consumption_projection.tenant_id
              AND u.user_type = 4), '')::text AS username,
  client_user_agent,
  external_user_id,
  group_id,
  group_name_snapshot,
  group_default_user_multiplier_snapshot,
    user_multiplier_override_snapshot,
  effective_user_multiplier_snapshot,
  billing_group_label_snapshot,
  model_code,
  requested_model,
  matched_dispatch_rule_id,
  matched_dispatch_rule_summary,
  resolved_logical_model,
  resolved_provider_family,
  capability_type,
  group_target_id,
  upstream_account_id,
  COALESCE((SELECT a.name::text FROM ai_upstream_accounts a WHERE a.id = ai_consumption_projection.upstream_account_id), '')::text AS upstream_account_name,
  COALESCE((SELECT a.tenant_display_name::text FROM ai_upstream_accounts a WHERE a.id = ai_consumption_projection.upstream_account_id), '')::text AS upstream_tenant_display_name,
  endpoint_id,
  credential_pool_id,
  provider_code,
  upstream_model,
  conversation_id,
  stream,
  prompt_tokens,
  completion_tokens,
  cache_write_tokens,
  cache_read_tokens,
  reasoning_tokens,
  reasoning_effort,
  total_tokens,
  billable_unit_type,
  billable_units,
  resolution,
  catalog_base,
  tenant_payable,
  retail_base,
  user_payable,
  user_charged,
  api_key_quota_cost,
  service_tier,
  billing_breakdown,
  billing_status,
  settlement_error,
  refund_status,
  refund_reason,
  refund_operator_id,
  settled_at,
  refunded_at,
  request_status,
  http_status,
  upstream_status,
  latency_ms,
  first_token_latency_ms,
  request_total_ms,
  request_setup_ms,
  first_response_byte_ms,
  response_tail_ms,
  final_attempt_header_ms,
  final_attempt_total_ms,
  error_code,
  error_message,
  attempts_count,
  protocol_conversion_enabled,
  upstream_model_mapping_applied,
  public_response_model,
  usage_estimated,
	  token_usage_source,
	provider_terminal_state,
	client_delivery_state,
	cancellation_origin,
	billing_reason,
	response_summary_state,
	  created_at
FROM ai_consumption_projection
WHERE request_id = $1;

-- ============================================================================
-- Limit Policies CRUD
-- ============================================================================

-- name: CreateLimitPolicy :one
INSERT INTO ai_runtime_limit_policies (
  scope_type,
  scope_id,
  concurrency_limit,
  status,
  created_by
) VALUES (
  $1, $2, $3, $4, $5
)
RETURNING
  id,
  scope_type,
  scope_id,
  concurrency_limit,
  status,
  created_by,
  created_at,
  updated_at;

-- name: ListLimitPolicies :many
SELECT
  id,
  scope_type,
  scope_id,
  concurrency_limit,
  status,
  created_by,
  created_at,
  updated_at
FROM ai_runtime_limit_policies
ORDER BY scope_type ASC, scope_id ASC;

-- name: ListActiveRuntimeLimitPolicies :many
-- Get all active limit policies for the caller's tenant/user/api_key scopes.
SELECT
  id,
  scope_type,
  scope_id,
  concurrency_limit,
  status,
  created_by,
  created_at,
  updated_at
FROM ai_runtime_limit_policies
WHERE status = 'active'
  AND (
    (scope_type = 'tenant' AND scope_id = $1)
    OR (scope_type = 'user' AND scope_id = $2)
    OR (scope_type = 'api_key' AND scope_id = $3)
  )
ORDER BY scope_type ASC;

-- name: UpdateLimitPolicy :one
UPDATE ai_runtime_limit_policies
SET scope_type = $2,
    scope_id = $3,
    concurrency_limit = $4,
    status = $5,
    updated_at = now()
WHERE id = $1
RETURNING
  id,
  scope_type,
  scope_id,
  concurrency_limit,
  status,
  created_by,
  created_at,
  updated_at;

-- name: UpdateLimitPolicyStatus :one
UPDATE ai_runtime_limit_policies
SET status = $2,
    updated_at = now()
WHERE id = $1
RETURNING
  id,
  scope_type,
  scope_id,
  concurrency_limit,
  status,
  created_by,
  created_at,
  updated_at;

-- name: DeleteLimitPoliciesByScope :exec
DELETE FROM ai_runtime_limit_policies
WHERE scope_type = $1
  AND scope_id = $2;

-- ============================================================================
-- Conversation Bindings
-- ============================================================================

-- name: GetConversationBinding :one
SELECT
  conversation_id,
  tenant_id,
  identity_id,
  model_id,
  upstream_deployment_id,
  account_id,
  expires_at,
  created_at,
  updated_at
FROM ai_conversation_bindings
WHERE conversation_id = $1
  AND tenant_id = $2
  AND identity_id = $3
  AND model_id = $4;

-- name: CreateConversationBinding :one
INSERT INTO ai_conversation_bindings (
  conversation_id,
  tenant_id,
  identity_id,
  model_id,
  upstream_deployment_id,
  account_id,
  expires_at
) VALUES (
  $1, $2, $3, $4, $5, $6, $7
)
RETURNING
  conversation_id,
  tenant_id,
  identity_id,
  model_id,
  upstream_deployment_id,
  account_id,
  expires_at,
  created_at,
  updated_at;

-- ============================================================================
-- Audit Logs
-- ============================================================================

-- name: CreateAuditLog :one
INSERT INTO ai_admin_audit_logs (
  actor,
  action,
  object_type,
  object_id,
  request_summary,
  result,
  http_status
) VALUES (
  $1, $2, $3, $4, $5, $6, $7
)
RETURNING
  id,
  actor,
  action,
  object_type,
  object_id,
  request_summary,
  result,
  http_status,
  created_at;

-- ============================================================================
-- Usage Summary Queries
-- ============================================================================

-- name: ListUsageSummary :many
SELECT
  model_code,
  COUNT(*)::bigint AS request_count,
  COALESCE(SUM(prompt_tokens), 0)::bigint AS total_prompt_tokens,
  COALESCE(SUM(completion_tokens), 0)::bigint AS total_completion_tokens,
  COALESCE(SUM(cache_read_tokens), 0)::bigint AS cache_read_tokens,
  COALESCE(SUM(cache_write_tokens), 0)::bigint AS cache_write_tokens,
  COALESCE(SUM(total_tokens), 0)::bigint AS total_tokens,
  COALESCE(SUM(catalog_base), 0)::bigint AS total_catalog_base,
  COALESCE(SUM(tenant_payable) FILTER (WHERE refund_status = 'refunded'), 0)::bigint AS tenant_refunded,
  COALESCE(SUM(tenant_payable), 0)::bigint AS total_tenant_payable,
  COALESCE(SUM(retail_base), 0)::bigint AS total_retail_base,
  COALESCE(SUM(user_payable), 0)::bigint AS total_user_payable,
  COALESCE(SUM(user_charged) FILTER (WHERE refund_status = 'refunded'), 0)::bigint AS user_refunded,
  COALESCE(SUM(user_charged), 0)::bigint AS total_user_charged,
  COALESCE(SUM(api_key_quota_cost), 0)::bigint AS total_quota_cost
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code'))
  AND (sqlc.narg('request_status')::text IS NULL OR request_status = sqlc.narg('request_status'))
  AND (sqlc.narg('request_source')::text IS NULL OR request_source = sqlc.narg('request_source'))
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz)
GROUP BY model_code
ORDER BY request_count DESC;

-- name: ListUsageUnitSummary :many
SELECT
  billable_unit_type,
  COUNT(*)::bigint AS request_count,
  COALESCE(SUM(billable_units), 0)::bigint AS total_billable_units,
  COALESCE(SUM(catalog_base), 0)::bigint AS total_catalog_base,
  COALESCE(SUM(tenant_payable), 0)::bigint AS total_tenant_payable,
  COALESCE(SUM(retail_base), 0)::bigint AS total_retail_base,
	COALESCE(SUM(user_payable), 0)::bigint AS total_user_payable,
  COALESCE(SUM(user_charged), 0)::bigint AS total_user_charged
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code'))
  AND (sqlc.narg('request_status')::text IS NULL OR request_status = sqlc.narg('request_status'))
  AND (sqlc.narg('request_source')::text IS NULL OR request_source = sqlc.narg('request_source'))
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz)
GROUP BY billable_unit_type
ORDER BY request_count DESC;

-- ============================================================================
-- Dashboard Queries
-- ============================================================================

-- name: GetDashboardSummary :one
SELECT
  COUNT(*)::bigint AS total_requests,
  COUNT(*) FILTER (WHERE request_status = 'success')::bigint AS successful_requests,
  COUNT(*) FILTER (WHERE request_status != 'success')::bigint AS failed_requests,
  COALESCE(SUM(total_tokens), 0)::bigint AS total_tokens,
  COALESCE(SUM(prompt_tokens), 0)::bigint AS total_prompt_tokens,
  COALESCE(SUM(completion_tokens), 0)::bigint AS total_completion_tokens,
  COALESCE(SUM(cache_read_tokens), 0)::bigint AS cache_read_tokens,
  COALESCE(SUM(cache_write_tokens), 0)::bigint AS cache_write_tokens,
  COUNT(DISTINCT tenant_id)::bigint AS active_tenants,
  COUNT(DISTINCT user_id) FILTER (WHERE NULLIF(user_id, '') IS NOT NULL)::bigint AS active_users,
  COUNT(DISTINCT COALESCE(upstream_account_id::text, credential_pool_id::text))
    FILTER (WHERE upstream_account_id IS NOT NULL OR credential_pool_id IS NOT NULL)::bigint AS active_accounts,
  (SELECT COUNT(*)::bigint FROM iam_tenants t
    WHERE (sqlc.narg('tenant_id')::text IS NULL OR t.tenant_id = sqlc.narg('tenant_id'))
      AND (sqlc.narg('date_from')::timestamptz IS NULL OR t.created_at >= sqlc.narg('date_from')::timestamptz)
      AND (sqlc.narg('date_to')::timestamptz IS NULL OR t.created_at < sqlc.narg('date_to')::timestamptz)) AS new_tenants,
  (SELECT COUNT(*)::bigint FROM iam_accounts a
    WHERE a.user_type = 4
      AND (sqlc.narg('tenant_id')::text IS NULL OR a.tenant_id = sqlc.narg('tenant_id'))
      AND (sqlc.narg('date_from')::timestamptz IS NULL OR a.created_at >= sqlc.narg('date_from')::timestamptz)
      AND (sqlc.narg('date_to')::timestamptz IS NULL OR a.created_at < sqlc.narg('date_to')::timestamptz)) AS new_users,
  COALESCE(SUM(catalog_base), 0)::bigint AS total_catalog_base,
  COALESCE(SUM(tenant_payable) FILTER (WHERE refund_status = 'refunded'), 0)::bigint AS tenant_refunded,
  COALESCE(SUM(tenant_payable), 0)::bigint AS total_tenant_payable,
  COALESCE(SUM(retail_base), 0)::bigint AS total_retail_base,
  COALESCE(SUM(user_payable), 0)::bigint AS total_user_payable,
  COALESCE(SUM(user_charged) FILTER (WHERE refund_status = 'refunded'), 0)::bigint AS user_refunded,
  COALESCE(SUM(user_charged), 0)::bigint AS total_user_charged,
  COALESCE(AVG(latency_ms) FILTER (WHERE request_status = 'success' AND latency_ms IS NOT NULL), 0)::double precision AS avg_latency_ms,
  COALESCE(AVG(request_total_ms) FILTER (WHERE request_status = 'success' AND request_total_ms IS NOT NULL), 0)::double precision AS avg_request_total_ms,
  COALESCE(AVG(first_response_byte_ms) FILTER (WHERE request_status = 'success' AND first_response_byte_ms IS NOT NULL), 0)::double precision AS avg_first_response_byte_ms,
  COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY request_total_ms) FILTER (WHERE request_status = 'success' AND request_total_ms IS NOT NULL), 0)::double precision AS p95_request_total_ms,
  COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY first_response_byte_ms) FILTER (WHERE request_status = 'success' AND first_response_byte_ms IS NOT NULL), 0)::double precision AS p95_first_response_byte_ms
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code'))
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz);

-- name: ListDashboardTopModels :many
SELECT
  model_code,
  COUNT(*)::bigint AS request_count,
  COALESCE(SUM(total_tokens), 0)::bigint AS total_tokens,
  COALESCE(SUM(tenant_payable) FILTER (WHERE refund_status = 'refunded'), 0)::bigint AS tenant_refunded,
  COALESCE(SUM(tenant_payable), 0)::bigint AS total_cost
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code'))
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz)
GROUP BY model_code
ORDER BY request_count DESC
LIMIT sqlc.arg('limit');

-- name: ListDashboardTopTenants :many
SELECT
  tenant_id,
  COUNT(*)::bigint AS request_count,
  COALESCE(SUM(total_tokens), 0)::bigint AS total_tokens,
  COALESCE(SUM(tenant_payable) FILTER (WHERE refund_status = 'refunded'), 0)::bigint AS tenant_refunded,
  COALESCE(SUM(tenant_payable), 0)::bigint AS total_cost
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code'))
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz)
GROUP BY tenant_id
ORDER BY request_count DESC
LIMIT sqlc.arg('limit');

-- name: ListDashboardRecentErrors :many
SELECT
  request_id,
  model_code,
  requested_model,
  matched_dispatch_rule_summary,
  resolved_logical_model,
  resolved_provider_family,
  client_protocol,
  provider_format,
  upstream_model,
  protocol_conversion_enabled,
  request_status,
  error_code,
  error_message,
  http_status,
  created_at
FROM ai_consumption_projection
WHERE (sqlc.narg('tenant_id')::text IS NULL OR tenant_id = sqlc.narg('tenant_id'))
  AND (sqlc.narg('user_id')::text IS NULL OR user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('model_code')::text IS NULL OR model_code = sqlc.narg('model_code'))
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR created_at >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR created_at < sqlc.narg('date_to')::timestamptz)
  AND (COALESCE(provider_terminal_state, '') = 'failed'
    OR (COALESCE(http_status, 0) >= 400 AND http_status <> 499)
    OR (COALESCE(request_status, '') <> 'success'
      AND COALESCE(cancellation_origin, '') <> 'client'
      AND COALESCE(error_code, '') NOT IN ('client_disconnected', 'stream_write_error')
      AND COALESCE(http_status, 0) <> 499
      AND (COALESCE(error_code, '') <> '' OR COALESCE(error_message, '') <> '')))
ORDER BY created_at DESC
LIMIT sqlc.arg('limit');

-- ============================================================================
-- List Audit Logs
-- ============================================================================

-- name: ListAuditLogs :many
SELECT
  id,
  actor,
  action,
  object_type,
  object_id,
  request_summary,
  result,
  http_status,
  created_at
FROM ai_admin_audit_logs
ORDER BY created_at DESC
LIMIT $1;

-- ============================================================================
-- API Queries for /api/v1/* routes (role-based filtering)
-- ============================================================================

-- name: ListUserAvailableModels :many
-- 用户可用的模型 = 其可见分组（public ∪ 租户绑定）中，active 上游目标显式绑定且售价表有价格的模型。
-- 价格表只提供计价，不再单独扩大模型可用范围。
SELECT DISTINCT
  um.model_code,
  um.capability_type,
  MIN(tier.input_per_token * 1000000)::numeric(20,6) AS input_per_1m_usd_min,
  MAX(tier.input_per_token * 1000000)::numeric(20,6) AS input_per_1m_usd_max,
  MIN(tier.output_per_token * 1000000)::numeric(20,6) AS output_per_1m_usd_min,
  MAX(tier.output_per_token * 1000000)::numeric(20,6) AS output_per_1m_usd_max,
  MIN(tier.cache_write_per_token * 1000000)::numeric(20,6) AS cache_write_per_1m_usd_min,
  MAX(tier.cache_write_per_token * 1000000)::numeric(20,6) AS cache_write_per_1m_usd_max,
  MIN(tier.cache_read_per_token * 1000000)::numeric(20,6) AS cache_read_per_1m_usd_min,
  MAX(tier.cache_read_per_token * 1000000)::numeric(20,6) AS cache_read_per_1m_usd_max,
  BOOL_OR(jsonb_array_length(e.token_price_tiers) > 1) AS has_context_tiers
FROM ai_groups g
JOIN ai_group_targets gt
  ON gt.group_id = g.id AND gt.status = 'active'
JOIN ai_upstream_models um
  ON um.upstream_kind = gt.target_kind
 AND um.upstream_id = gt.target_id
 AND um.status = 'active'
JOIN ai_price_book_entries e
  ON e.price_book_id = g.retail_price_book_id
 AND e.model_code = um.model_code
 AND e.capability_type = um.capability_type
CROSS JOIN LATERAL jsonb_to_recordset(e.token_price_tiers) AS tier(
  up_to_input_tokens int,
  input_per_token numeric,
  output_per_token numeric,
  cache_write_per_token numeric,
  cache_read_per_token numeric
)
LEFT JOIN ai_upstream_accounts a
  ON gt.target_kind = 'direct_upstream' AND a.id = gt.target_id
LEFT JOIN ai_credential_pools cp
  ON gt.target_kind = 'oauth_pool' AND cp.id = gt.target_id
WHERE g.status = 'active'
  AND g.tenant_id = $1
  AND (
    (gt.target_kind = 'direct_upstream' AND a.status = 'active')
    OR
    (gt.target_kind = 'oauth_pool' AND cp.status = 'active')
  )
GROUP BY um.model_code, um.capability_type
ORDER BY um.model_code ASC;

-- name: ListEndUserAvailableModels :many
-- 终端用户可用模型 = 用户可见分组（租户默认公开 ∪ 用户例外打开）中，active 上游目标显式绑定且售价表有价格的模型。
SELECT DISTINCT
  um.model_code,
  um.capability_type,
  MIN(tier.input_per_token * 1000000)::numeric(20,6) AS input_per_1m_usd_min,
  MAX(tier.input_per_token * 1000000)::numeric(20,6) AS input_per_1m_usd_max,
  MIN(tier.output_per_token * 1000000)::numeric(20,6) AS output_per_1m_usd_min,
  MAX(tier.output_per_token * 1000000)::numeric(20,6) AS output_per_1m_usd_max,
  MIN(tier.cache_write_per_token * 1000000)::numeric(20,6) AS cache_write_per_1m_usd_min,
  MAX(tier.cache_write_per_token * 1000000)::numeric(20,6) AS cache_write_per_1m_usd_max,
  MIN(tier.cache_read_per_token * 1000000)::numeric(20,6) AS cache_read_per_1m_usd_min,
  MAX(tier.cache_read_per_token * 1000000)::numeric(20,6) AS cache_read_per_1m_usd_max,
  BOOL_OR(jsonb_array_length(e.token_price_tiers) > 1) AS has_context_tiers
FROM ai_groups g
JOIN ai_group_targets gt
  ON gt.group_id = g.id AND gt.status = 'active'
JOIN ai_upstream_models um
  ON um.upstream_kind = gt.target_kind
 AND um.upstream_id = gt.target_id
 AND um.status = 'active'
JOIN ai_price_book_entries e
  ON e.price_book_id = g.retail_price_book_id
 AND e.model_code = um.model_code
 AND e.capability_type = um.capability_type
CROSS JOIN LATERAL jsonb_to_recordset(e.token_price_tiers) AS tier(
  up_to_input_tokens int,
  input_per_token numeric,
  output_per_token numeric,
  cache_write_per_token numeric,
  cache_read_per_token numeric
)
LEFT JOIN ai_user_groups ug
  ON ug.group_id = g.id AND ug.tenant_id = $1 AND ug.user_id = $2
LEFT JOIN ai_upstream_accounts a
  ON gt.target_kind = 'direct_upstream' AND a.id = gt.target_id
LEFT JOIN ai_credential_pools cp
  ON gt.target_kind = 'oauth_pool' AND cp.id = gt.target_id
WHERE g.status = 'active'
  AND g.tenant_id = $1
  AND (g.user_default_visible OR ug.id IS NOT NULL)
  AND (
    (gt.target_kind = 'direct_upstream' AND a.status = 'active')
    OR
    (gt.target_kind = 'oauth_pool' AND cp.status = 'active')
  )
GROUP BY um.model_code, um.capability_type
ORDER BY um.model_code ASC;

-- name: ListUsageLogsByTenantUser :many
SELECT
  id,
  request_id,
  trace_id,
  tenant_id,
  user_id,
  request_source,
  group_id,
  group_name_snapshot,
  effective_user_multiplier_snapshot,
  billing_group_label_snapshot,
  model_code,
  stream,
  prompt_tokens,
  completion_tokens,
  cache_write_tokens,
  cache_read_tokens,
  reasoning_tokens,
  reasoning_effort,
  total_tokens,
  billable_unit_type,
  billable_units,
  service_tier,
  billing_status,
  refund_status,
  user_payable,
  user_charged,
  billing_source,
  request_status,
  http_status,
  latency_ms,
  first_token_latency_ms,
	provider_terminal_state,
	client_delivery_state,
	cancellation_origin,
	billing_reason,
	response_summary_state,
	  error_code,
	  error_message,
	  created_at
FROM ai_consumption_projection
WHERE tenant_id = $1
  AND user_id = $2
  AND (sqlc.narg('request_source')::text IS NULL OR request_source = sqlc.narg('request_source'))
ORDER BY created_at DESC
LIMIT $3;

-- name: CountUsageLogsByTenantUser :one
SELECT COUNT(*) AS count
FROM ai_consumption_projection
WHERE tenant_id = $1
  AND user_id = $2
  AND (sqlc.narg('request_source')::text IS NULL OR request_source = sqlc.narg('request_source'));

-- name: ListUsageSummaryByTenantUser :one
SELECT count(*)::bigint AS request_count,
 count(*) FILTER(WHERE request_status='success')::bigint AS success_requests,
 count(*) FILTER(WHERE request_status='failed')::bigint AS failed_requests,
 COALESCE(sum(total_tokens),0)::bigint AS total_tokens,
 COALESCE(sum(prompt_tokens),0)::bigint AS total_prompt_tokens,
 COALESCE(sum(completion_tokens),0)::bigint AS total_completion_tokens,
 COALESCE(sum(user_charged),0)::bigint AS total_user_charged,
 COALESCE(avg(latency_ms),0)::double precision AS avg_latency_ms
FROM ai_consumption_projection
WHERE tenant_id=$1 AND user_id=$2
 AND (sqlc.narg('request_source')::text IS NULL OR request_source=sqlc.narg('request_source'));
