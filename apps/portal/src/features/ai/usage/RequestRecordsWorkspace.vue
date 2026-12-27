<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ScrollText } from "lucide-vue-next";
import { useAuthStore } from "@/stores/auth";
import { PortalPagePanel, PortalMetricGrid } from "@/platform";
import { DsTabs } from "@/shared/ui";
import RecordRangeSelector from "./components/RecordRangeSelector.vue";
import RecordFilters from "./components/RecordFilters.vue";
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
const initialWindow =
  !props.embedded &&
  role.value !== "admin" &&
  typeof route.query.from === "string" &&
  typeof route.query.to === "string"
    ? {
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
const stateKey = initialWindow ? `${baseKey}:overview` : lookup ? `${baseKey}:lookup` : baseKey;
const {
  filters,
  range,
  customRange,
  tab,
  attention,
  pageSize,
  rows,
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
  ...(role.value === "admin" ? adminViews : []),
]);
const notes = {
  review: "结算尚待复核。此处按请求时间筛选，全部阻塞项可在运维监控查看。",
  not_attempted: "仅包含明确未向上游发起调用的请求，已排除无法确认的记录。",
  charged_interrupted: "交付中断且租户或用户仍有实际扣款，已排除退款和零扣款。",
  refunded: "按原请求时间筛选已退款记录，实际退款时间可在详情查看。",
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
        <RecordRangeSelector
          :model-value="range"
          :custom-range="customRange"
          @update:model-value="changeRange"
          @update:custom-range="changeCustomRange"
        />
        <PortalMetricGrid
          v-if="tab !== 'all'"
          class="record-metrics"
          :class="{ 'record-metrics--customer': role === 'customer' }"
          :metrics="metrics"
          min-col-width="180px"
        />
        <p v-if="tab === 'all'" class="records-note">
          {{ timestamp(applied.from) }} 至 {{ timestamp(applied.to) }} ·
          包含成功、中断和失败的记录。请核对使用时间、账户和金额。
        </p>
        <p v-else class="records-note">
          {{ timestamp(applied.from) }} 至 {{ timestamp(applied.to) }} ·
          {{ attention ? notes[attention.key] : "概览包含正常与错误请求，切换这两个列表时统计范围不变。" }}
        </p>
        <DsTabs :tabs="tabs" :model-value="tab" @update:model-value="changeTab" />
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
        <RecordTable
          v-else-if="tab !== 'all'"
          :role="role"
          :errors="tab === 'errors'"
          :rows="rows"
          :busy="busy"
          :fixed-user="Boolean(userId)"
          :fill="!embedded"
          @detail="show"
        />
        <div class="records-pager">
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
