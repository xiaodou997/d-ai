<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useRoute } from "vue-router";
import type { OperationQuery, OperationResponse } from "@/api";
import { platformAdminApi } from "@/api/platformAdmin";
import RecordRangeSelector from "@/components/workbench/RecordRangeSelector.vue";
import RefundTable from "@/components/workbench/RefundTable.vue";
import { buildWorkbenchRangeWindow, getWorkbenchRangeOption, type WorkbenchRangeId } from "@/components/workbench/workbenchRanges";
import { PortalMetricGrid } from "@/platform";
import { DsButton, DsFilterBar, DsPagination } from "@/shared/ui";
import { formatPaid, formatTime, partyText, refundMethodText } from "./rechargeDisplay";

type Query = OperationQuery<"admin-list-recharge-refunds">;
type Page = OperationResponse<"admin-list-recharge-refunds">;
defineEmits<{ detail: [row: { orderId: string; refundId: string }] }>();

const route = useRoute();
const range = ref<WorkbenchRangeId>("today");
const dates = ref<[Date, Date] | null>(null);
const method = ref<Query["method"] | "">("");
const keyword = ref("");
const applied = ref<Query>();
const result = ref<Page>();
const size = ref(20);
const busy = ref(false);
const failure = ref("");
let active: AbortController | undefined;

const metrics = computed(() => [
  { label: "退款笔数", value: result.value?.total.toLocaleString() ?? "—", hint: "已登记的充值退款" },
  { label: "退款合计", value: formatPaid(result.value?.totalMinor), hint: "全部匹配记录" },
  { label: "微信退款", value: formatPaid(result.value?.wechatMinor) },
  { label: "线下退款", value: formatPaid(result.value?.offlineMinor) },
]);
const usageLink = computed(() => {
  const q = applied.value;
  return q && {
    path: "/admin/ai/usage",
    state: { reportVisit: crypto.randomUUID?.() ?? String(Date.now()) },
    query: { refund: "1", from: new Date(q.timeFrom).toISOString(), to: new Date(q.timeTo).toISOString() },
  };
});

function invalidate() {
  active?.abort();
  result.value = undefined;
  failure.value = "";
  busy.value = false;
}
async function load(q: Query) {
  invalidate();
  const controller = (active = new AbortController());
  applied.value = q;
  busy.value = true;
  try {
    const data = await platformAdminApi.listRechargeRefunds(q, controller.signal);
    if (!controller.signal.aborted) result.value = data;
  } catch {
    if (!controller.signal.aborted) failure.value = "暂时无法读取退款明细，请重新查询。";
  } finally {
    if (!controller.signal.aborted) busy.value = false;
  }
}

function search() {
  const window = buildWorkbenchRangeWindow(getWorkbenchRangeOption(range.value));
  const [from, to] = range.value === "custom" ? dates.value || [] : [window.startAt, window.endAt];
  if (!from || !to || !(from < to) || to.getTime() - from.getTime() > 93 * 86400000) {
    invalidate();
    applied.value = undefined;
    failure.value = "请选择有效的起止时间，一次最多查询 93 天。";
    return;
  }
  void load({
    timeFrom: from.getTime(), timeTo: to.getTime(),
    keyword: keyword.value.trim() || undefined, method: method.value || undefined, page: 1, size: size.value,
  });
}
function reset() {
  keyword.value = "";
  method.value = "";
  range.value = "today";
  dates.value = null;
  search();
}
function changeRange(key: WorkbenchRangeId) {
  range.value = key;
  if (key === "custom" && !dates.value) {
    invalidate();
    applied.value = undefined;
    return;
  }
  search();
}
function changeDates(value: [Date, Date] | null) {
  dates.value = value;
  search();
}
function page(number: number) {
  if (applied.value) void load({ ...applied.value, page: number, size: size.value });
}
onMounted(() => {
  if (route.query.refund === "1" && typeof route.query.from === "string" && typeof route.query.to === "string") {
    range.value = "custom";
    dates.value = [new Date(route.query.from), new Date(route.query.to)];
  }
  search();
});
onBeforeUnmount(() => active?.abort());
</script>

<template>
  <section class="refund-report" aria-label="充值退款对账">
    <RecordRangeSelector :model-value="range" :custom-range="dates" @update:model-value="changeRange" @update:custom-range="changeDates" />
    <PortalMetricGrid :metrics="metrics" min-col-width="150px" />
    <div class="refund-note">
      <span v-if="applied">退款完成时间 {{ formatTime(applied.timeFrom) }} 至 {{ formatTime(applied.timeTo) }}（不含终点）</span>
      <span v-else>请选择退款完成时间</span>
      <RouterLink v-if="usageLink" :to="usageLink">核对同期使用费退回</RouterLink>
    </div>
    <DsFilterBar>
      <el-input v-model="keyword" aria-label="搜索退款凭证或原单" placeholder="订单号、退款凭证号、租户或用户" clearable maxlength="160" @keyup.enter="search" />
      <el-select v-model="method" aria-label="退款方式" placeholder="全部退款方式" clearable @change="search">
        <el-option label="微信退款" value="wechat" />
        <el-option label="线下退款" value="offline" />
      </el-select>
      <template #actions>
        <DsButton variant="primary" @click="search">查询</DsButton>
        <DsButton @click="reset">重置</DsButton>
      </template>
    </DsFilterBar>
    <p v-if="failure" role="alert">
      {{ failure }} <DsButton v-if="applied" variant="link" @click="load(applied)">重试</DsButton>
    </p>
    <RefundTable
      v-else-if="applied"
      label="已登记的充值退款"
      time-title="退款与登记时间"
      account-title="充值对象"
      original-title="原订单"
      empty-title="当前范围没有已登记的充值退款"
      :rows="result?.items || []"
      row-key="refundId"
      :busy="busy"
    >
      <template #time="{ row }">
        <strong>退款 {{ formatTime(row.refundedAt) }}</strong>
        <small>登记 {{ formatTime(row.recordedAt) }}</small>
      </template>
      <template #account="{ row }">
        <strong>{{ partyText(row) }}</strong>
        <small>{{ row.targetType === "user" ? "用户充值" : "租户充值" }}</small>
      </template>
      <template #amount="{ row }">
        <strong>{{ refundMethodText(row.method) }} {{ formatPaid(row.refundAmountMinor) }}</strong>
        <small>凭证 {{ row.refundReference }}</small>
        <small v-if="row.channelRefundId">微信 {{ row.channelRefundId }}</small>
      </template>
      <template #original="{ row }">
        <strong>{{ row.orderId }}</strong>
        <small>付款 {{ formatTime(row.paidAt) }}</small>
      </template>
      <template #actions="{ row }">
        <DsButton size="sm" variant="link" @click="$emit('detail', row)">查看原单</DsButton>
      </template>
    </RefundTable>
    <p class="refund-note">按实际完成时间统计。补登记的退款计入原退款日。手动充值撤回和 AI 使用费退回不计入这里的金额。</p>
    <DsPagination v-if="result && applied" :page="applied.page || 1" :page-size="size" :total="result.total" @update:page="page" @update:page-size="size = $event" />
  </section>
</template>

<style scoped>
.refund-report { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; padding: 18px; }
.refund-note { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 16px; margin: 0; color: var(--ds-muted); font-size: 12px; line-height: 1.6; }
.refund-note a { color: var(--ds-accent); }
[role="alert"] { margin: 0; color: var(--ds-danger); }
.refund-report :deep(.el-input) { max-width: 300px; }
.refund-report :deep(.el-select) { max-width: 156px; }
.refund-report :deep(.ds-metric-card) { padding: 12px 14px; overflow-wrap: anywhere; }
.refund-report :deep(.ds-metric-card__value) { font-size: 20px; }
@media (max-width: 560px) {
  .refund-report { padding: 12px; }
  .refund-report :deep(.ds-metric-card__hint) { display: none; }
  .refund-report :deep(.portal-metric-grid) { grid-template-columns: repeat(2,minmax(0,1fr)); gap: 8px; }
  .refund-report :deep(.ds-metric-card__value) { font-size: 16px; }
}
</style>
