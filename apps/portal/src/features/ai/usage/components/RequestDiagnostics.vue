<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { diagnosticsApi, type DiagnosticGrant } from "@/api/workspaceDiagnostics";
import { copyRecordText, object } from "../recordPresentation";
import { recordsApi } from "../recordsApi";
const props = defineProps<{ requestId: string }>();
const loading = ref(false);
const debugBusy = ref(false);
const debugError = ref("");
const debug = ref<unknown>(null);
const debugGrants = ref<DiagnosticGrant[]>([]);
const debugGrantID = ref("");
let grantsReader: AbortController | undefined;
let contentReader: AbortController | undefined;
let expires: number | undefined;
let refresh: number | undefined;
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

function clearContent() {
  contentReader?.abort();
  debug.value = null;
  debugBusy.value = false;
  window.clearTimeout(expires);
  window.clearTimeout(refresh);
}
function selectedGrant() {
  return debugGrants.value.find(
    (grant) => grant.id === debugGrantID.value && grant.active && Date.parse(grant.expires_at) > Date.now(),
  );
}
function scheduleChecks() {
  window.clearTimeout(expires);
  window.clearTimeout(refresh);
  const grant = selectedGrant();
  if (!grant || debug.value === null) return;
  // Refresh consent while data is on screen. A failed check hides it immediately.
  expires = window.setTimeout(
    () => {
      clearContent();
      debugGrantID.value = "";
      debugError.value = "调试授权已到期。";
    },
    Math.min(Date.parse(grant.expires_at) - Date.now(), 2147483647),
  );
  refresh = window.setTimeout(loadGrants, 15000);
}
async function loadGrants() {
  grantsReader?.abort();
  const active = (grantsReader = new AbortController());
  loading.value = true;
  debugError.value = "";
  try {
    const page = await diagnosticsApi.grants("admin", undefined, active.signal);
    if (active.signal.aborted) return;
    debugGrants.value = (page.items ?? []).filter(
      (g) => g.active && Date.parse(g.expires_at) > Date.now() && ["thread", "task"].includes(g.target_kind),
    );
    if (debugGrantID.value && !selectedGrant()) {
      clearContent();
      debugGrantID.value = "";
      debugError.value = "当前授权已失效或无法核实，请重新选择。";
    } else scheduleChecks();
  } catch {
    if (active.signal.aborted) return;
    clearContent();
    debugGrantID.value = "";
    debugGrants.value = [];
    debugError.value = "暂时无法核实授权，已隐藏调试内容。请刷新授权后重试。";
  } finally {
    if (!active.signal.aborted) loading.value = false;
  }
}
watch(debugGrantID, clearContent, { flush: "sync" });
async function readDebug() {
  if (loading.value || debugBusy.value) return;
  clearContent();
  const grant = selectedGrant();
  if (!grant) {
    debugError.value = "请重新核对授权。";
    return;
  }
  const active = (contentReader = new AbortController());
  debugError.value = "";
  debugBusy.value = true;
  try {
    const value = await recordsApi.debug(props.requestId, grant.id, active.signal);
    if (active.signal.aborted) return;
    if (selectedGrant()?.id !== grant.id) {
      debugError.value = "调试授权已到期。";
      return;
    }
    debug.value = value;
    scheduleChecks();
  } catch {
    if (!active.signal.aborted) debugError.value = "读取失败，授权已撤回、已过期或未采集时无法查看。";
  } finally {
    if (!active.signal.aborted) debugBusy.value = false;
  }
}
onMounted(loadGrants);
onBeforeUnmount(() => {
  grantsReader?.abort();
  clearContent();
});
</script>
<template>
  <div class="request-diagnostics">
    <p>仅限已获授权的技术排查。只可读取授权期间采集的对应请求。</p>
    <p v-if="loading">正在核对授权…</p>
    <p v-else-if="!debugGrants.length && !debugError">没有可用的调试授权。</p>
    <el-select
      v-else-if="debugGrants.length"
      v-model="debugGrantID"
      placeholder="选择有效的调试授权"
      aria-label="调试授权"
      ><el-option
        v-for="grant in debugGrants"
        :key="grant.id"
        :value="grant.id"
        :label="`${grant.purpose} · ${grant.target_id.slice(0, 8)}`"
    /></el-select>
    <el-button :disabled="!debugGrantID || loading || debugBusy" :loading="debugBusy" @click="readDebug"
      >读取调试内容</el-button
    >
    <el-button :disabled="loading || debugBusy" @click="loadGrants">刷新授权</el-button>
    <p v-if="debugError" role="alert">{{ debugError }}</p>
    <details v-for="part in debugParts" :key="part.key">
      <summary>{{ part.title }}</summary>
      <el-button link @click="copyRecordText(part.text)">复制</el-button>
      <pre>{{ part.text }}</pre>
    </details>
    <pre v-if="debug !== null && !debugParts.length">{{ JSON.stringify(debug, null, 2) }}</pre>
  </div>
</template>
<style scoped>
.request-diagnostics {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  min-width: 0;
}
.request-diagnostics .el-select {
  width: min(380px, 100%);
}
p,
details,
pre {
  width: 100%;
  margin: 0;
  font-size: 13px;
  color: var(--ds-ink-soft);
}
p[role="alert"] {
  color: var(--ds-danger);
}
summary {
  cursor: pointer;
}
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 420px;
  overflow: auto;
  font-size: 12px;
}
</style>
