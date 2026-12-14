<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from "vue";
import { DsButton, DsEmpty, DsInput, DsSelect } from "@/shared/ui";
import { diagnosticsApi, type DiagnosticConsent, type DiagnosticContent, type DiagnosticEvent, type DiagnosticGrant, type DiagnosticRole } from "@/api/workspaceDiagnostics";
import { runtimeTaskApi as customerTasks } from "@/api/aiCustomer";
import { runtimeTaskApi as tenantTasks } from "@/api/aiTenant";
const props = defineProps<{ role: DiagnosticRole; identity: string }>();
const grants = ref<DiagnosticGrant[]>([]), events = ref<DiagnosticEvent[]>([]);
const grantCursor = ref(""), eventCursor = ref("");
const targets = ref<{ id: string; label: string }[]>([]);
const form = reactive<DiagnosticConsent>({ target_kind: "thread", target_id: "", admin_id: "", purpose: "", minutes: 30 });
const busy = ref(false), sending = ref(false), error = ref(""), targetError = ref("");
const confirmation = ref<DiagnosticConsent | null>(null), preview = ref<DiagnosticContent | null>(null);
const now = ref(Date.now());
let epoch = 0, targetEpoch = 0, key = "", disposed = false;
let controller: AbortController | undefined, targetController: AbortController | undefined, readController: AbortController | undefined;
const revokeKeys = new Map<string, string>();
const kindNames: Record<string, string> = { thread: "会话", task: "任务", file: "文件", artifact: "成果" };
const actions: Record<string, string> = { grant: "创建授权", revoke: "撤回授权", read: "读取内容", download: "下载文件", capture: "采集调试" };
const active = (grant: DiagnosticGrant) => grant.active && Date.parse(grant.expires_at) > now.value;
const options = computed(() => targets.value.map(item => ({ value: item.id, label: `${item.label} · ${item.id.slice(0, 8)}` })));
const selected = computed(() => targets.value.find(item => item.id === form.target_id));
const valid = computed(() => !!selected.value && !!form.admin_id.trim() && !!form.purpose.trim() && !sending.value);
function clearRead() { readController?.abort(); preview.value = null; }
async function load(append: "grants" | "events" | "" = "") {
  controller?.abort(); controller = new AbortController(); const signal = controller.signal, current = epoch;
  busy.value = true; error.value = "";
  try {
    const [g, e] = await Promise.all([diagnosticsApi.grants(props.role, append === "grants" ? grantCursor.value : undefined, signal), diagnosticsApi.events(props.role, append === "events" ? eventCursor.value : undefined, signal)]);
    if (signal.aborted || current !== epoch) return;
    grants.value = append === "grants" ? [...grants.value, ...(g.items ?? [])] : (g.items ?? []); grantCursor.value = g.next_cursor || "";
    events.value = append === "events" ? [...events.value, ...(e.items ?? [])] : (e.items ?? []); eventCursor.value = e.next_cursor || "";
    if (preview.value && !grants.value.some(g => g.id === preview.value?.grant_id && active(g))) clearRead();
  } catch (e) { if (!signal.aborted && current === epoch) { error.value = e instanceof Error ? e.message : "授权记录读取失败"; clearRead(); } }
  finally { if (!signal.aborted && current === epoch) busy.value = false; }
}
async function loadTargets() {
  targetController?.abort(); targetController = new AbortController(); const signal = targetController.signal, current = ++targetEpoch;
  targets.value = []; form.target_id = ""; targetError.value = "";
  if (props.role === "admin") return;
  try {
    let result: { id: string; label: string }[];
    if (form.target_kind === "task") {
      const page = await (props.role === "tenant" ? tenantTasks : customerTasks).listTasks({ limit: 100, owner_scope: props.role === "tenant" ? "tenant" : "user" });
      result = page.items.filter(t => !t.permissions.read_only).map(t => ({ id: t.id, label: `${t.model || "任务"} · ${t.status}` }));
    } else result = await diagnosticsApi.targets(props.role, form.target_kind, signal);
    if (!signal.aborted && current === targetEpoch) targets.value = result;
  } catch (e) { if (!signal.aborted && current === targetEpoch) targetError.value = e instanceof Error ? e.message : "内容列表读取失败"; }
}
watch(form, () => { confirmation.value = null; key = ""; }, { flush: "sync" });
watch(() => form.target_kind, () => { void loadTargets(); });
watch(() => [props.identity, props.role], () => {
  epoch++; clearRead(); confirmation.value = null; key = ""; revokeKeys.clear(); grants.value = []; events.value = []; form.admin_id = ""; form.purpose = "";
  void load(); void loadTargets();
}, { immediate: true });
function review() { if (valid.value) { confirmation.value = { ...form, admin_id: form.admin_id.trim(), purpose: form.purpose.trim() }; key = crypto.randomUUID(); } }
async function create() {
  if (!confirmation.value || props.role === "admin" || sending.value) return;
  sending.value = true; error.value = ""; const current = epoch;
  try {
    await diagnosticsApi.create(props.role, confirmation.value, key);
    if (current === epoch && !disposed) { confirmation.value = null; key = ""; await load(); }
  } catch (e) { if (current === epoch && !disposed) error.value = e instanceof Error ? e.message : "授权未完成，可重试本次授权"; }
  finally { if (!disposed) sending.value = false; }
}
async function revoke(grant: DiagnosticGrant) {
  if (props.role === "admin" || sending.value) return;
  sending.value = true; error.value = ""; const current = epoch;
  const idempotencyKey = revokeKeys.get(grant.id) || crypto.randomUUID(); revokeKeys.set(grant.id, idempotencyKey);
  try { await diagnosticsApi.revoke(props.role, grant, idempotencyKey); if (current === epoch && !disposed) { clearRead(); await load(); } }
  catch (e) { if (current === epoch && !disposed) error.value = e instanceof Error ? e.message : "撤回未完成，请重试"; }
  finally { if (!disposed) sending.value = false; }
}
async function read(grant: DiagnosticGrant) {
  clearRead(); if (!active(grant)) return;
  readController = new AbortController(); const signal = readController.signal, current = epoch;
  error.value = "";
  try { const content = await diagnosticsApi.content(grant.id, signal); if (!signal.aborted && current === epoch && Date.parse(content.expires_at) > Date.now()) preview.value = content; }
  catch (e) { if (!signal.aborted && current === epoch) error.value = e instanceof Error ? e.message : "授权已失效或无法读取"; }
}
async function download() {
  const selected = preview.value; if (!selected?.file) return;
  readController?.abort(); readController = new AbortController(); const signal = readController.signal, current = epoch;
  try {
    const blob = await diagnosticsApi.file(selected.grant_id, selected.file.id, signal);
    if (signal.aborted || current !== epoch || Date.parse(selected.expires_at) <= Date.now()) return;
    const url = URL.createObjectURL(blob), link = document.createElement("a");
    link.href = url; link.download = "授权文件"; link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
  } catch (e) { if (!signal.aborted && current === epoch) { clearRead(); error.value = e instanceof Error ? e.message : "下载失败"; } }
}
const timer = window.setInterval(() => { now.value = Date.now(); if (preview.value && Date.parse(preview.value.expires_at) <= now.value) clearRead(); }, 1000);
const refresh = window.setInterval(() => { if (preview.value && !busy.value) void load(); }, 15000);
onBeforeUnmount(() => { disposed = true; epoch++; targetEpoch++; controller?.abort(); targetController?.abort(); clearRead(); window.clearInterval(timer); window.clearInterval(refresh); });
</script>
<template>
  <section class="diagnostics" aria-label="隐私与调试授权">
    <header><div><h2>{{ role === 'admin' ? '授予我的调试权限' : '隐私与调试授权' }}</h2><p>只向指定管理员开放选中的内容。默认 30 分钟，最长 1 小时，可随时撤回。</p></div><DsButton :disabled="busy || sending" @click="load()">刷新记录</DsButton></header>
    <form v-if="role !== 'admin'" class="diagnostics__form" @submit.prevent="review">
      <label>内容类型<DsSelect v-model="form.target_kind" :disabled="sending" :options="Object.entries(kindNames).map(([value, label]) => ({ value, label }))" /></label>
      <label>选择内容<DsSelect v-model="form.target_id" :disabled="sending" :options="options" placeholder="选择最近 100 项中的一项" /></label>
      <p v-if="targetError" role="alert">{{ targetError }} <DsButton @click="loadTargets">重试</DsButton></p>
      <label>管理员用户 ID<DsInput v-model="form.admin_id" :disabled="sending" maxlength="128" placeholder="由协助排查的管理员提供" /></label>
      <label>排查原因<DsInput v-model="form.purpose" :disabled="sending" maxlength="240" placeholder="说明希望排查的问题" /></label>
      <label>授权时长<DsSelect v-model="form.minutes" :disabled="sending" :options="[{ value: 15, label: '15 分钟' }, { value: 30, label: '30 分钟' }, { value: 60, label: '1 小时' }]" /></label>
      <DsButton :disabled="!valid" @click="review">核对授权范围</DsButton>
      <section v-if="confirmation" class="diagnostics__confirmation" aria-label="授权确认">
        <p>将「{{ selected?.label }}」授权给管理员 {{ confirmation.admin_id }}，有效期 {{ confirmation.minutes }} 分钟。</p>
        <p>{{ confirmation.target_kind === 'thread' ? '可查看本会话的用户消息和助手回复，并采集授权期间新发起请求的调试内容。' : confirmation.target_kind === 'task' ? '可查看本任务的输入与输出，并采集授权期间新发起请求的调试内容。' : '可查看并下载这一份文件或成果。' }} 其他内容不会随之开放。</p>
        <p>撤回或到期后停止访问与采集；已下载的内容无法远程收回。生成图片仍按原期限清理。</p>
        <DsButton variant="primary" :disabled="sending" @click="create">{{ sending ? '处理中…' : '确认授权' }}</DsButton>
      </section>
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
    <h3>授权记录</h3>
    <DsEmpty v-if="!grants.length && !busy" title="暂无调试授权" description="私人内容默认不会开放给管理员。" />
    <article v-for="grant in grants" :key="grant.id" class="diagnostics__grant">
      <div><strong>{{ kindNames[grant.target_kind] }} · {{ grant.target_id.slice(0, 8) }}</strong><p>{{ grant.purpose }}</p><p>管理员：{{ grant.admin_id }} · {{ active(grant) ? '有效至' : '已失效 · 原到期时间' }} {{ new Date(grant.expires_at).toLocaleString() }}</p></div>
      <DsButton v-if="role !== 'admin' && active(grant)" :disabled="sending" @click="revoke(grant)">撤回授权</DsButton>
      <DsButton v-if="role === 'admin' && active(grant)" @click="read(grant)">读取授权内容</DsButton>
    </article>
    <DsButton v-if="grantCursor" :disabled="busy" @click="load('grants')">更多授权</DsButton>
    <section v-if="preview" class="diagnostics__preview" aria-label="授权内容">
      <DsButton @click="clearRead">关闭内容</DsButton><p>有效至 {{ new Date(preview.expires_at).toLocaleString() }}</p>
      <pre v-if="preview.content">{{ JSON.stringify(preview.content, null, 2) }}</pre>
      <p v-if="preview.file">已授权文件：{{ preview.file.content_type }}，{{ preview.file.bytes }} 字节 <DsButton @click="download">下载授权文件</DsButton></p>
    </section>
    <h3>访问记录</h3><p>记录创建、撤回、采集和读取结果，保留 90 天。</p>
    <p v-if="!events.length && !busy">暂无访问记录。</p>
    <ul class="diagnostics__events"><li v-for="event in events" :key="event.id">{{ new Date(event.created_at).toLocaleString() }} · {{ actions[event.action] }} · {{ event.outcome === 'allowed' ? '允许' : '拒绝' }} · 操作者 {{ event.actor_id }}</li></ul>
    <DsButton v-if="eventCursor" :disabled="busy" @click="load('events')">更多访问记录</DsButton>
  </section>
</template>
<style scoped>
.diagnostics { display: grid; gap: 16px; padding: 20px; color: var(--ds-ink); border: 1px solid var(--ds-line); border-radius: var(--ds-radius-panel); background: var(--ds-panel); }
.diagnostics header, .diagnostics__grant { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.diagnostics h2, .diagnostics h3 { margin: 0; font-size: 15px; }
.diagnostics p, .diagnostics__events { margin: 4px 0; color: var(--ds-muted); font-size: 13px; line-height: 1.7; overflow-wrap: anywhere; }
.diagnostics__form { display: grid; gap: 12px; max-width: 680px; }
.diagnostics__form label { display: grid; gap: 6px; font-size: 13px; }
.diagnostics__confirmation, .diagnostics__preview { padding: 16px; border-radius: var(--ds-radius-control); background: var(--ds-paper); }
.diagnostics__grant { padding: 12px 0; border-bottom: 1px solid var(--ds-line); }
.diagnostics pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 360px; overflow: auto; }
</style>
