<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ScrollText } from "lucide-vue-next";
import { useAuthStore } from "@/stores/auth";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsEmpty, DsSkeleton } from "@/shared/ui";
import { recordsApi, type RequestRecord } from "./recordsApi";
import { copyRecordText, recordPath, recordRole, recordTitle } from "./recordPresentation";
import { workspaceProjectsApi, type ProjectOrigin } from "@/api/workspaceProjects";
import RequestDiagnostics from "./components/RequestDiagnostics.vue";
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
const refundBusy = ref(false);
const showDiagnostics = ref(false);
const projectOrigin = ref<ProjectOrigin | null>(null),
  projectError = ref("");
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
let controller: AbortController | undefined;
async function load(id: string) {
  controller?.abort();
  showDiagnostics.value = false;
  const active = new AbortController();
  controller = active;
  projectOrigin.value = null;
  projectError.value = "";
  record.value = null;
  busy.value = true;
  error.value = "";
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
watch(
  () => [String(route.params.requestId || ""), auth.userInfo] as const,
  ([id]) => {
    void load(id);
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  controller?.abort();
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
              v-if="
                (auth.userInfo?.userType === 1 || auth.userInfo?.userType === 2) &&
                record.charge.state === 'posted'
              "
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
          <section
            v-if="auth.userInfo?.userType === 1 || auth.userInfo?.userType === 2"
            class="record-detail-section"
          >
            <DsButton size="sm" :aria-expanded="showDiagnostics" @click="showDiagnostics = !showDiagnostics">
              {{ showDiagnostics ? "收起授权诊断" : "查看授权诊断" }}
            </DsButton>
            <RequestDiagnostics
              v-if="showDiagnostics"
              :key="record.request_id"
              :request-id="record.request_id"
            />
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
.record-detail-section :deep(.request-diagnostics) {
  margin-top: 14px;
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
