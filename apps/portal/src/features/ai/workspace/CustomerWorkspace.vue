<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from "vue";
import { ChartColumn, RefreshCw } from "lucide-vue-next";
import { useRouter } from "vue-router";
import { PortalContentCard, PortalMetricGrid, PortalPagePanel } from "@/platform";
import { DsButton, DsSelect, DsSkeleton, DsTable, DsTag, type DsTableColumn } from "@/shared/ui";
import { formatMultiplier } from "@/platform/ai/utils";
import { PortalImageJobTable } from "@/platform/ai/images";
import { formatUSD as formatUsageUSD, UsageTokenCell, requestSourceOptions } from "@/platform/ai/usage";
import { aiCustomerApi } from "@/api/aiCustomer";
import { platformCustomerApi } from "@/api/platformCustomer";
import { getUsageOverview, listCustomerUsageRecords, type CustomerUsageLog, type UsageOverview } from "../usage";
import { chargeLabel } from "../usage/recordsApi";
import { sourceLabel } from "../usage/recordPresentation";
import type { AiVisibleGroup, ChatSession, ConsoleImageJob } from "@/api/types/aiCustomer";
import { formatDisplayUSD, formatUnitPriceUSD } from "@/shared/currency";
import { netMicro, sevenDayWindow } from "./usageWindow";
import CustomerUsageCharts from "./CustomerUsageCharts.vue";

const router = useRouter();
const source = ref("all");
const sources = [{ label: "全部来源", value: "all" }, ...requestSourceOptions, { label: "网页视频", value: "web_video" }];
const selectedSource = computed(() => source.value === "all" ? undefined : source.value);
const period = shallowRef(sevenDayWindow());
const report = shallowRef<UsageOverview>();
const usageLogs = shallowRef<CustomerUsageLog[]>([]);
const recentSessions = shallowRef<ChatSession[]>([]);
const recentJobs = shallowRef<ConsoleImageJob[]>([]);
const groups = shallowRef<AiVisibleGroup[]>([]);
const balance = shallowRef<Awaited<ReturnType<typeof platformCustomerApi.getBalance>>>();
const accountLoading = ref(false);
const usageLoading = ref(false);
const accountErrors = ref<string[]>([]);
const usageErrors = ref<string[]>([]);
let accountRead: AbortController | undefined;
let usageRead: AbortController | undefined;

const money = (micro: number) => formatUnitPriceUSD(micro / 1_000_000);
const count = (n: number) => n.toLocaleString("zh-CN");
const timestamp = (value: string | number) => value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
const metrics = computed(() => {
  const total = report.value?.total;
  const b = balance.value;
  return [
    { label: "可用额度", value: b ? formatDisplayUSD(b.availableUsd) : "—",
      hint: b ? `余额 ${formatDisplayUSD(b.remainingUsd)} · 透支 ${money(Number(b.outstandingDebtMicroUsd ?? 0))}` : "" },
    { label: "七天净扣款", value: total ? money(netMicro(total)) : "—",
      hint: total ? `原扣 ${money(total.user_charged_micro)} · 已退 ${money(total.user_refunded_micro)}` : "" },
    { label: "请求次数", value: total ? count(total.requests) : "—",
      hint: total ? `含 ${count(total.errors)} 次明确错误` : "" },
    { label: "Token 用量", value: total?.token_samples ? count(total.total_tokens) : "—",
      hint: total?.token_samples ? `输入 ${count(total.input_tokens)} · 输出 ${count(total.output_tokens)}` : total ? "暂无已报告用量" : "" }
  ];
});
const sessionColumns: DsTableColumn[] = [
  { key: "title", title: "标题" }, { key: "model_code", title: "模型" },
  { key: "updated_at", title: "时间", width: 166 }, { key: "actions", title: "操作", width: 80 }
];
const logColumns: DsTableColumn[] = [
  { key: "model", title: "模型" }, { key: "source", title: "来源", width: 106 },
  { key: "tokens", title: "Token" }, { key: "state", title: "结算状态", width: 110 },
  { key: "cost", title: "净扣款", width: 118, align: "right" },
  { key: "created_at", title: "时间", width: 176 }, { key: "action", title: "操作", width: 80 }
];

async function loadUsage() {
  usageRead?.abort();
  const current = usageRead = new AbortController();
  const { signal } = current;
  const window = period.value = sevenDayWindow();
  const filter = selectedSource.value;
  usageLoading.value = true;
  report.value = undefined;
  usageLogs.value = [];
  usageErrors.value = [];
  const [summary, records] = await Promise.allSettled([
    getUsageOverview({ from: window.from, to: window.to, source: filter, time_zone: window.zone }, signal),
    listCustomerUsageRecords({ date_from: window.from, date_to: window.to, request_source: filter, limit: 10 }, signal)
  ]);
  if (signal.aborted) return;
  if (summary.status === "fulfilled") report.value = summary.value;
  else usageErrors.value.push("用量统计");
  if (records.status === "fulfilled") usageLogs.value = records.value.items;
  else usageErrors.value.push("最近记录");
  usageLoading.value = false;
}

async function loadAccount() {
  accountRead?.abort();
  const current = accountRead = new AbortController();
  accountLoading.value = true;
  accountErrors.value = [];
  const [funds, access, sessions, images] = await Promise.allSettled([
    platformCustomerApi.getBalance(false), aiCustomerApi.listMyGroups(),
    aiCustomerApi.listWorkspaceChatSessions({ limit: 6 }, current.signal),
    aiCustomerApi.listWorkspaceImageJobs({ limit: 6 }, current.signal)
  ]);
  if (current.signal.aborted) return;
  if (funds.status === "fulfilled") balance.value = funds.value;
  else { balance.value = undefined; accountErrors.value.push("账户余额"); }
  if (access.status === "fulfilled") groups.value = access.value.items || [];
  else { groups.value = []; accountErrors.value.push("可用分组"); }
  if (sessions.status === "fulfilled") recentSessions.value = sessions.value.items || [];
  else { recentSessions.value = []; accountErrors.value.push("最近对话"); }
  if (images.status === "fulfilled") recentJobs.value = images.value.items || [];
  else { recentJobs.value = []; accountErrors.value.push("最近生图"); }
  accountLoading.value = false;
}

function refresh() {
  void loadUsage();
  void loadAccount();
}
function openRecords(from = period.value.from, to = period.value.to) {
  void router.push({
    path: "/customer/usage",
    query: { from, to, source: selectedSource.value },
    state: { reportVisit: crypto.randomUUID() }
  });
}
function openSession(session: ChatSession) {
  void router.push(session.assistant_bound
    ? `/customer/workbench/sessions/${session.id}`
    : { path: "/customer/workbench/chat", query: { session: session.id } });
}

let dayTimer: ReturnType<typeof setTimeout>;
function followCalendar() {
  clearTimeout(dayTimer);
  if (document.hidden) return;
  const next = sevenDayWindow();
  if (next.from !== period.value.from || next.zone !== period.value.zone) void loadUsage();
  dayTimer = setTimeout(followCalendar, Math.max(1000, Date.parse(next.to) - Date.now() + 100));
}

watch(source, loadUsage);
onMounted(() => {
  refresh();
  followCalendar();
  document.addEventListener("visibilitychange", followCalendar);
});
onUnmounted(() => {
  clearTimeout(dayTimer);
  document.removeEventListener("visibilitychange", followCalendar);
  usageRead?.abort();
  accountRead?.abort();
});
</script>

<template>
  <PortalPagePanel :icon="ChartColumn" :breadcrumbs="[{ label: '我的服务' }, { label: '用量概览' }]"
    :description="`近七个自然日 · ${period.days[0].key} 至 ${period.days[6].key}`">
    <template #actions>
      <DsSelect v-model="source" :options="sources" aria-label="请求来源" />
      <DsButton @click="openRecords()">使用记录</DsButton>
      <DsButton variant="primary" :loading="usageLoading || accountLoading" @click="refresh">
        <template #icon><RefreshCw :size="15" /></template>刷新
      </DsButton>
    </template>
    <div class="usage-body">
      <div v-if="usageErrors.length || accountErrors.length" class="notice" role="alert">
        {{ [...usageErrors, ...accountErrors].join("、") }}暂时无法加载
        <DsButton size="sm" @click="refresh">重试</DsButton>
      </div>
      <PortalMetricGrid :metrics="metrics" min-col-width="190px" />
      <DsSkeleton v-if="usageLoading" />
      <CustomerUsageCharts v-else-if="report" :period="period" :report="report" @details="openRecords" />

      <PortalContentCard v-if="!usageErrors.includes('最近记录')" title="最近记录" description="当前筛选范围内最新的十笔结算，含免收与退款" body-padding="none">
        <template #actions><DsButton size="sm" @click="openRecords()">查看全部</DsButton></template>
        <DsTable :frame="false" :columns="logColumns" :rows="usageLogs" row-key="request_id"
          :loading="usageLoading" empty-title="暂无调用记录">
          <template #cell-model="{ row }">{{ row.model || "—" }}</template>
          <template #cell-source="{ row }">{{ sourceLabel(row.source) }}</template>
          <template #cell-state="{ row }"><DsTag :tone="row.charge.state === 'posted' ? 'positive' : 'neutral'">{{ chargeLabel(row) }}</DsTag></template>
          <template #cell-cost="{ row }">{{ money(row.charge.state === "refunded" ? 0 : row.charge.user_charged_micro) }}</template>
          <template #cell-tokens="{ row }">
            <UsageTokenCell dense :prompt="row.tokens.input" :completion="row.tokens.output"
              :cache-read="row.tokens.cache_read" :cache-write="row.tokens.cache_write" :reasoning="row.tokens.reasoning" />
          </template>
          <template #cell-created_at="{ row }">{{ timestamp(row.created_at) }}</template>
          <template #cell-action="{ row }">
            <DsButton size="sm" variant="link" @click="router.push({ path: '/customer/usage/' + encodeURIComponent(row.request_id), query: { returnTo: '/customer/usage/overview' } })">详情</DsButton>
          </template>
        </DsTable>
      </PortalContentCard>

      <PortalContentCard v-if="!accountErrors.includes('可用分组')" title="可用分组" description="分组决定可用模型和实际计费倍率">
        <template #actions><DsButton size="sm" @click="router.push('/customer/services/models')">查看模型定价</DsButton></template>
        <div class="groups">
          <DsTag v-for="group in groups.slice(0, 6)" :key="group.id">{{ group.name }} ×{{ formatMultiplier(group.effective_user_multiplier) }}</DsTag>
          <span v-if="groups.length">共 {{ groups.length }} 个，已启用 {{ groups.filter(g => g.status === 'active').length }} 个</span>
          <span v-else-if="!accountLoading">暂无可用分组，请联系管理员开通。</span>
        </div>
      </PortalContentCard>

      <div class="recent">
        <PortalContentCard v-if="!accountErrors.includes('最近对话')" title="最近对话">
          <template #actions><DsButton size="sm" @click="router.push('/customer/workbench/chat')">进入对话</DsButton></template>
          <DsTable :frame="false" :columns="sessionColumns" :rows="recentSessions" row-key="id"
            :loading="accountLoading" empty-title="暂无对话">
            <template #cell-title="{ row }">{{ row.title || "新对话" }}</template>
            <template #cell-updated_at="{ row }">{{ timestamp(row.updated_at) }}</template>
            <template #cell-actions="{ row }"><DsButton variant="link" @click="openSession(row)">打开</DsButton></template>
          </DsTable>
        </PortalContentCard>
        <PortalContentCard v-if="!accountErrors.includes('最近生图')" title="最近生图">
          <template #actions><DsButton size="sm" @click="router.push('/customer/workbench/images')">进入生图</DsButton></template>
          <PortalImageJobTable :jobs="recentJobs" :format-u-s-d="formatUsageUSD" />
        </PortalContentCard>
      </div>
    </div>
  </PortalPagePanel>
</template>

<style scoped>
.usage-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 18px; padding: 24px; }
.recent { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 540px), 1fr)); gap: 16px; }
.groups, .notice { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font-size: 13px; color: var(--ds-muted); }
.notice { padding: 10px 14px; color: var(--ds-warning); border-radius: var(--ds-radius-control); background: var(--ds-warning-soft); }
@media (max-width: 640px) { .usage-body { padding: 14px; gap: 14px; } }
</style>
