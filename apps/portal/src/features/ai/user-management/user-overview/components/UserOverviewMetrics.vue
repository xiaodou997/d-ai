<script setup lang="ts">
import { computed } from "vue";

import { DsMetricCard } from "@/shared/ui";
import type { TenantUsageStats } from "@/features/ai/usage";
import type { EndUserItem } from "@/api/types/platformTenant";
import { displayAmount } from "@/features/ai/usage";
import { formatAccountBalanceUSD } from "@/shared/currency";
import { formatDateTime, formatNumber } from "../formatters";
import type { UserOverviewChecks } from "../model";

interface MetricCard {
  key: string;
  label: string;
  value: string;
  meta: string;
}

const props = defineProps<{
  user: EndUserItem | null;
  rechargeTotal: number;
  latestRechargeTime: number | null;
  aiUsageStats: TenantUsageStats;
  checks: UserOverviewChecks;
  activityWindowLabel: string;
  aiAvailable: boolean;
}>();

const cards = computed<MetricCard[]>(() => {
  const { checks, aiUsageStats, aiAvailable, user } = props;
  const balance = user?.balanceUsd;
  const usageNote = aiAvailable ? "使用情况待核实" : "当前租户未开通智能服务";
  return [
    {
      key: "balance",
      label: "账户余额",
      value: formatAccountBalanceUSD(balance),
      meta: balance != null && balance < 0 ? "有待结清的使用费" : "不含订阅额度",
    },
    {
      key: "recharge",
      label: "充值记录",
      value: checks.recharge ? formatNumber(props.rechargeTotal) : "待核实",
      meta: !checks.recharge
        ? "请刷新后重查"
        : props.latestRechargeTime
          ? "最近充值 " + formatDateTime(props.latestRechargeTime)
          : "暂无充值记录",
    },
    {
      key: "ai",
      label: props.activityWindowLabel + "净扣款",
      value: checks.usage
        ? displayAmount(aiUsageStats.user_charged_micro - aiUsageStats.user_refunded_micro)
        : "—",
      meta: checks.usage
        ? "原扣 " +
          displayAmount(aiUsageStats.user_charged_micro) +
          " · 已退 " +
          displayAmount(aiUsageStats.user_refunded_micro)
        : usageNote,
    },
    {
      key: "requests",
      label: props.activityWindowLabel + "使用次数",
      value: checks.usage ? formatNumber(aiUsageStats.requests) : "—",
      meta: checks.usage
        ? "失败 " +
          formatNumber(aiUsageStats.errors) +
          " 次 · 中断 " +
          formatNumber(aiUsageStats.interruptions) +
          " 次"
        : usageNote,
    },
  ];
});
</script>

<template>
  <section class="metrics-grid">
    <DsMetricCard
      v-for="card in cards"
      :key="card.key"
      :label="card.label"
      :value="card.value"
      :hint="card.meta"
    />
  </section>
</template>

<style scoped>
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

@media (max-width: 1150px) {
  .metrics-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 350px) {
  .metrics-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
.metrics-grid :deep(.ds-metric-card) {
  min-width: 0;
}
.metrics-grid :deep(.ds-metric-card__hint),
.metrics-grid :deep(.ds-metric-card__value) {
  white-space: normal;
  overflow-wrap: anywhere;
}
@media (max-width: 640px) {
  .metrics-grid {
    gap: 8px;
  }
  .metrics-grid :deep(.ds-metric-card) {
    padding: 12px;
  }
  .metrics-grid :deep(.ds-metric-card__value) {
    font-size: 18px;
  }
}
</style>
