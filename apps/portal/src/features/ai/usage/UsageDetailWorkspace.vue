<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ScrollText } from "lucide-vue-next";
import { useAuthStore } from "@/stores/auth";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsEmpty, DsSkeleton } from "@/shared/ui";
import { recordsApi, type RequestRecord } from "./recordsApi";
import { copyRecordText, object, recordPath, recordRole, recordTitle } from "./recordPresentation";
import { workspaceProjectsApi, type ProjectOrigin } from "@/api/workspaceProjects";
import { diagnosticsApi, type DiagnosticGrant } from "@/api/workspaceDiagnostics";
import { requestReadFailure } from "./supportLookup";
import UsageFeeReturn from "./components/UsageFeeReturn.vue";
import RecordDetailContent from "./components/RecordDetailContent.vue";
const route = useRoute(),
  router = useRouter(),
  auth = useAuthStore();
const role = computed(() => recordRole(auth.userInfo?.userType));
const record = ref<RequestRecord | null>(null),
  busy = ref(false),
  error = ref("");
const refundBusy = ref(false),
  debugBusy = ref(false),
  debugError = ref("");
const debug = ref<unknown>(null);
const debugGrants = ref<DiagnosticGrant[]>([]),
  debugGrantID = ref("");
const projectOrigin = ref<ProjectOrigin | null>(null),
  projectError = ref("");
const debugParts = computed(() =>
  Object.entries(object(debug.value)).map(([key, value]) => ({
    key,
    title:
      (
        {
          request_params: "请求参数",
          request_messages: "请求消息",
          request_headers: "请求头",
          response_message: "响应内容",
          response_headers: "响应头",
          media_refs: "媒体引用",
          request: "请求",
          response: "响应",
        } as Record<string, string>
      )[key] || key,
    text: JSON.stringify(value, null, 2),
  })),
);
const returnTo = computed(() => {
  const value = String(route.query.returnTo || "");
  // Return only to this role's local area. Route guards still enforce capabilities.
  return value.startsWith(`/${role.value}/`) && !value.includes("\\") ? value : recordPath(role.value);
});
const lookupTarget = computed(() =>
  role.value === "customer"
    ? recordPath(role.value)
    : {
        path: recordPath(role.value),
        query: { lookup: "1" },
        state: { reportVisit: crypto.randomUUID?.() ?? String(Date.now()) },
      },
);
const returnLabel = computed(() => {
  const path = returnTo.value.split("?")[0];
  if (path.startsWith("/tenant/users/directory/")) return "用户详情";
  if (path === "/admin/dashboard") return "仪表盘";
  if (path === "/tenant/overview/business") return "业务概览";
  if (path === "/admin/overview/operations") return "运维监控";
  return "";
});
let controller: AbortController | undefined, debugController: AbortController | undefined;
async function load(id: string) {
  controller?.abort();
  debugController?.abort();
  debugBusy.value = false;
  const active = new AbortController();
  controller = active;
  projectOrigin.value = null;
  projectError.value = "";
  record.value = null;
  busy.value = true;
  error.value = "";
  debug.value = null;
  debugGrants.value = [];
  debugGrantID.value = "";
  debugError.value = "";
  refundBusy.value = false;
  try {
    const result = await recordsApi.detail(id, active.signal);
    if (!active.signal.aborted) {
      if (!result || result.request_id !== id || !result.charge) {
        error.value = "返回的编号或扣费信息不完整，请核对请求编号后重查。";
        return;
      }
      record.value = result;
      if (role.value === "customer") void loadProjectOrigin(id, active.signal);
      if (role.value === "admin") void loadDebugGrants(active.signal);
    }
  } catch (e) {
    if (!active.signal.aborted) error.value = requestReadFailure(e, role.value);
  } finally {
    if (!active.signal.aborted) busy.value = false;
  }
}
async function loadProjectOrigin(id: string, signal: AbortSignal) {
  try {
    const origin = await workspaceProjectsApi.requestOrigin(id, signal);
    if (!signal.aborted) projectOrigin.value = origin;
  } catch (e) {
    if (signal.aborted || (e instanceof Error && "status" in e && e.status === 404)) return;
    projectError.value = "项目来源暂时无法读取，刷新可重试。费用记录不受影响。";
  }
}
async function loadDebugGrants(signal: AbortSignal) {
  try {
    const page = await diagnosticsApi.grants("admin", undefined, signal);
    if (!signal.aborted) {
      debugGrants.value = (page.items ?? []).filter(
        (g) => g.active && Date.parse(g.expires_at) > Date.now() && ["thread", "task"].includes(g.target_kind),
      );
      if (!debugGrants.value.some((g) => g.id === debugGrantID.value)) {
        debugController?.abort();
        debug.value = null;
        debugBusy.value = false;
      }
    }
  } catch (e) {
    if (!signal.aborted) {
      debug.value = null;
      debugError.value = e instanceof Error ? e.message : "授权列表读取失败";
    }
  }
}
watch(debugGrantID, () => {
  debugController?.abort();
  debug.value = null;
  debugBusy.value = false;
});
const debugExpiryTimer = window.setInterval(() => {
  if (
    debug.value &&
    !debugGrants.value.some((g) => g.id === debugGrantID.value && Date.parse(g.expires_at) > Date.now())
  ) {
    debugController?.abort();
    debug.value = null;
  }
}, 1000);
const debugRefreshTimer = window.setInterval(() => {
  if (debug.value !== null && !debugBusy.value && controller) void loadDebugGrants(controller.signal);
}, 15000);
async function readDebug() {
  if (!record.value || !debugGrantID.value) return;
  debugController?.abort();
  const active = new AbortController();
  debugController = active;
  debugBusy.value = true;
  debugError.value = "";
  debug.value = null;
  try {
    const payload = await recordsApi.debug(record.value.request_id, debugGrantID.value, active.signal);
    if (
      !active.signal.aborted &&
      debugGrants.value.some(
        (g) => g.id === debugGrantID.value && g.active && Date.parse(g.expires_at) > Date.now(),
      )
    )
      debug.value = payload;
  } catch (e) {
    if (!active.signal.aborted) debugError.value = e instanceof Error ? e.message : "读取失败";
  } finally {
    if (!active.signal.aborted) debugBusy.value = false;
  }
}
watch(
  () => [String(route.params.requestId || ""), auth.userInfo] as const,
  ([id]) => {
    void load(id);
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  controller?.abort();
  debugController?.abort();
  window.clearInterval(debugExpiryTimer);
  window.clearInterval(debugRefreshTimer);
});
</script>
<template>
  <div class="record-detail-root">
    <PortalPagePanel
      fill
      :icon="ScrollText"
      :breadcrumbs="[
        { label: '智能服务' },
        { label: returnLabel || recordTitle(role), to: returnTo },
        { label: '请求详情' },
      ]"
      description="核对结果、扣费和处理记录"
    >
      <template #actions>
        <DsButton @click="router.push(returnTo)">{{
          returnLabel ? "返回" + returnLabel : "返回列表"
        }}</DsButton>
        <DsButton v-if="record" @click="copyRecordText(record.request_id)">复制请求编号</DsButton>
        <DsButton v-if="record" :disabled="busy || refundBusy" @click="load(record.request_id)"
          >刷新记录</DsButton
        >
      </template>
      <div class="record-detail-page">
        <DsSkeleton v-if="busy" />
        <DsEmpty
          v-else-if="error || !record"
          title="无法读取请求详情"
          :description="error || '请求不存在或不可访问'"
          ><template #action
            ><DsButton @click="load(String(route.params.requestId))">重试</DsButton>
            <DsButton @click="router.push(lookupTarget)">按时间查找</DsButton>
            <DsButton v-if="role === 'admin'" @click="router.push('/admin/settlement/recharges')"
              >查充值订单</DsButton
            ></template
          ></DsEmpty
        >
        <template v-else>
          <p v-if="!record.execution_available" class="record-detail-note">
            当前查不到完整的执行过程，仍可核对下方的费用和用量记录。
          </p>
          <RecordDetailContent :record="record" :role="role">
            <UsageFeeReturn
              v-if="(auth.userInfo?.userType === 1 || auth.userInfo?.userType === 2) && record.charge.state === 'posted'"
              :key="record.request_id"
              :record="record"
              @busy="refundBusy = $event"
              @refresh="load(record.request_id)"
            />
          </RecordDetailContent>
          <section
            v-if="role === 'customer' && (projectOrigin || projectError)"
            class="record-detail-section"
            aria-label="项目来源"
          >
            <h2>项目来源</h2>
            <template v-if="projectOrigin"
              ><p>{{ projectOrigin.project_title || "原项目已删除或不可用" }}</p>
              <p>项目 ID：{{ projectOrigin.project_id }}</p>
              <p>助手运行 ID：{{ projectOrigin.run_id }}</p></template
            >
            <p v-else role="status">{{ projectError }}</p>
          </section>
          <section v-if="role === 'admin'" class="record-detail-section">
            <h2>限时调试内容</h2>
            <p>先选择所有者授予你的授权，仅可读取该授权期间采集的对应请求。历史未授权内容不可读取。</p>
            <el-select v-model="debugGrantID" placeholder="选择有效的调试授权" aria-label="调试授权"
              ><el-option
                v-for="grant in debugGrants"
                :key="grant.id"
                :value="grant.id"
                :label="`${grant.purpose} · ${grant.target_id.slice(0, 8)}`"
            /></el-select>
            <el-button :disabled="!debugGrantID" :loading="debugBusy" @click="readDebug"
              >读取调试内容</el-button
            >
            <p v-if="debugError" role="alert">
              {{ debugError }}。若提示不可用，该请求可能未采集或已过保留期；其他读取错误可重试。
            </p>
            <details v-for="part in debugParts" :key="part.key">
              <summary>{{ part.title }}</summary>
              <el-button link @click="copyRecordText(part.text)">复制</el-button>
              <pre>{{ part.text }}</pre>
            </details>
            <pre v-if="debug !== null && !debugParts.length">{{ JSON.stringify(debug, null, 2) }}</pre>
          </section>
        </template>
      </div>
    </PortalPagePanel>
  </div>
</template>
<style scoped>
.record-detail-root {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}
.record-detail-page {
  display: grid;
  gap: 18px;
  padding: 24px;
  min-width: 0;
}
.record-detail-note {
  color: var(--ds-muted);
  font-size: 13px;
  margin: 0;
}
.record-detail-section {
  padding: 20px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel);
  min-width: 0;
}
.record-detail-section h2 {
  font-size: 15px;
  margin: 0 0 12px;
}
.record-detail-section p {
  color: var(--ds-muted);
  font-size: 12px;
}
.record-detail-section > .el-input {
  max-width: 520px;
  margin-right: 12px;
  margin-bottom: 12px;
}
.record-detail-section details {
  margin-top: 12px;
}
.record-detail-section summary {
  cursor: pointer;
  font-size: 13px;
}
.record-detail-section pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 420px;
  overflow: auto;
  font-size: 12px;
}
@media (max-width: 640px) {
  .record-detail-page {
    padding: 12px;
    gap: 14px;
  }
  .record-detail-section {
    padding: 14px;
  }
}
</style>
