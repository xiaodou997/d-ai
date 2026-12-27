import type { OperationBody, OperationResponse } from "@/api";
import type {
  TenantAiLiteLLMPriceModel,
  TenantAiPriceBookEntry,
  TenantAiTokenPriceTierUSD
} from "@/api/types/aiTenant";

export type PreviewBody = OperationBody<"ai-preview-price-book-entry">;
export type PriceSample = PreviewBody["sample"];
export type PricePreview = OperationResponse<"ai-preview-price-book-entry">;
export type PreviewEntry = (sample: PriceSample, signal: AbortSignal) => Promise<PricePreview>;

export interface PriceBookRecord {
  id: string;
  name: string;
  description: string;
  status: "active" | "disabled";
}

export interface ResolutionUSDPrice {
  resolution: string;
  price: number;
}

export type PriceBookEntryRecord = TenantAiPriceBookEntry;
export type TokenPriceTier = TenantAiTokenPriceTierUSD;
export type LiteLLMPriceModel = TenantAiLiteLLMPriceModel;

export interface PriceBookEntryForm {
  model_code: string;
  capability_type: string;
  token_price_tiers: TokenPriceTier[];
  audio_tts_per_1m_chars_usd: number;
  audio_stt_per_minute_usd: number;
  image_default_price_usd: number;
  video_default_price_usd: number;
  image_prices: Array<{ resolution: string; price: number }>;
  video_prices: Array<{ resolution: string; price: number }>;
}

const tokenPricedCapabilities = new Set(["chat", "embedding", "rerank"]);

export function isTokenPricedCapability(capability: string) {
  return tokenPricedCapabilities.has(capability);
}

export function validateTokenPriceTiers(tiers: TokenPriceTier[]) {
  if (!tiers.length) return "至少需要一个价格档位";
  if (tiers.some(tier => tier.cache_write_1h_per_1m_usd != null &&
    (!Number.isFinite(tier.cache_write_1h_per_1m_usd) || tier.cache_write_1h_per_1m_usd < 0))) {
    return "1 小时缓存写入单价必须是非负有限数值";
  }
  if (tiers.at(-1)?.up_to_input_tokens !== null) return "最后一档必须无上限";
  let previous = 0;
  for (const [index, tier] of tiers.slice(0, -1).entries()) {
    const limit = tier.up_to_input_tokens;
    if (typeof limit !== "number" || !Number.isInteger(limit) || limit <= previous) {
      return `档位 ${index + 1} 的上限必须严格递增`;
    }
    previous = limit;
  }
  return "";
}
