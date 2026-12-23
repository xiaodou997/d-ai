import type { UltraFastRatesUSD } from "./ultraFastRates";
// AI 用户自助（userType=4）类型 —— 对齐统一后端 Huma self 端点的 snake_case DTO。
// 见 internal/ai/transport/{user_self,apikeys,usage,pricing}.go。

// ==================== API Key ====================
export interface AiApiKey {
  id: string;
  owner_type: string;
  tenant_id: string;
  user_id?: string | null;
  group_id: string;
  last_four?: string | null;
  name: string;
  quota_limit_micro_usd?: number | null;
  quota_used_micro_usd: number;
  status: string; // active | disabled
  expires_at?: number | null; // Unix 毫秒
  last_used_at?: number | null;
  limit_policy?: AiLimitPolicy | null;
  created_by?: string | null;
  created_at?: number | null;
  updated_at?: number | null;
}

export interface AiApiKeysOutput {
  items: AiApiKey[];
  total: number;
}

export interface AiApiKeyWriteRequest {
  name: string;
  group_id: string;
  quota_limit_micro_usd?: number | null;
  status?: string;
  expires_at?: number | null;
  limit_policy?: AiLimitPolicyWriteRequest | null;
}

export interface AiApiKeyCreatedOutput {
  plaintext_key: string;
  key: AiApiKey;
}

export interface AiApiKeyRevealOutput {
  plaintext_key: string;
}

export interface AiVisibleGroup {
  id: string;
  name: string;
  description?: string;
  effective_user_multiplier: number;
  status: string;
}

export interface AiVisibleGroupsOutput {
  items: AiVisibleGroup[];
  total: number;
}

export interface AiGroupEffectivePrice {
  model_code: string;
  capability_type: string;
  token_price_tiers: AiEffectiveTokenPriceTier[];
  image_default_price_usd: number;
  video_default_price_usd: number;
  image_prices?: Array<{ resolution: string; price: number }>;
  video_prices?: Array<{ resolution: string; price: number }>;
  audio_tts_per_1m_chars_usd: number;
  audio_stt_per_minute_usd: number;
}

export interface AiEffectiveTokenPriceTier {
  up_to_input_tokens: number | null;
  input_per_1m_usd: number;
  output_per_1m_usd: number;
  cache_write_per_1m_usd: number;
  cache_write_1h_per_1m_usd?: number;
  cache_read_per_1m_usd: number;
  ultra_fast?: UltraFastRatesUSD;
}

export interface AiGroupEffectivePricesOutput {
  group_id: string;
  effective_user_multiplier: number;
  items: AiGroupEffectivePrice[];
  total: number;
}

// ==================== API Key 限流 ====================
export interface AiLimitPolicy {
  id: string;
  scope_type: string;
  scope_id: string;
  concurrency_limit?: number | null;
  status: "active" | "disabled";
  created_by?: string | null;
  created_at?: number | null;
  updated_at?: number | null;
}

export interface AiLimitPoliciesOutput {
  items: AiLimitPolicy[];
  total: number;
}

export interface AiLimitPolicyWriteRequest {
  concurrency_limit?: number | null;
  status?: "active" | "disabled";
}

// ==================== AI 订阅制套餐（docs/ai-subscription-design.md §7.1） ====================
// 额度统一为 micro-USD（1 USD = 1,000,000 micro-USD）。

// 套餐/订阅覆盖的分组（额度消耗 = 命中分组基准价 × 套餐扣额倍率）。
export interface AiSubGroup {
  id: string;
  name: string;
  quota_debit_multiplier: number;
}

export type AiSubPurchaseBlockReason =
  | "purchase_order_processing"
  | "purchase_plan_already_queued"
  | "subscription_queue_full"
  | "advance_purchase_not_allowed"
  | "purchase_lifetime_limit_reached"
  | "purchase_rolling_limit_reached"
  | "purchase_calendar_limit_reached";

export interface AiSubPurchasePolicy {
  lifetime_max_purchases?: number | null;
  period_type: "none" | "rolling" | "calendar";
  period_max_purchases?: number | null;
  rolling_window_hours?: number | null;
  calendar_unit?: "day" | "week" | "month" | "";
  calendar_timezone?: string;
  allow_advance_purchase: boolean;
  version: number;
}

export interface AiSubPurchaseRuleDecision {
  reason: AiSubPurchaseBlockReason;
  retry_at?: string;
  limit?: number;
  used: number;
}

export interface AiSubPurchaseEligibility {
  allowed: boolean;
  primary_reason?: AiSubPurchaseBlockReason;
  blocking_rules: AiSubPurchaseRuleDecision[];
  retry_at?: string;
}

export interface AiSubPurchaseProblemMeta {
  retry_at?: string;
  blocking_rules?: AiSubPurchaseRuleDecision[];
}

export interface AiSubPlan {
  id: string;
  name: string;
  description: string;
  price_micro_usd: number;
  duration_days: number;
  total_limit_micro_usd: number;
  window_5h_limit_micro_usd?: number | null;
  window_7d_limit_micro_usd?: number | null;
  sale_limit?: number | null;
  sold_count: number;
  available_count?: number | null;
  sold_out: boolean;
  groups: AiSubGroup[];
  purchase_policy: AiSubPurchasePolicy;
  purchase_eligibility?: AiSubPurchaseEligibility;
}

export interface AiSubWindow {
  limit_micro_usd?: number | null; // null = 该窗口不限
  used_micro_usd: number;
  remaining_micro_usd?: number | null;
  reset_at?: string | null; // 当前窗口重置时刻（RFC3339），后端按服务器时间算好
}

export interface AiSubscription {
  id: string;
  tenant_id: string;
  user_id: string;
  plan_id: string;
  order_id: string;
  plan_name: string;
  duration_days: number;
  status: string; // pending / active / expired / cancelled
  activated_at?: string | null;
  expires_at?: string | null;
  total_limit_micro_usd: number;
  total_used_micro_usd: number;
  total_remaining_micro_usd: number;
  window_5h: AiSubWindow;
  window_7d: AiSubWindow;
  groups: AiSubGroup[];
  created_at: string;
  updated_at: string;
}

export interface AiSubOrder {
  id: string;
  order_no: string;
  tenant_id: string;
  user_id: string;
  plan_id: string;
  plan_name: string;
  price_micro_usd: number;
  status: string; // created / deducting / paid / failed
  debit_reference?: string;
  debited_at?: string;
  subscription_id?: string;
  fail_reason?: string;
  purchase_policy_version: number;
  purchase_policy: AiSubPurchasePolicy;
  paid_at?: string;
  created_at: string;
  updated_at: string;
}

// 购买响应：201 已开通(processing=false, subscription 有值) / 202 处理中(processing=true, 轮询订单)。
export interface AiSubPurchaseResult {
  order: AiSubOrder | null;
  subscription?: AiSubscription | null;
  processing: boolean;
}

export interface AiSubPage<T> {
  items: T[];
  total: number;
  page: number;
  size: number;
}

// ==================== 应用运行层聊天（信封 + SSE） ====================
export interface ChatModel {
  group_id: string;
  group_name?: string;
  effective_user_multiplier?: number;
  billing_group_label?: string;
  model_code: string;
  capability_type: string;
  default_api_format: string;
  available_api_formats: string[];
  supports_stream: boolean;
  status: string;
}

export interface ChatSession {
  assistant_bound?: boolean;
  assistant_id?: string;
  assistant_version_id?: string;
  id: string;
  title: string;
  model_code: string;
  group_id?: string;
  group_name?: string;
  effective_user_multiplier?: number;
  billing_group_label?: string;
  provider_api_format: string;
  selected_route_id: string;
  status: string;
  created_at: number;
  updated_at: number;
}

export interface ChatMessageDTO {
  id: string;
  role: string;
  content: string;
  protocol?: string;
  route_id?: string;
  usage?: Record<string, unknown>;
  error?: Record<string, unknown>;
  created_at: number;
}

export interface ChatSessionDetail {
  session: ChatSession;
  messages: ChatMessageDTO[];
}

export interface ConsoleImageModel {
  group_id?: string;
  group_name?: string;
  effective_user_multiplier?: number;
  billing_group_label?: string;
  model_code: string;
  capability_type: string;
  status: string;
  max_output_count?: number;
  edit_max_output_count?: number;
}

export interface ConsoleImageJob {
  expires_at?: number;
  id: string;
  operation?: "generation" | "edit";
  group_id?: string;
  model_code: string;
  prompt: string;
  retry_prompt?: string;
  status: string;
  storage_policy: string;
  raw_image_retained: boolean;
  size?: string;
  quality?: string;
  style?: string;
  response_format?: string;
  requested_output_count?: number;
  caller_charge_usd: number;
  image_count: number;
  inline_count: number;
  url_count: number;
  revised_prompts?: string[];
  assets?: ConsoleImageTaskAsset[];
  error_message?: string;
  error_reason?: string;
  created_at: number;
  completed_at?: number;
}

export interface ConsoleImageTaskAsset {
  id?: string;
  index?: number;
  preview_url?: string;
  display_url: string;
  original_url?: string;
  content_type?: string;
  size_bytes?: number;
  preview_content_type?: string;
  preview_size_bytes?: number;
  width?: number;
  height?: number;
  expires_at?: number;
}

export interface ConsoleImageGenerateRequest {
  operation?: "generation" | "edit";
  model: string;
  group_id?: string;
  prompt: string;
  n?: number;
  images?: Array<{ image_url: string }>;
  mask?: { image_url: string };
  size?: string;
  response_format?: string;
  stream?: boolean;
  background?: string;
  input_fidelity?: string;
  moderation?: string;
  output_format?: string;
  output_compression?: number;
  user?: string;
}
