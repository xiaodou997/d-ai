<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ScrollText } from "lucide-vue-next";
import { useAuthStore } from "@/stores/auth";
import { PortalPagePanel, PortalMetricGrid } from "@/platform";
import { DsTabs } from "@/shared/ui";
import RecordRangeSelector from "@/components/workbench/RecordRangeSelector.vue";
import RecordFilters from "./components/RecordFilters.vue";
import UsageRefundResults from "./components/UsageRefundResults.vue";
import SupportResults from "./components/SupportResults.vue";
import RecordTable from "./components/RecordTable.vue";
import { adminViews, useRecordList } from "./composables/useRecordList";
import { recordRole, recordPath, recordTitle, timestamp } from "./recordPresentation";
import type { RequestRecord } from "./recordsApi";
const props = defineProps<{ userId?: string; embedded?: boolean }>();
const auth = useAuthStore(),
  route = useRoute(),
  router = useRouter();
const role = computed(() => recordRole(auth.userInfo?.userType));
const container = ref<HTMLElement | null>(null);
const baseKey = `usage-records:v2:${auth.userInfo?.sub}:${auth.userInfo?.tenantId}:${role.value}:${route.path}:${props.userId || ""}`;
const upstreamAccountID =
  typeof route.query.upstream_account_id === "string" ? route.query.upstream_account_id : undefined;
const visit = router.options.history.state.reportVisit;
const refundLink = role.value === "admin" && route.query.refund === "1";
const initialWindow =
  !props.embedded &&
  (role.value !== "admin" || refundLink) &&
  typeof route.query.from === "string" &&
  typeof route.query.to === "string"
    ? {
        refunds: refundLink,
        visit: typeof visit === "string" ? visit : undefined,
        from: route.query.from,
        to: route.query.to,
        source: typeof route.query.source === "string" ? route.query.source : "",
      }
    : undefined;
const lookup =
  !props.embedded &&
  role.value !== "customer" &&
  !initialWindow &&
  !upstreamAccountID &&
  route.query.lookup === "1"
    ? { visit: typeof visit === "string" ? visit : undefined }
    : undefined;
const stateKey = refundLink ? `${baseKey}:refunds` : initialWindow ? `${baseKey}:overview` : lookup ? `${baseKey}:lookup` : baseKey;
const {
  filters,
  range,
  customRange,
  tab,
  attention,
  byRefundTime,
  refundWindowIssue,
  changeRefundTime,
  pageSize,
  rows,
  summary,
  busy,
  failure,
  metrics,
  applied,
  history,
  nextCursor,
  search,
  changeRange,
  changeCustomRange,
  refresh,
  reset,
  changeTab,
  changePageSize,
  next,
  previous,
  save,
} = useRecordList(role, stateKey, props.userId, container, upstreamAccountID, initialWindow, lookup);
const tabs = computed(() => [
  ...(!props.embedded && role.value !== "customer" ? [{ key: "all", label: "客户查单" }] : []),
  { key: "requests", label: "请求记录" },
  { key: "errors", label: "错误请求" },
  ...adminViews.filter((view) => role.value === "admin" || (role.value === "tenant" && view.key === "refunded")),
]);
const notes = {
  review: "结算尚待复核。此处按请求时间筛选，全部阻塞项可在运维监控查看。",
  not_attempted: "仅包含明确未向上游发起调用的请求，已排除无法确认的记录。",
  charged_interrupted: "交付中断且租户或用户仍有实际扣款，已排除退款和零扣款。",
  refunded: "按原请求时间核对已经退回的使用费。",
};
function show(row: RequestRecord) {
  save();
  void router.push({
    path: `${recordPath(role.value)}/${encodeURIComponent(row.request_id)}`,
    query: { returnTo: route.fullPath },
  });
}
</script>
<template>
  <div class="record-page-root">
    <component
      :is="embedded ? 'section' : PortalPagePanel"
      :fill="!embedded"
      :icon="ScrollText"
      :breadcrumbs="[{ label: '智能服务' }, { label: recordTitle(role) }]"
      description="按请求查看调用用量与实际扣款"
    >
      <div ref="container" class="records-workspace" :class="{ 'records-workspace--embedded': embedded }">
        <DsTabs class="records-tabs" :tabs="tabs" :model-value="tab" @update:model-value="changeTab" />
        <RecordRangeSelector
          :model-value="range"
          :custom-range="customRange"
          @update:model-value="changeRange"
          @update:custom-range="changeCustomRange"
        />
        <PortalMetricGrid
          v-if="tab !== 'all'"
          class="record-metrics"
          :class="{ 'record-metrics--customer': role === 'customer', 'record-metrics--refunds': tab === 'refunded' }"
          :metrics="metrics"
          min-col-width="180px"
        />
        <p v-if="tab === 'all'" class="records-note">
          {{ timestamp(applied.from) }} 至 {{ timestamp(applied.to) }} ·
          包含成功、中断和失败的记录。请核对使用时间、账户和金额。
        </p>
        <div v-else-if="tab === 'refunded'" class="refund-window">
          <div v-if="role === 'admin'" class="refund-basis" role="group" aria-label="对账时间依据">
            <button type="button" :aria-pressed="byRefundTime" @click="changeRefundTime(true)">按退回时间</button>
            <button type="button" :aria-pressed="!byRefundTime" @click="changeRefundTime(false)">按原请求时间</button>
          </div>
          <span v-if="refundWindowIssue" role="alert">{{ refundWindowIssue }}</span>
          <strong v-else>{{ summary?.requests?.toLocaleString() ?? "—" }} 笔</strong>
          <span v-if="!refundWindowIssue">{{ byRefundTime ? "退回" : "原请求" }}时间 {{ timestamp(applied.from) }} 至 {{ timestamp(applied.to) }}（不含终点）</span>
          <RouterLink v-if="role === 'admin' && byRefundTime && !refundWindowIssue" :to="{ path: '/admin/settlement/recharges', query: { refund: '1', from: applied.from, to: applied.to } }">核对同期充值退款</RouterLink>
        </div>
        <p v-else class="records-note">
          {{ timestamp(applied.from) }} 至 {{ timestamp(applied.to) }} ·
          {{ attention ? notes[attention.key] : "概览包含正常与错误请求，切换这两个列表时统计范围不变。" }}
        </p>
        <RecordFilters
          v-model="filters"
          :role="role"
          :simple="tab === 'all'"
          :fixed-attempt="tab === 'not_attempted'"
          :fixed-user="Boolean(userId)"
          :busy="busy"
          @search="search"
          @reset="reset"
          @refresh="refresh"
        />
        <p v-if="failure" class="records-failure" role="alert">
          {{ failure }} <el-button link type="primary" @click="refresh">重试</el-button>
        </p>
        <p v-if="tab === 'errors'" class="records-note">
          明确报错的请求，费用与计费额度均免收；诊断记录按现有保留策略查询。
        </p>
        <SupportResults
          v-if="tab === 'all' && !failure"
          :role="role"
          :rows="rows"
          :busy="busy"
          @detail="show"
        />
        <UsageRefundResults
          v-else-if="tab === 'refunded' && !failure && !refundWindowIssue"
          :role="role"
          :rows="rows"
          :busy="busy"
          @detail="show"
        />
        <RecordTable
          v-else-if="tab !== 'all' && tab !== 'refunded'"
          :role="role"
          :errors="tab === 'errors'"
          :rows="rows"
          :busy="busy"
          :fixed-user="Boolean(userId)"
          :fill="!embedded"
          @detail="show"
        />
        <div v-if="!refundWindowIssue" class="records-pager">
          <span>第 {{ history.length + 1 }} 页</span
          ><el-select :model-value="pageSize" aria-label="每页条数" @update:model-value="changePageSize"
            ><el-option
              v-for="size in [20, 50, 100]"
              :key="size"
              :value="size"
              :label="`${size} 条 / 页`" /></el-select
          ><el-button :disabled="busy || !history.length" @click="previous">上一页</el-button
          ><el-button :disabled="busy || !nextCursor" @click="next">下一页</el-button>
        </div>
        <p v-if="tab === 'all'" class="records-note">
          查不到时请先核对用户名和时间。充值记录需在充值订单中查询。
        </p>
        <p v-else-if="tab === 'refunded'" class="records-note">
          使用费退回时同步登记。余额与额度分开核对，请勿相加。经营净扣款按原请求日更新，昨天使用、今天退回的费用会冲减昨天的净扣款。
        </p>
        <p v-else class="records-note">
          统计基于可查询的结算记录。执行记录、错误诊断与财务记录保留期不同，历史统计总量可能大于当前可浏览记录数。
        </p>
      </div>
    </component>
  </div>
</template>
<style scoped>
.record-page-root {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}
.records-workspace {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 14px;
  padding: 20px;
  min-width: 0;
  min-height: 0;
}
.records-workspace--embedded {
  padding: 0;
}
.records-workspace--embedded {
  flex: none;
  min-height: auto;
}
.records-workspace:not(.records-workspace--embedded) > :deep(.record-table--fill) {
  flex: 1 1 0;
  min-height: 220px;
}
.records-workspace .record-metrics {
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}
.record-metrics :deep(.ds-metric-card) {
  padding: 12px 14px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.record-metrics :deep(.ds-metric-card__value) {
  font-size: clamp(17px, 1.55vw, 24px);
  margin-top: 6px;
}
.record-metrics :deep(.ds-metric-card__hint) {
  margin-top: 4px;
  white-space: normal;
}
.records-workspace .record-metrics--customer {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}
@media (min-width: 1420px) {
  .records-workspace .record-metrics:not(.records-workspace .record-metrics--customer) {
    grid-template-columns: repeat(6, minmax(0, 1fr));
  }
}
@media (max-width: 900px) {
  .records-workspace .record-metrics,
  .records-workspace .record-metrics--customer {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 480px) {
  .records-workspace {
    padding: 14px;
  }
  .records-workspace .record-metrics {
    gap: 8px;
  }
  .record-metrics :deep(.ds-metric-card) {
    padding: 10px;
  }
  .record-metrics :deep(.ds-metric-card__value) {
    font-size: 16px;
  }
}
@media (max-width: 355px) {
  .records-workspace .record-metrics,
  .records-workspace .record-metrics--customer {
    grid-template-columns: minmax(0, 1fr);
  }
}
.records-tabs :deep(.ds-tabs__list) { flex-wrap: wrap; }
@media (max-width: 760px) {
  .records-tabs :deep(.ds-tabs__tab) { flex: 1 0 auto; padding: 0 7px; font-size: 12px; }
  .records-workspace .record-metrics--refunds :deep(.ds-metric-card__hint) { display: none; }
  .records-workspace .records-pager { gap: 5px; font-size: 11px; }
  .records-pager :deep(.el-select) { width: 96px; }
  .records-pager :deep(.el-button) { margin: 0; padding: 6px; }
}
.refund-window {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 14px;
  font-size: 12px;
  color: var(--ds-muted);
}
.refund-basis { display: inline-flex; gap: 4px; }
.refund-basis button {
  padding: 5px 9px;
  background: var(--ds-panel-muted);
  color: var(--ds-ink-soft);
  border: 0;
  border-radius: var(--ds-radius-control);
  cursor: pointer;
}
.refund-basis button[aria-pressed="true"] { background: var(--ds-accent-soft); color: var(--ds-accent); font-weight: 600; }
.refund-window [role="alert"] { color: var(--ds-danger); }
.refund-window strong { color: var(--ds-ink); }
.refund-window a { color: var(--ds-accent); }
@media (min-width: 901px) {
  .records-workspace .record-metrics.record-metrics--refunds { grid-template-columns: repeat(4, minmax(0, 1fr)); }
}
.records-note {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ds-muted);
}
.records-failure {
  color: var(--ds-danger);
  margin: 0;
}
.records-pager {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  align-items: center;
  gap: 10px;
  font-size: 12px;
  color: var(--ds-muted);
}
.records-pager :deep(.el-select) {
  width: 125px;
}
</style>
