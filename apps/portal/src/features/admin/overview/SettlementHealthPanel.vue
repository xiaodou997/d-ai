<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from "vue";
import { useRoute } from "vue-router";
import { Activity, RefreshCw, TriangleAlert } from "lucide-vue-next";
import { platformAdminApi } from "@/api/platformAdmin";
import type { SettlementHealth } from "@/api/types/admin";
import { DsButton, DsTable, DsTag, type DsTableColumn } from "@/shared/ui";
import { formatUnitPriceUSD } from "@/shared/currency";

defineProps<{ compact?: boolean }>();
const route = useRoute();
const snapshot = shallowRef<SettlementHealth>();
const loading = ref(false);
const failed = ref(false);
const blocked = computed(() => snapshot.value?.admissionOpen === false);
const reasons = computed(() => {
  const h = snapshot.value;
  if (!h) return "";
  return [
    h.controlPaused && "已手动暂停准入",
    h.reviewCount > 0 && `${h.reviewCount} 笔待人工复核`,
    h.overdueCount > 0 && `${h.overdueCount} 笔等待过账超过 30 秒`
  ].filter(Boolean).join("，");
});

const columns: DsTableColumn[] = [
  { key: "requestId", title: "请求 ID", mono: true },
  { key: "tenantId", title: "租户 ID", mono: true },
  { key: "status", title: "原因", width: 122 },
  { key: "attempts", title: "失败次数", width: 100, align: "right" },
  { key: "sealedTime", title: "封存时间", width: 184 }
];

function age(seconds: number) {
  if (seconds < 60) return `${seconds} 秒`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`;
  return `${Math.floor(seconds / 3600)} 小时 ${Math.floor(seconds / 60) % 60} 分`;
}

let controller: AbortController | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;
async function refresh() {
  clearTimeout(timer);
  controller?.abort();
  const current = controller = new AbortController();
  loading.value = true;
  try {
    const { settlement } = await platformAdminApi.getDashboardAlerts(current.signal);
    if (current.signal.aborted) return;
    if (typeof settlement?.admissionOpen !== "boolean" || !settlement.checkedAt) throw new Error("missing settlement state");
    snapshot.value = settlement;
    failed.value = false;
  } catch {
    if (current.signal.aborted) return;
    snapshot.value = undefined;
    failed.value = true;
  } finally {
    if (!current.signal.aborted) {
      loading.value = false;
      if (!document.hidden) timer = setTimeout(refresh, 15_000);
    }
  }
}
function visibilityChanged() {
  if (document.hidden) clearTimeout(timer);
  else void refresh();
}
onMounted(() => {
  document.addEventListener("visibilitychange", visibilityChanged);
  void refresh();
});
onUnmounted(() => {
  controller?.abort();
  clearTimeout(timer);
  document.removeEventListener("visibilitychange", visibilityChanged);
});
defineExpose({ refresh });
</script>

<template>
  <section v-if="!compact || blocked || failed" class="settlement-health" :class="{ blocked }" aria-label="结算健康">
    <header>
      <div class="health-title">
        <TriangleAlert v-if="blocked || failed" :size="18" aria-hidden="true" />
        <Activity v-else :size="18" aria-hidden="true" />
        <h2>结算健康</h2>
        <DsTag v-if="failed" tone="warning">状态未知</DsTag>
        <DsTag v-else-if="snapshot" :tone="blocked ? 'danger' : 'positive'">
          {{ blocked ? "全局暂停新请求" : "允许新请求" }}
        </DsTag>
        <DsTag v-else>正在检查</DsTag>
      </div>
      <div class="health-actions">
        <small v-if="snapshot">实时 · {{ new Date(snapshot.checkedAt).toLocaleTimeString("zh-CN", { hour12: false }) }}</small>
        <RouterLink v-if="compact" to="/admin/overview/operations">查看运维监控</RouterLink>
        <DsButton size="sm" :loading="loading" @click="refresh">
          <template #icon><RefreshCw :size="14" /></template>
          {{ failed ? "重试" : "检查结算" }}
        </DsButton>
      </div>
    </header>
    <p v-if="failed" role="alert">无法读取结算状态。请检查服务和数据库连接。</p>
    <template v-else-if="snapshot">
      <p v-if="blocked" role="alert">{{ reasons }}。请核对请求记录与账务流水。</p>
      <template v-if="!compact">
        <dl>
          <div><dt>待结算</dt><dd>{{ snapshot.pendingCount }} 笔</dd></div>
          <div><dt>最久等待</dt><dd>{{ snapshot.pendingCount ? age(snapshot.oldestPendingSeconds) : "—" }}</dd></div>
          <div><dt>待复核</dt><dd>{{ snapshot.reviewCount }} 笔</dd></div>
          <div><dt>阻塞记录涉及租户</dt><dd>{{ snapshot.blockerTenants }} 个</dd></div>
          <div><dt>租户待扣</dt><dd>{{ formatUnitPriceUSD(snapshot.openTenantDueMicro / 1_000_000) }}</dd></div>
          <div><dt>用户待扣</dt><dd>{{ formatUnitPriceUSD(snapshot.openUserDueMicro / 1_000_000) }}</dd></div>
        </dl>
        <details v-if="snapshot.blockers?.length" open>
          <summary>阻塞请求 · 每类显示最早封存的 20 条</summary>
          <DsTable :columns="columns" :rows="snapshot.blockers" row-key="requestId" aria-label="阻塞请求">
            <template #cell-requestId="{ row }">
              <RouterLink :to="{ name: 'ai-usage-detail', params: { requestId: row.requestId }, query: { returnTo: route.fullPath } }">
                {{ row.requestId }}
              </RouterLink>
            </template>
            <template #cell-status="{ row }">
              <DsTag :tone="row.status === 'review' ? 'danger' : 'warning'">{{ row.status === "review" ? "待复核" : "过账超时" }}</DsTag>
            </template>
            <template #cell-sealedTime="{ row }">{{ new Date(row.sealedTime).toLocaleString("zh-CN", { hour12: false }) }}</template>
          </DsTable>
        </details>
      </template>
    </template>
  </section>
</template>

<style scoped>
.settlement-health {
  min-width: 0;
  padding: 18px 20px;
  background: var(--ds-panel);
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
}
.blocked { border-color: var(--ds-danger); }
header, .health-title, .health-actions { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; }
header { justify-content: space-between; }
.health-title { color: var(--ds-ink); }
.blocked .health-title, .blocked p { color: var(--ds-danger); }
h2 { font-size: 15px; margin: 0; }
small, dt { color: var(--ds-muted); font-size: 12px; }
p, summary, a { font-size: 13px; }
p { margin: 12px 0 0; color: var(--ds-warning); }
a { color: var(--ds-accent); overflow-wrap: anywhere; }
dl { display: grid; gap: 14px; grid-template-columns: repeat(auto-fit, minmax(126px, 1fr)); margin: 18px 0 0; }
dd { margin: 6px 0 0; color: var(--ds-ink); font-size: 16px; font-weight: 650; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
summary { margin: 16px 0 10px; cursor: pointer; font-weight: 600; }
</style>
