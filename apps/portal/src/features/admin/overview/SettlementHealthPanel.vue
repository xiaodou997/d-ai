<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from "vue";
import { useRoute } from "vue-router";
import { Activity, Copy, RefreshCw, TriangleAlert } from "lucide-vue-next";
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
  return (
    [
      h.controlPaused && "平台已手动暂停",
      h.reviewCount > 0 && `${h.reviewCount} 笔费用需要人工核对`,
      h.overdueCount > 0 && `${h.overdueCount} 笔费用已等待超过 30 秒`,
    ]
      .filter(Boolean)
      .join("，") || "暂停原因还需核实"
  );
});

const guidance = computed(() => {
  const h = snapshot.value;
  if (failed.value) return "暂时查不到计费状态。请先重试，仍然失败时联系技术同事。";
  if (!h) return "";
  if (h.admissionOpen) return "当前计费检查通过。若个别用户仍无法使用，请按请求编号查询。";
  const next = [];
  if (h.controlPaused) next.push("请先向值班负责人确认是否在维护");
  if (h.reviewCount) next.push("把待复核的请求编号交给结算负责人");
  if (h.overdueCount || !next.length) next.push("请技术同事检查结算是否积压");
  return "所有租户暂时都不能发起新的计费请求。" + next.join("。") + "。恢复前请提醒客户不要连续重试。";
});

const copied = ref("");
const handoff = computed(() => {
  const h = snapshot.value;
  if (!h || h.admissionOpen) return "";
  const examples = (h.blockers ?? [])
    .slice(0, 3)
    .map((r) => r.requestId)
    .join("、");
  return [
    "平台已暂停接收新的计费请求，涉及所有租户。",
    reasons.value + "。",
    "检查时间 " + new Date(h.checkedAt).toLocaleString("zh-CN", { hour12: false }) + "。",
    examples ? "可核对的请求编号 " + examples + "。" : "",
  ].join("");
});
async function copyHandoff() {
  const text = handoff.value;
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    if (text === handoff.value) copied.value = "已复制，尚未发送。";
  } catch {
    if (text === handoff.value) copied.value = "请手动选择上方说明并复制。";
  }
}

const columns: DsTableColumn[] = [
  { key: "requestId", title: "请求编号", mono: true },
  { key: "tenantId", title: "租户编号", mono: true },
  { key: "status", title: "原因", width: 122 },
  { key: "attempts", title: "失败次数", width: 100, align: "right" },
  { key: "sealedTime", title: "进入结算时间", width: 184 },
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
  copied.value = "";
  controller?.abort();
  const current = (controller = new AbortController());
  loading.value = true;
  try {
    const { settlement } = await platformAdminApi.getDashboardAlerts(current.signal);
    if (current.signal.aborted) return;
    if (typeof settlement?.admissionOpen !== "boolean" || !settlement.checkedAt)
      throw new Error("missing settlement state");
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
  <section class="settlement-health" :class="{ blocked, compact, failed }" aria-label="结算健康">
    <header>
      <div class="health-title">
        <TriangleAlert v-if="blocked || failed" :size="18" aria-hidden="true" />
        <Activity v-else :size="18" aria-hidden="true" />
        <h2>AI 计费状态</h2>
        <DsTag v-if="failed" tone="warning">状态未知</DsTag>
        <DsTag v-else-if="snapshot" :tone="blocked ? 'danger' : 'positive'">
          {{ blocked ? "全局暂停新请求" : "允许新请求" }}
        </DsTag>
        <DsTag v-else>正在检查</DsTag>
      </div>
      <div class="health-actions">
        <small v-if="snapshot"
          >检查于 {{ new Date(snapshot.checkedAt).toLocaleTimeString("zh-CN", { hour12: false }) }}</small
        >
        <RouterLink v-if="compact" to="/admin/overview/operations">查看运维监控</RouterLink>
        <DsButton size="sm" :loading="loading" @click="refresh">
          <template #icon><RefreshCw :size="14" /></template>
          {{ failed ? "重试" : "检查结算" }}
        </DsButton>
      </div>
    </header>
    <p v-if="failed" role="alert">{{ guidance }}</p>
    <template v-else-if="snapshot">
      <p v-if="blocked" role="alert">{{ reasons }}。</p>
      <p v-if="blocked || !compact" class="guidance">{{ guidance }}</p>
      <details v-if="blocked && !compact" class="handoff">
        <summary>转交给同事</summary>
        <p>{{ handoff }}</p>
        <DsButton size="sm" @click="copyHandoff"><Copy :size="14" />复制交接说明</DsButton>
        <span role="status">{{ copied }}</span>
      </details>
      <template v-if="!compact">
        <dl>
          <div>
            <dt>等待结算</dt>
            <dd>{{ snapshot.pendingCount }} 笔</dd>
          </div>
          <div>
            <dt>最久等待</dt>
            <dd>{{ snapshot.pendingCount ? age(snapshot.oldestPendingSeconds) : "—" }}</dd>
          </div>
          <div>
            <dt>待复核</dt>
            <dd>{{ snapshot.reviewCount }} 笔</dd>
          </div>
          <div>
            <dt>有异常记录的租户</dt>
            <dd>{{ snapshot.blockerTenants }} 个</dd>
          </div>
          <div>
            <dt>租户待扣</dt>
            <dd>{{ formatUnitPriceUSD(snapshot.openTenantDueMicro / 1_000_000) }}</dd>
          </div>
          <div>
            <dt>用户待扣</dt>
            <dd>{{ formatUnitPriceUSD(snapshot.openUserDueMicro / 1_000_000) }}</dd>
          </div>
        </dl>
        <details v-if="snapshot.blockers?.length" open>
          <summary>需要核对的使用记录 · 每类显示最早的 20 笔</summary>
          <DsTable :columns="columns" :rows="snapshot.blockers" row-key="requestId" aria-label="阻塞请求">
            <template #cell-requestId="{ row }">
              <RouterLink
                :to="{
                  name: 'ai-usage-detail',
                  params: { requestId: row.requestId },
                  query: { returnTo: route.fullPath },
                }"
              >
                {{ row.requestId }}
              </RouterLink>
            </template>
            <template #cell-status="{ row }">
              <DsTag :tone="row.status === 'review' ? 'danger' : 'warning'">{{
                row.status === "review" ? "待复核" : "过账超时"
              }}</DsTag>
            </template>
            <template #cell-sealedTime="{ row }">{{
              new Date(row.sealedTime).toLocaleString("zh-CN", { hour12: false })
            }}</template>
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
.blocked {
  border-color: var(--ds-danger);
}
.compact:not(.blocked):not(.failed) {
  padding: 10px 18px;
}
.settlement-health .guidance {
  color: var(--ds-ink-soft);
  line-height: 1.65;
}
.handoff {
  background: var(--ds-panel-muted);
  border-radius: var(--ds-radius-control);
  padding: 12px 16px;
  margin-top: 12px;
}
.handoff summary {
  margin: 0;
}
.handoff p {
  margin: 8px 0;
  color: var(--ds-ink-soft);
  user-select: text;
  line-height: 1.65;
  overflow-wrap: anywhere;
}
.handoff span {
  font-size: 12px;
  color: var(--ds-ink-soft);
  margin-inline-start: 8px;
}
header,
.health-title,
.health-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
header {
  justify-content: space-between;
}
.health-title {
  color: var(--ds-ink);
}
.blocked .health-title,
.blocked p[role="alert"] {
  color: var(--ds-danger);
}
h2 {
  font-size: 15px;
  margin: 0;
}
small,
dt {
  color: var(--ds-muted);
  font-size: 12px;
}
p,
summary,
a {
  font-size: 13px;
}
p {
  margin: 12px 0 0;
  color: var(--ds-warning);
}
a {
  color: var(--ds-accent);
  overflow-wrap: anywhere;
}
dl {
  display: grid;
  gap: 14px;
  grid-template-columns: repeat(auto-fit, minmax(126px, 1fr));
  margin: 18px 0 0;
}
dd {
  margin: 6px 0 0;
  color: var(--ds-ink);
  font-size: 16px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
summary {
  margin: 16px 0 10px;
  cursor: pointer;
  font-weight: 600;
}
</style>
