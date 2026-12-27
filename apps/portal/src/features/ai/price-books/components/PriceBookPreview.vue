<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, shallowRef, watch } from "vue";
import { Calculator } from "lucide-vue-next";
import { DsButton, DsInput } from "@/shared/ui";
import { MICRO_USD_PER_USD, formatUnitPriceUSD } from "@/shared/currency";
import {
  isTokenPricedCapability,
  type PreviewEntry,
  type PriceBookEntryForm,
  type PricePreview,
  type PriceSample,
} from "../pricingTypes";

const props = defineProps<{ form: PriceBookEntryForm; preview: PreviewEntry; saving: boolean }>();
const token = computed(() => isTokenPricedCapability(props.form.capability_type));
const image = computed(() => props.form.capability_type === "image");
const premium = computed(
  () =>
    props.form.capability_type === "chat" &&
    props.form.token_price_tiers.length > 0 &&
    props.form.token_price_tiers.every((t) => !!t.ultra_fast),
);
const fields = [
  { key: "input", label: "输入总量" },
  { key: "output", label: "输出总量" },
  { key: "cacheRead", label: "缓存读取" },
  { key: "cacheWrite", label: "缓存写入总量" },
  { key: "longWrite", label: "其中 1 小时写入" },
] as const;
const sample = reactive({
  input: "1000",
  output: "500",
  cacheRead: "0",
  cacheWrite: "0",
  longWrite: "0",
  ultraFast: false,
  quantity: image.value ? "1" : "5",
  resolution: image.value ? "1024x1024" : "",
});
const result = shallowRef<PricePreview>();
const feedback = ref<HTMLElement>();
const busy = ref(false);
const error = ref("");
let controller: AbortController | undefined;
function reset() {
  controller?.abort();
  controller = undefined;
  busy.value = false;
  error.value = "";
  result.value = undefined;
}
watch(premium, (enabled) => {
  if (!enabled) sample.ultraFast = false;
});
watch([sample, () => props.form, () => props.saving], reset, { deep: true, flush: "sync" });
onBeforeUnmount(reset);

function usage(): PriceSample {
  if (token.value) {
    const values = fields.map(({ key }) => sample[key]);
    if (
      values.some(
        (value) =>
          !value.trim() || !Number.isInteger(Number(value)) || Number(value) < 0 || Number(value) > 10000000,
      )
    ) {
      throw new Error("请输入 0 到 1000 万之间的整数。");
    }
    const [input, output, reads, writes, longWrites] = values.map(Number);
    if (!input && !output) throw new Error("请填写输入或输出 Token 数。");
    if (reads + writes > input || longWrites > writes)
      throw new Error("缓存读写不能超过输入总量，1 小时写入不能超过写入总量。");
    return {
      input_tokens: input,
      output_tokens: output,
      cache_read_tokens: reads,
      cache_write_tokens: writes,
      cache_write_1h_tokens: longWrites,
      ultra_fast: premium.value && sample.ultraFast,
    };
  }
  const n = Number(sample.quantity);
  const resolution = sample.resolution.trim();
  if (image.value) {
    if (!Number.isInteger(n) || n < 1 || n > 1000) throw new Error("请输入 1 到 1000 之间的整数张数。");
    return { image_count: n, resolution };
  }
  if (!Number.isFinite(n) || n <= 0 || n > 86400) throw new Error("请输入大于 0 且不超过 86400 的秒数。");
  return { video_seconds: n, resolution };
}

async function calculate() {
  if (busy.value || props.saving) return;
  reset();
  const current = new AbortController();
  controller = current;
  busy.value = true;
  try {
    const quote = await props.preview(usage(), current.signal);
    if (!current.signal.aborted) result.value = quote;
  } catch (e) {
    if (!current.signal.aborted) error.value = e instanceof Error ? e.message : "试算失败，请重试。";
  } finally {
    if (!current.signal.aborted) {
      busy.value = false;
      await nextTick();
      if (!current.signal.aborted) feedback.value?.scrollIntoView({block:"nearest"});
    }
  }
}

function amount(micro: number, delta = false) {
  const sign = micro < 0 ? "−" : delta && micro > 0 ? "+" : "";
  return sign + formatUnitPriceUSD(Math.abs(micro) / MICRO_USD_PER_USD);
}
function tier(quote: PricePreview["proposed"]) {
  if (quote.token_tier) return "输入第 " + quote.token_tier + " 档";
  return quote.default_price ? "默认单价" : quote.resolution || "";
}
</script>

<template>
  <details class="price-preview">
    <summary><span><Calculator :size="16" aria-hidden="true" />改价试算</span></summary>
    <p>按一次请求的 1 倍目录价比较，未计入倍率和订阅抵扣。试算不会保存价格、调用模型或扣款。</p>
    <form @submit.prevent="calculate">
      <div v-if="token" class="price-preview-inputs">
        <label v-for="field in fields" :key="field.key"
          >{{ field.label }}
          <DsInput
            v-model="sample[field.key]"
            type="number"
            min="0"
            max="10000000"
            step="1"
            :aria-label="field.label"
          />
        </label>
      </div>
      <div v-else class="price-preview-inputs price-preview-media">
        <label
          >{{ image ? "图片张数" : "视频秒数" }}
          <DsInput
            v-model="sample.quantity"
            type="number"
            :min="image ? 1 : 0"
            :step="image ? 1 : 'any'"
            :max="image ? 1000 : 86400"
            :aria-label="image ? '图片张数' : '视频秒数'"
          />
        </label>
        <label
          >{{ image ? "图片尺寸" : "视频规格" }}
          <DsInput
            v-model="sample.resolution"
            :aria-label="image ? '图片尺寸' : '视频规格'"
            maxlength="64"
            :placeholder="image ? '宽x高或 auto' : '如 720p'"
          />
        </label>
      </div>
      <p v-if="token">单位为 Token，输入总量包含缓存读取和写入。1 小时写入包含在缓存写入总量内。</p>
      <p v-else>
        {{ image ? "填写宽x高，auto 按 4K 档匹配。" : "按规格名称匹配。" }}留空或无对应档位时使用默认价。
      </p>
      <div class="price-preview-actions">
        <label v-if="premium" class="premium"
          ><input v-model="sample.ultraFast" type="checkbox" />使用 Ultra Fast 价格</label
        >
        <DsButton type="submit" :loading="busy" :disabled="saving">计算差额</DsButton>
      </div>
    </form>
    <p v-if="error" ref="feedback" role="alert">{{ error }}</p>
    <div v-else-if="result" ref="feedback" role="status" aria-live="polite">
      <dl>
        <div>
          <dt>当前目录价</dt>
          <dd v-if="result.current">
            {{ amount(result.current.cost_micro) }}<small>{{ tier(result.current) }}</small>
          </dd>
          <dd v-else>{{ result.current_status === "missing_entry" ? "尚无此条目" : "未配置 Ultra Fast" }}</dd>
        </div>
        <div>
          <dt>草稿目录价</dt>
          <dd>
            {{ amount(result.proposed.cost_micro) }}<small>{{ tier(result.proposed) }}</small>
          </dd>
        </div>
        <div>
          <dt>每次差额</dt>
          <dd>{{ result.delta_micro == null ? "无法比较" : amount(result.delta_micro, true) }}</dd>
        </div>
      </dl>
      <p>
        整张价格表绑定 {{ result.bound_groups }} 个分组<template
          v-if="result.bound_accounts || result.bound_pools"
          >、{{ result.bound_accounts }} 个上游账号、{{ result.bound_pools }} 个凭证池</template
        >，含已停用项。具体影响取决于模型和路由。
      </p>
    </div>
  </details>
</template>

<style scoped>
.price-preview {
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  padding: 14px 16px;
  color: var(--ds-ink);
  background: var(--ds-panel-muted);
  font-size: 13px;
}
summary {
  color: var(--ds-accent);
  cursor: pointer;
  font-weight: 600;
}
summary span { display:inline-flex; align-items:center; vertical-align:middle; }
summary svg {
  vertical-align: middle;
  margin-right: 6px;
}
p,
small,
dt {
  font-size: 12px;
  line-height: 1.6;
  color: var(--ds-ink-soft);
}
p {
  margin: 8px 0 0;
}
p[role="alert"] {
  color: var(--ds-danger);
}
.price-preview-inputs {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 10px;
  margin-top: 12px;
}
.price-preview-inputs label {
  display: grid;
  gap: 6px;
  min-width: 0;
}
.price-preview-media {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.price-preview-actions,
.premium {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.price-preview-actions {
  margin-top: 12px;
}
dl {
  margin: 14px 0 0;
  padding: 12px;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  border: 1px solid var(--ds-line);
  background: var(--ds-panel);
  border-radius: var(--ds-radius-control);
}
dd {
  margin: 4px 0 0;
  font-weight: 600;
  font-size: 15px;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
small {
  display: block;
  font-weight: 400;
}
@media (max-width: 720px) {
  .price-preview-inputs {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  dl {
    grid-template-columns: minmax(0, 1fr);
  }
  dl div {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
  }
  dd {
    margin: 0;
    text-align: right;
  }
  dt {
    flex: none;
  }
}
</style>
