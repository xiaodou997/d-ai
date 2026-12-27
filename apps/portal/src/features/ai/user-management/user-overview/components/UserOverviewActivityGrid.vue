<script setup lang="ts">
import { DsEmpty, DsTag } from "@/shared/ui";
import type { TenantUsageLog } from "@/features/ai/usage";
import type { RechargeRecordItem } from "@/api/types/platformTenant";
import { formatUnitPriceUSD } from "@/shared/currency";
import { rechargeMethodText } from "@/utils/recharge";
import { requestOutcome } from "@/features/ai/usage";
import type { UserOverviewChecks } from "../model";
import { computed } from "vue";
import { formatNumber, formatShortDateTime } from "../formatters";

type DsTagTone = "neutral" | "accent" | "positive" | "warning" | "danger" | "info";

const props = defineProps<{
  userId: string;
  checks: UserOverviewChecks;
  loading: boolean;
  rechargeRecords: RechargeRecordItem[];
  rechargeTotal: number;
  aiUsageLogs: TenantUsageLog[];
  activityWindowLabel: string;
  aiAvailable: boolean;
}>();

function rechargeStatusTone(status: string): DsTagTone {
  return status === "active" ? "positive" : "neutral";
}

const recent = computed(() =>
  props.aiUsageLogs.map((log) => ({
    log,
    outcome: requestOutcome(log, "tenant"),
    link: {
      path: "/tenant/ai/usage/" + encodeURIComponent(log.request_id),
      query: { returnTo: "/tenant/users/directory/" + encodeURIComponent(props.userId) },
    },
  })),
);
</script>

<template>
  <section class="activity-grid">
    <article v-loading="loading" class="activity-card activity-card--recharge">
      <header class="activity-header">
        <div>
          <h2 class="activity-title">最近充值</h2>
          <p class="activity-desc" v-if="checks.recharge">
            共 {{ formatNumber(rechargeTotal) }} 笔，最多展示最近 8 笔。已撤回的记录请核对实际余额。
          </p>
        </div>
      </header>

      <DsEmpty
        v-if="!checks.recharge"
        title="充值记录待核实"
        description="请刷新后再查，暂时无法确认到账情况。"
      />
      <DsEmpty v-else-if="!rechargeRecords.length" title="暂无充值记录" />
      <div v-else class="activity-list">
        <div v-for="record in rechargeRecords" :key="record.orderId" class="activity-item">
          <div class="activity-item-main">
            <div class="activity-item-title-row">
              <strong class="activity-item-title">{{ record.orderId }}</strong>
              <DsTag :tone="rechargeStatusTone(record.status)">{{
                record.status === "reversed" ? "已撤回" : record.status === "active" ? "已到账" : "待核实"
              }}</DsTag>
            </div>
            <p class="activity-item-meta">
              {{ rechargeMethodText(record.orderType) }} · 原到账 {{ formatUnitPriceUSD(record.amountUsd) }}
              <template v-if="record.orderType === 'online_user_topup'">
                · 实付 {{ formatUnitPriceUSD(record.paidAmountMinor / 100) }}</template
              >
            </p>
          </div>
          <span class="activity-item-time">{{ formatShortDateTime(record.createdTime) }}</span>
        </div>
      </div>
    </article>

    <article v-loading="loading" class="activity-card activity-card--ai">
      <header class="activity-header">
        <div>
          <h2 class="activity-title">最近使用</h2>
          <p class="activity-desc">{{ activityWindowLabel }}内最近 8 条。打开记录可核对扣费和结果。</p>
        </div>
      </header>

      <DsEmpty v-if="!checks.usage" :title="aiAvailable ? '使用记录待核实' : '当前租户未开通智能服务'" />
      <DsEmpty v-else-if="!aiUsageLogs.length" title="暂无使用记录" />
      <div v-else class="activity-list">
        <div v-for="{ log, outcome, link } in recent" :key="log.request_id" class="activity-item">
          <div class="activity-item-main">
            <div class="activity-item-title-row">
              <RouterLink class="activity-item-title usage-link" :to="link">{{
                log.profile?.requested_model || log.model || "使用详情"
              }}</RouterLink>
              <DsTag :tone="outcome.fee.tone">{{ outcome.fee.label }}</DsTag>
            </div>
            <p class="activity-item-meta">{{ outcome.delivery.label }} · {{ log.request_id }}</p>
            <RouterLink class="usage-link" :to="link">查看使用详情</RouterLink>
          </div>
          <span class="activity-item-time">{{ formatShortDateTime(log.created_at) }}</span>
        </div>
      </div>
    </article>
  </section>
</template>

<style scoped>
.activity-grid {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: 16px;
}

.activity-card {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 20px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel);
  box-shadow: var(--ds-shadow-sm);
}

.activity-card--recharge {
  grid-column: span 4;
}

.activity-card--ai {
  grid-column: span 8;
}

.activity-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.activity-title {
  margin: 0;
  font-size: 18px;
  font-weight: 700;
  color: var(--ds-ink);
}

.activity-desc {
  margin: 6px 0 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--ds-muted);
}

.activity-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.activity-item {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px;
  border-radius: var(--ds-radius-control);
  background: var(--ds-panel-muted);
}

.activity-item-main {
  min-width: 0;
}

.activity-item-title-row,
.activity-tag-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.activity-tag-row {
  gap: 8px;
}

.activity-item-title {
  font-size: 14px;
  line-height: 1.4;
  color: var(--ds-ink);
}

.activity-item-meta {
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ds-muted);
  word-break: break-word;
}

.activity-item-time {
  flex-shrink: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-faint);
}

@media (max-width: 1200px) {
  .activity-card--recharge,
  .activity-card--ai {
    grid-column: span 12;
  }
}

@media (max-width: 640px) {
  .activity-card {
    padding: 18px;
  }

  .activity-item {
    flex-direction: column;
  }

  .activity-item-time {
    font-size: 11px;
  }
}
.usage-link {
  color: var(--ds-accent);
  font-size: 13px;
  overflow-wrap: anywhere;
}
.usage-link:hover {
  text-decoration: underline;
}
.activity-grid > * {
  min-width: 0;
}
.activity-item-title {
  overflow-wrap: anywhere;
  white-space: normal;
}
</style>
