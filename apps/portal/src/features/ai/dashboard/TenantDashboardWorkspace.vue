<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, shallowRef } from "vue";
import { useRouter } from "vue-router";
import { BarChart3, RefreshCw } from "lucide-vue-next";

import { PortalPagePanel } from "@/platform";
import { DsButton, viewportPopperOptions } from "@/shared/ui";

import SupportLookup from "../usage/components/SupportLookup.vue";
import TenantWorkbenchRangeTabs from "@/components/workbench/TenantWorkbenchRangeTabs.vue";
import AiWorkbenchMetricsSection from "./components/AiWorkbenchMetricsSection.vue";
import AiWorkbenchChartsSection from "./components/AiWorkbenchChartsSection.vue";
import AiWorkbenchQualitySection from "./components/AiWorkbenchQualitySection.vue";
import {
  DEFAULT_WORKBENCH_RANGE_ID,
  WORKBENCH_RANGE_OPTIONS,
  buildWorkbenchRangeWindow,
  getWorkbenchRangeOption,
  isWorkbenchRangeId,
  type WorkbenchRangeId,
} from "@/components/workbench/workbenchRanges";
import { aiTenantApi } from "@/api/aiTenant";
import { formatUnitPriceUSD } from "@/shared/currency";
import { getUsageOverview, type UsageOverview, type UsageBucket } from "@/features/ai/usage";
import { sourceLabel } from "../usage/recordPresentation";

const router = useRouter();
const selectedRangeId = ref<WorkbenchRangeId>(DEFAULT_WORKBENCH_RANGE_ID);
const selectedRange = computed(() => getWorkbenchRangeOption(selectedRangeId.value));
const selectedRangeLabel = computed(() => selectedRangeId.value === "custom" ? "所选时段" : selectedRange.value.label);
const usage = shallowRef<UsageOverview>();
const customOpen = ref(false);
const customRange = ref<[Date, Date] | null>(null);
const customError = ref("");
type QueryWindow = { from: string; to: string };
const customWindow = shallowRef<QueryWindow>();
const displayed = shallowRef<{ window: QueryWindow; range: WorkbenchRangeId; checkedAt: Date }>();

function requestedWindow(): QueryWindow {
  if (selectedRangeId.value === "custom" && customWindow.value) return customWindow.value;
  const window = buildWorkbenchRangeWindow(selectedRange.value);
  return { from: window.date_from, to: window.date_to };
}
function openRecords() {
  if (!displayed.value || analysisLoading.value) return;
  void router.push({ path: "/tenant/ai/usage", query: { ...displayed.value.window }, state: { reportVisit: crypto.randomUUID() } });
}
const access = shallowRef<{ groups?: number; models?: number; keys?: number }>({});
const failed = ref(false);
const missingAccess = ref(false);
const analysisLoading = ref(false);
const aiLoading = ref(false);
const loading = computed(() => aiLoading.value || analysisLoading.value);
let controller: AbortController | undefined;
let accessVersion = 0;

const percent = (n: number, total: number) =>
  total ? (n / total).toLocaleString("zh-CN", { style: "percent", maximumFractionDigits: 2 }) : "—";
const number = (value?: number) => (value == null ? "—" : value.toLocaleString("zh-CN"));
const net = (item: UsageBucket) => (item.user_charged_micro - item.user_refunded_micro) / 1_000_000;

const accessMetrics = computed(() => [
  {
    key: "group-count",
    label: "自有分组数",
    value: number(access.value.groups),
    hint: "当前租户创建的零售分组",
    loading: aiLoading.value,
  },
  {
    key: "model-count",
    label: "可用模型数",
    value: number(access.value.models),
    hint: "已配置上游和零售价的模型",
    loading: aiLoading.value,
  },
  {
    key: "api-key-count",
    label: "API 密钥数",
    value: number(access.value.keys),
    hint: "当前租户创建的密钥",
    loading: aiLoading.value,
  },
]);

const signalMetrics = computed(() => {
  const t = usage.value?.total;
  return [
    { key: "requests", label: "请求总数", value: number(t?.requests), hint: selectedRangeLabel.value },
    {
      key: "error-rate",
      label: "明确错误率",
      value: t ? percent(t.errors, t.requests) : "—",
      hint: t ? `${number(t.errors)} 次明确错误` : "",
    },
    {
      key: "tokens",
      label: "Token 使用量",
      value: t?.token_samples ? number(t.total_tokens) : "—",
      hint: t ? `${number(t.token_samples)} 次请求报告用量` : "",
    },
    {
      key: "latency",
      label: "平均耗时",
      value: t?.avg_total_ms == null ? "—" : `${Math.round(t.avg_total_ms)} ms`,
      hint: "有耗时记录的请求",
    },
  ];
});

const topModels = computed(() =>
  (usage.value?.models || []).map((item) => ({
    model_code: item.key || "未记录模型",
    request_count: item.requests,
    total_tokens: item.total_tokens,
    net_tenant_payable_usd: (item.tenant_net_micro ?? 0) / 1_000_000,
  })),
);
const usageInsightSummary = computed(
  () => `${selectedRangeLabel.value}共 ${number(usage.value?.total.requests)} 次请求`,
);
const sourceColors: Record<string, string> = {
  api_key: "--ds-info",
  web_chat: "--ds-positive",
  web_image: "--ds-warning",
  web_video: "--ds-accent",
  workspace: "--ds-accent-hover",
};
const sourceInsights = computed(() =>
  (usage.value?.sources || []).map((item) => ({
    key: item.key,
    label: sourceLabel(item.key) || "未知来源",
    colorToken: sourceColors[item.key] || "--ds-muted",
    requestCount: item.requests,
    errorRateText: percent(item.errors, item.requests),
    shareText: percent(item.requests, usage.value?.total.requests || 0),
    amountText: formatUnitPriceUSD(net(item)),
    tokensText: item.token_samples ? number(item.total_tokens) : "—",
  })),
);
const topUserInsights = computed(() =>
  (usage.value?.users || []).map((item) => ({
    key: item.key,
    userLabel: item.user_name || item.key || "租户自身调用",
    requestCount: item.requests,
    totalAmountUSD: net(item),
    amountText: formatUnitPriceUSD(net(item)),
    errorRateText: percent(item.errors, item.requests),
    lastActiveText: item.last_active ? new Date(item.last_active).toLocaleString("zh-CN") : "—",
  })),
);

async function fetchAccessOverview() {
  const version = ++accessVersion;
  aiLoading.value = true;
  const results = await Promise.allSettled([
    aiTenantApi.listMyGroups(),
    aiTenantApi.listAvailableModels(),
    aiTenantApi.listApiKeys(),
  ]);
  if (version !== accessVersion) return;
  const [groups, models, keys] = results;
  access.value = {
    groups: groups.status === "fulfilled" ? (groups.value.total ?? groups.value.items?.length) : undefined,
    models: models.status === "fulfilled" ? (models.value.total ?? models.value.items?.length) : undefined,
    keys: keys.status === "fulfilled" ? (keys.value.total ?? keys.value.items?.length) : undefined,
  };
  missingAccess.value = results.some((result) => result.status === "rejected");
  aiLoading.value = false;
}

async function refreshRangeData() {
  controller?.abort();
  const current = (controller = new AbortController());
  const range = selectedRangeId.value;
  const window = requestedWindow();
  const previous = displayed.value;
  const sameWindow =
    previous?.range === range &&
    (range !== "custom" || (window.from === previous.window.from && window.to === previous.window.to));
  if (!sameWindow) {
    usage.value = undefined;
    displayed.value = undefined;
  }
  failed.value = false;
  analysisLoading.value = true;
  try {
    const result = await getUsageOverview(window, current.signal);
    if (!current.signal.aborted) {
      usage.value = result;
      displayed.value = { window, range, checkedAt: new Date() };
    }
  } catch {
    if (!current.signal.aborted) failed.value = true;
  } finally {
    if (!current.signal.aborted) analysisLoading.value = false;
  }
}

function fetchData() {
  void fetchAccessOverview();
  void refreshRangeData();
}

const handleRangeChange = (rangeId: string) => {
  if (!isWorkbenchRangeId(rangeId)) return;
  customOpen.value = rangeId === "custom";
  customError.value = "";
  if (customOpen.value) {
    const previous = customWindow.value;
    if (!previous) {
      customRange.value = null;
      return;
    }
    customRange.value = [new Date(previous.from), new Date(previous.to)];
  }
  if (selectedRangeId.value === rangeId) return;
  selectedRangeId.value = rangeId;
  void refreshRangeData();
};

function applyCustomRange(value: [Date, Date] | null) {
  customRange.value = value;
  const [from, to] = value || [];
  if (!from || !to || !(from < to) || to.getTime() - from.getTime() > 93 * 86_400_000) {
    customError.value = "请选择不超过 93 天的有效时间范围，当前报表保持原范围。";
    return;
  }
  customError.value = "";
  customWindow.value = { from: from.toISOString(), to: to.toISOString() };
  selectedRangeId.value = "custom";
  void refreshRangeData();
}

onMounted(fetchData);
onBeforeUnmount(() => {
  accessVersion++;
  controller?.abort();
});
</script>

<template>
  <div class="ai-dashboard-page">
    <PortalPagePanel
      fill
      :icon="BarChart3"
      :breadcrumbs="[{ label: '概览' }, { label: '业务概览' }]"
      description="观察 AI 服务资产、调用规模、使用结构与质量信号。"
    >
      <template #actions>
        <TenantWorkbenchRangeTabs
          :model-value="customOpen ? 'custom' : selectedRangeId"
          :options="WORKBENCH_RANGE_OPTIONS"
          :loading="loading"
          aria-label="AI 工作台分析窗口"
          @update:model-value="handleRangeChange"
        />
        <el-button @click="router.push('/tenant/ai/models/prices')">价格表</el-button>
        <el-button @click="router.push('/tenant/developer/keys')">API 密钥</el-button>
        <el-button type="primary" :loading="loading" @click="fetchData">
          <template #icon><RefreshCw :size="15" /></template>
          刷新
        </el-button>
      </template>

      <div class="ai-dashboard-body">
        <SupportLookup role="tenant" class="tenant-lookup" />
        <div class="applied-range">
          <div v-if="customOpen" class="custom-range">
            <el-date-picker
              :model-value="customRange"
              :popper-options="viewportPopperOptions"
              type="datetimerange"
              start-placeholder="开始时间"
              end-placeholder="结束时间"
              range-separator="至"
              @update:model-value="customRange = $event"
              @change="applyCustomRange"
            />
            <span v-if="customError" role="alert">{{ customError }}</span>
            <span v-else-if="!customWindow">选择起止时间后更新报表，最长 93 天。</span>
          </div>
          <span v-if="displayed && (!customOpen || !customWindow || customError)">
            报表范围 {{ new Date(displayed.window.from).toLocaleString("zh-CN") }} 至
            {{ new Date(displayed.window.to).toLocaleString("zh-CN") }}
          </span>
          <DsButton size="sm" variant="link" :disabled="!displayed || analysisLoading" @click="openRecords"
            >查看本期记录</DsButton
          >
        </div>
        <div v-if="failed || missingAccess" class="dashboard-warning" role="alert">
          {{ [failed && "用量数据", missingAccess && "部分服务资产"].filter(Boolean).join("、") }}暂时无法加载
          <span v-if="failed && displayed"
            >保留上次成功结果，更新于 {{ displayed.checkedAt.toLocaleString("zh-CN") }}。</span
          >
          <el-button size="small" @click="fetchData">重试</el-button>
        </div>
        <AiWorkbenchMetricsSection
          :access-metrics="accessMetrics"
          :signal-metrics="signalMetrics"
          :range-label="selectedRangeLabel"
        />

        <AiWorkbenchChartsSection
          v-if="!failed || usage"
          :top-models="topModels"
          :model-loading="analysisLoading"
          :source-items="sourceInsights"
          :source-loading="analysisLoading"
          :source-summary="usageInsightSummary"
          :range-label="selectedRangeLabel"
        />

        <AiWorkbenchQualitySection
          v-if="!failed || usage"
          :user-insights="topUserInsights"
          :users-loading="analysisLoading"
          :range-label="selectedRangeLabel"
        />
      </div>
    </PortalPagePanel>
  </div>
</template>

<style scoped>
.tenant-lookup { margin: 16px; }
.applied-range,
.custom-range {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
  font-size: 12px;
  line-height: 1.65;
  color: var(--ds-ink-soft);
}
.applied-range {
  padding: 12px 20px;
  background: var(--ds-panel-muted);
}
.custom-range {
  max-width: 100%;
}
.custom-range [role="alert"] {
  color: var(--ds-danger);
}
.custom-range :deep(.el-date-editor) {
  max-width: 100%;
  min-width: 0;
}

.dashboard-warning {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  color: var(--ds-warning);
  background: var(--ds-warning-soft);
  padding: 12px 16px;
  border-radius: var(--ds-radius-control);
}
.ai-dashboard-page {
  display: flex;
  flex: 1;
  min-height: 0;
  min-width: 0;
  flex-direction: column;
}

/* 面板 body 无内边距,三个区块在同卡内以 1px 分隔线分区(见 AiWorkbenchSection) */
.ai-dashboard-body {
  display: flex;
  flex: 1;
  min-height: 0;
  flex-direction: column;
}
</style>
