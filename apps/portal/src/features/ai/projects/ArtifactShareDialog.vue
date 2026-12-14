<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from "vue";
import { DsButton, DsInput, DsModal, DsSelect } from "@/shared/ui";
import { workspaceProjectsApi, type ArtifactGrant, type ArtifactShareInput, type ArtifactSharePreview } from "@/api/workspaceProjects";

// The owner page supplies only its currently selected immutable versions.
// identity changes invalidate private previews, even while requests are pending.
const props = defineProps<{
  open: boolean;
  identity: string;
  projectId?: string;
  artifacts: { id: string; label: string; expiresAt?: string }[];
}>();
const emit = defineEmits<{ close: []; shared: [grant: ArtifactGrant] }>();
const uid = useId();
const artifactId = ref("");
const recipient = ref("");
const days = ref<string | number>(7);
const preview = ref<ArtifactSharePreview | null>(null);
const imageUrl = ref("");
const error = ref("");
const loading = ref(false);
const sending = ref(false);
let epoch = 0;
let controller: AbortController | undefined;
let approved: ArtifactShareInput | undefined;
let key = "";
const options = computed(() => props.artifacts.map(a => ({ value: a.id, label: a.label, disabled: !!a.expiresAt && Date.parse(a.expiresAt) <= Date.now() })));
const canPreview = computed(() => artifactId.value && recipient.value.trim() && !loading.value && !sending.value);
const canSend = computed(() => !!preview.value && !loading.value && !sending.value);
function clearPreview() {
  epoch++;
  controller?.abort(); controller = undefined;
  preview.value = null; approved = undefined; key = ""; loading.value = false;
  if (imageUrl.value) URL.revokeObjectURL(imageUrl.value);
  imageUrl.value = "";
}
watch([artifactId, recipient, days, () => props.projectId, () => props.artifacts], () => { clearPreview(); error.value = ""; }, { deep: true });
watch([() => props.open, () => props.identity], () => { clearPreview(); error.value = ""; recipient.value = ""; artifactId.value = ""; });
function close() { if (!sending.value) { clearPreview(); emit("close"); } }
async function loadPreview() {
  if (!canPreview.value) return;
  clearPreview(); error.value = ""; loading.value = true;
  const current = epoch; controller = new AbortController();
  const body: ArtifactShareInput = { artifact_id: artifactId.value, recipient_user_id: recipient.value.trim(), expires_in_days: Number(days.value) as 1 | 7 | 30, ...(props.projectId ? { project_id: props.projectId } : {}) };
  try {
    const result = await workspaceProjectsApi.preview(body, controller.signal);
    if (current !== epoch || !props.open) return;
    let blob: Blob | undefined;
    if (result.artifact.kind === "image") {
      const file = result.artifact.attachments?.[0];
      if (!file) throw new Error("图片成果缺少附件，请重新选择。");
      blob = await workspaceProjectsApi.previewImage(file.id, controller.signal);
    }
    if (current !== epoch || !props.open) return;
    if (Date.parse(result.artifact.expires_at) <= Date.now()) throw new Error("这份成果已到期，请重新选择。");
    if (blob) imageUrl.value = URL.createObjectURL(blob);
    preview.value = result; approved = body; key = crypto.randomUUID();
  } catch (e) { if (current === epoch) error.value = e instanceof Error ? e.message : "预览失败"; }
  finally { if (current === epoch) loading.value = false; }
}
async function send() {
  if (!canSend.value || !approved || !preview.value) return;
  if (Date.parse(preview.value.artifact.expires_at) <= Date.now()) { clearPreview(); error.value = "成果已到期，请重新选择。"; return; }
  sending.value = true; error.value = ""; const current = epoch;
  try {
    // An uncertain response retries the same key and fixed selection.
    const grant = await workspaceProjectsApi.share(approved, key);
    if (current === epoch && props.open) { emit("shared", grant); clearPreview(); emit("close"); }
  } catch (e) { if (current === epoch) error.value = e instanceof Error ? e.message : "分享失败，可重试本次分享"; }
  finally { sending.value = false; }
}
const timer = window.setInterval(() => {
  if (preview.value && Date.parse(preview.value.artifact.expires_at) <= Date.now()) { clearPreview(); error.value = "成果已到期，请重新选择。"; }
}, 1000);
onBeforeUnmount(() => { clearPreview(); window.clearInterval(timer); });
</script>

<template>
  <DsModal :open="open" title="分享一份成果" @close="close">
    <div class="artifact-share">
      <p>选择已保存的成果版本。接收者只能查看这份内容，原始对话、提示词和项目中的其他资料保持私密。</p>
      <label :for="`${uid}-artifact`">成果版本</label>
      <DsSelect :id="`${uid}-artifact`" v-model="artifactId" :options="options" :disabled="sending" placeholder="选择要分享的成果" />
      <label :for="`${uid}-recipient`">接收者用户 ID</label>
      <DsInput :id="`${uid}-recipient`" v-model="recipient" :disabled="sending" placeholder="同租户的有效用户 ID" />
      <label :for="`${uid}-days`">有效期</label>
      <DsSelect :id="`${uid}-days`" v-model="days" :disabled="sending" :options="[{ value: 1, label: '1 天' }, { value: 7, label: '7 天' }, { value: 30, label: '30 天' }]" />
      <DsButton :disabled="!canPreview" @click="loadPreview">{{ loading ? '预览中…' : '预览接收者可见内容' }}</DsButton>
      <section v-if="preview" class="artifact-share__preview" aria-label="接收者可见内容">
        <p>接收者：{{ preview.recipient_user_id }}</p>
        <p>到期时间：{{ new Date(preview.artifact.expires_at).toLocaleString() }}</p>
        <pre v-if="preview.artifact.kind === 'text'">{{ preview.artifact.text }}</pre>
        <img v-else-if="imageUrl" :src="imageUrl" alt="本次分享的图片成果" />
      </section>
      <p class="artifact-share__notice">撤回会停止后续访问，已下载的副本无法远程收回。生成图片按原到期时间清理，分享不会延长期限。</p>
      <p v-if="error" role="alert">{{ error }}</p>
    </div>
    <template #footer>
      <DsButton :disabled="sending" @click="close">取消</DsButton>
      <DsButton variant="primary" :disabled="!canSend" @click="send">{{ sending ? '分享中…' : '确认分享这份成果' }}</DsButton>
    </template>
  </DsModal>
</template>
<style scoped>
.artifact-share { display: grid; gap: 10px; }
.artifact-share p { margin: 0; color: var(--ds-muted); font-size: 13px; line-height: 1.6; }
.artifact-share label { color: var(--ds-ink); font-size: 13px; }
.artifact-share__preview { padding: 16px; border: 1px solid var(--ds-line); border-radius: var(--ds-radius-panel); }
.artifact-share__preview pre { max-height: 240px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; color: var(--ds-ink); }
.artifact-share__preview img { display: block; max-width: 100%; max-height: 240px; margin: 12px auto 0; }
.artifact-share .artifact-share__notice { color: var(--ds-ink-soft); }
.artifact-share [role="alert"] { color: var(--ds-danger); }
</style>
