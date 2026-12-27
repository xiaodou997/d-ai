<script setup lang="ts">
import { computed, ref } from "vue";
import { ArrowUpRight } from "lucide-vue-next";
import { PortalContentCard } from "@/platform";
import { DsButton, DsEmpty } from "@/shared/ui";
import { formatUnitPriceUSD } from "@/shared/currency";
import type { UsageOverview } from "../usage/api";
import { modelAmounts, netMicro, type UsageWindow } from "./usageWindow";

const props = defineProps<{ period: UsageWindow; report: UsageOverview }>();
defineEmits<{ details: [from: string, to: string] }>();
const metrics = [
  { key: "net", name: "净扣款" },
  { key: "tokens", name: "Token" },
  { key: "requests", name: "请求" }
] as const;
const metric = ref<(typeof metrics)[number]["key"]>("net");
const selected = ref(6);
const price = (micro: number) => formatUnitPriceUSD(micro / 1_000_000);
const count = (n: number) => n.toLocaleString("zh-CN");
const days = computed(() => {
  const byDate = new Map((props.report.days ?? []).map(day => [day.key, day]));
  return props.period.days.map(day => {
    const value = byDate.get(day.key);
    const net = value ? netMicro(value) : 0;
    const tokens = value && !value.token_samples ? null : value?.total_tokens ?? 0;
    const requests = value?.requests ?? 0;
    const amount = { net, tokens, requests }[metric.value];
    const valueLabel = metric.value === "net" ? price(net) : amount == null ? "未报告" : count(amount);
    return { ...day, value, net, tokens, requests, amount, valueLabel };
  });
});
const selectedDay = computed(() => days.value[selected.value]);
const peak = computed(() => Math.max(1, ...days.value.map(day => day.amount ?? 0)));
const models = computed(() => modelAmounts(props.report));
const total = computed(() => netMicro(props.report.total));
</script>

<template>
  <div class="usage-charts">
    <PortalContentCard title="每日用量" :description="period.zone">
      <template #actions>
        <div class="metrics" role="group" aria-label="趋势指标">
          <button v-for="m in metrics" :key="m.key" :aria-pressed="metric === m.key" @click="metric = m.key">
            {{ m.name }}
          </button>
        </div>
      </template>
      <div class="daily" role="group" aria-label="选择日期查看用量">
        <button v-for="(day, i) in days" :key="day.key" type="button" class="day"
          :aria-label="`${day.key}，${day.valueLabel}`" :aria-pressed="i === selected" @click="selected = i">
          <span class="bar-space">
            <span class="bar" :class="{ zero: !day.amount }" :style="{ height: (day.amount || 0) / peak * 100 + '%' }" />
          </span>
          <span>{{ day.label }}</span>
        </button>
      </div>
      <div class="day-detail">
        <div aria-live="polite">
          <strong>{{ selectedDay.label }} · {{ price(selectedDay.net) }}</strong>
          <span>{{ count(selectedDay.requests) }} 次请求 · {{ selectedDay.tokens == null ? "Token 未报告" : count(selectedDay.tokens) + " Token" }}</span>
          <span v-if="selectedDay.value?.token_samples">输入 {{ count(selectedDay.value.input_tokens) }} · 输出 {{ count(selectedDay.value.output_tokens) }}</span>
        </div>
        <DsButton size="sm" variant="link" @click="$emit('details', selectedDay.from, selectedDay.to)">
          当日记录 <ArrowUpRight :size="14" />
        </DsButton>
      </div>
    </PortalContentCard>

    <PortalContentCard title="模型净扣款" description="按净额排序，超过八个模型时合并其余金额">
      <ol v-if="models.length" class="models">
        <li v-for="(item, i) in models" :key="i">
          <span :title="item.name">{{ item.name }}</span>
          <span class="track" aria-hidden="true"><i :style="{ width: item.amount / total * 100 + '%' }" /></span>
          <strong>{{ price(item.amount) }}</strong>
        </li>
      </ol>
      <DsEmpty v-else title="这七天没有净扣款" description="订阅覆盖的请求和已全额退款的请求没有净扣款。" />
    </PortalContentCard>
  </div>
</template>

<style scoped>
.usage-charts {
  display: grid;
  grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr);
  gap: 16px;
  font-variant-numeric: tabular-nums;
}
.metrics { display: flex; gap: 2px; background: var(--ds-panel-muted); padding: 3px; border-radius: var(--ds-radius-control); }
.metrics button, .day { border: 0; background: none; color: var(--ds-muted); font-size: 12px; cursor: pointer; }
.metrics button { padding: 6px 9px; border-radius: var(--ds-radius-control); }
.metrics button[aria-pressed="true"] { background: var(--ds-panel); box-shadow: var(--ds-shadow-sm); color: var(--ds-accent); }
.daily { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); }
.day { display: grid; padding: 0; gap: 10px; min-width: 0; }
.bar-space {
  display: flex;
  justify-content: center;
  align-items: end;
  height: 154px;
  background: linear-gradient(to bottom, var(--ds-line) 1px, var(--ds-panel) 1px) 0 0 / 100% 25%;
  border-bottom: 1px solid var(--ds-line);
}
.bar { width: min(54%, 34px); min-height: 3px; border-radius: var(--ds-radius-control) var(--ds-radius-control) 0 0; background: var(--ds-accent); opacity: .42; }
.bar.zero { background: var(--ds-faint); }
.day[aria-pressed="true"], .day:hover { color: var(--ds-accent); font-weight: 650; }
.day[aria-pressed="true"] .bar, .day:hover .bar { opacity: 1; }
.day-detail { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; padding-top: 18px; }
.day-detail > div { display: grid; gap: 5px; }
.day-detail strong { color: var(--ds-ink); font-size: 15px; }
.day-detail span { color: var(--ds-muted); font-size: 12px; }
.models { display: grid; gap: 12px; padding: 0; margin: 0; }
.models li { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(40px, 1fr) auto; align-items: center; gap: 12px; font-size: 13px; }
.models li > span:first-child { color: var(--ds-ink-soft); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.models strong { font-weight: 600; }
.track, .track i { display: block; height: 6px; border-radius: var(--ds-radius-pill); background: var(--ds-panel-muted); }
.track i { min-width: 2px; background: var(--ds-accent); }
@media (max-width: 1080px) { .usage-charts { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 520px) {
  .metrics button { padding: 6px; }
  .day { font-size: 11px; }
  .bar-space { height: 128px; }
}
</style>
