<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { FolderOpen, Upload, FileText, Image } from "lucide-vue-next";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsEmpty, DsModal, DsSkeleton, DsTabs, DsTag } from "@/shared/ui";
import { assetsApi, type WorkspaceFile, type WorkspaceArtifact } from "@/api/workspaceAssets";
import {
  workspaceProjectsApi,
  type SharedArtifact,
  type ArtifactGrant,
  type TrashItem,
} from "@/api/workspaceProjects";
import { useWorkspaceContext, useWorkspaceMutation } from "../workbench/useWorkspaceContext";
import ArtifactShareDialog from "../projects/ArtifactShareDialog.vue";
const ArtifactPageImport = defineAsyncComponent(() => import("./ArtifactPageImport.vue"));
const { role, identity, root } = useWorkspaceContext(),
  route = useRoute(),
  actor = computed(() => (role.value === "tenant" ? "tenant" : "user"));
const tab = ref("files"),
  files = ref<WorkspaceFile[]>([]),
  artifacts = ref<WorkspaceArtifact[]>([]),
  shared = ref<SharedArtifact[]>([]),
  grants = ref<ArtifactGrant[]>([]),
  trash = ref<TrashItem[]>([]),
  cursor = ref(""),
  loading = ref(false),
  loadError = ref(""),
  notice = ref("");
const preview = ref<{
    title: string;
    text?: string;
    url?: string;
    expires?: string;
    fileID: string;
    grantID?: string;
    artifactID?: string;
    truncated?: boolean;
    contentType: string;
  }>(),
  deleting = ref<{ id: string; kind: "file" | "artifact"; name: string }>(),
  shareOpen = ref(false),
  upload = ref<HTMLInputElement>(),
  uploadFile = ref<File>();
const mutation = useWorkspaceMutation(),
  { busy, error } = mutation;
let epoch = 0,
  readEpoch = 0,
  controller: AbortController | undefined,
  readController: AbortController | undefined,
  refreshTimer: ReturnType<typeof setTimeout> | undefined;
const tabs = computed(() => [
  { key: "files", label: "我的文件" },
  { key: "artifacts", label: "我的成果" },
  ...(actor.value === "user"
    ? [
        { key: "shared", label: "分享给我" },
        { key: "grants", label: "我的分享" },
        { key: "trash", label: "回收站" },
      ]
    : []),
]);
const shareOptions = computed(() =>
  artifacts.value.map((a) => ({ id: a.id, label: a.file.name || "成果", expiresAt: a.file.expires_at })),
);
function clearPreview() {
  readEpoch++;
  readController?.abort();
  if (preview.value?.url) URL.revokeObjectURL(preview.value.url);
  preview.value = undefined;
}
async function load(more = false) {
  const current = ++epoch;
  controller?.abort();
  controller = new AbortController();
  const signal = controller.signal;
  loading.value = true;
  loadError.value = "";
  clearTimeout(refreshTimer);
  try {
    const after = more ? cursor.value : undefined;
    if (tab.value === "files") {
      const p = await assetsApi.files(actor.value, after, signal);
      if (current !== epoch) return;
      files.value = more ? [...files.value, ...(p.items || [])] : p.items || [];
      cursor.value = p.next_cursor || "";
      if (files.value.some((f) => f.state === "pending" || f.state === "processing"))
        refreshTimer = setTimeout(() => void load(), 3000);
    } else if (tab.value === "artifacts") {
      const p = await assetsApi.artifacts(actor.value, after, signal);
      if (current !== epoch) return;
      artifacts.value = more ? [...artifacts.value, ...(p.items || [])] : p.items || [];
      cursor.value = p.next_cursor || "";
    } else if (tab.value === "shared") {
      const p = await workspaceProjectsApi.shared(after, signal);
      if (current !== epoch) return;
      shared.value = more ? [...shared.value, ...(p.items || [])] : p.items || [];
      cursor.value = p.next_cursor || "";
    } else if (tab.value === "grants") {
      const p = await workspaceProjectsApi.grants(after, signal);
      if (current !== epoch) return;
      grants.value = more ? [...grants.value, ...(p.items || [])] : p.items || [];
      cursor.value = p.next_cursor || "";
    } else {
      const p = await workspaceProjectsApi.trash(after, signal);
      if (current !== epoch) return;
      trash.value = more ? [...trash.value, ...(p.items || [])] : p.items || [];
      cursor.value = p.next_cursor || "";
    }
  } catch (e) {
    if (current === epoch && !signal.aborted) {
      loadError.value = e instanceof Error ? e.message : "读取失败";
      clearPreview();
    }
  } finally {
    if (current === epoch) loading.value = false;
  }
}
watch(
  [identity, tab],
  () => {
    clearPreview();
    files.value = [];
    artifacts.value = [];
    shared.value = [];
    grants.value = [];
    trash.value = [];
    cursor.value = "";
    deleting.value = undefined;
    shareOpen.value = false;
    uploadFile.value = undefined;
    notice.value = "";
    mutation.reset();
    void load();
  },
  { immediate: true },
);
function expiry(expires?: string) {
  return expires ? `将于 ${new Date(expires).toLocaleString()} 清理` : "按文件保留规则管理";
}
function expired(f: WorkspaceFile) {
  return !!f.expires_at && Date.parse(f.expires_at) <= Date.now();
}
async function viewFile(file: WorkspaceFile, artifactID?: string) {
  clearPreview();
  const current = readEpoch;
  readController = new AbortController();
  try {
    const fresh = await assetsApi.file(actor.value, file.id, readController.signal);
    if (current !== readEpoch) return;
    if (fresh.state !== "ready" || expired(fresh)) throw new Error("文件未就绪或已到期");
    const blob = await assetsApi.read(
      actor.value,
      file.id,
      fresh.content_type.startsWith("image/") ? "preview" : "original",
      readController.signal,
    );
    if (current !== readEpoch) return;
    const original = fresh.content_type.startsWith("text/") ? await blob.text() : undefined;
    const text = original?.slice(0, 50000);
    if (current !== readEpoch) return;
    preview.value = {
      title: fresh.name,
      artifactID,
      truncated: original !== text,
      text,
      url: text === undefined ? URL.createObjectURL(blob) : undefined,
      expires: fresh.expires_at,
      fileID: file.id,
      contentType: fresh.content_type,
    };
  } catch (e) {
    if (current === readEpoch && !readController?.signal.aborted)
      error.value = e instanceof Error ? e.message : "无法预览";
  }
}
async function viewShared(item: SharedArtifact) {
  clearPreview();
  const current = readEpoch;
  readController = new AbortController();
  try {
    const fresh = await workspaceProjectsApi.sharedItem(item.id, readController.signal);
    if (current !== readEpoch) return;
    const file = fresh.attachments?.[0];
    let blob: Blob | undefined;
    if (file && fresh.kind === "image")
      blob = await assetsApi.readShared(fresh.id, file.id, "preview", readController.signal);
    if (current !== readEpoch) return;
    preview.value = {
      title: "获分享的固定成果",
      text: fresh.text,
      url: blob ? URL.createObjectURL(blob) : undefined,
      expires: fresh.expires_at,
      fileID: file?.id || "",
      grantID: fresh.id,
      contentType: file?.content_type || "text/plain",
    };
  } catch (e) {
    if (current === readEpoch && !readController?.signal.aborted)
      error.value = e instanceof Error ? e.message : "分享已失效";
  }
}
async function download() {
  const item = preview.value;
  if (!item) return;
  const current = readEpoch;
  try {
    let blob: Blob;
    if (item.grantID) {
      await workspaceProjectsApi.sharedItem(item.grantID);
      if (!item.fileID) {
        const fresh = await workspaceProjectsApi.sharedItem(item.grantID);
        blob = new Blob([fresh.text || ""], { type: "text/plain" });
      } else blob = await assetsApi.readShared(item.grantID, item.fileID, "original");
    } else blob = await assetsApi.read(actor.value, item.fileID);
    if (current !== readEpoch) return;
    const url = URL.createObjectURL(blob),
      a = document.createElement("a");
    a.href = url;
    a.download = item.title + (item.grantID ? (item.contentType.startsWith("image/") ? ".webp" : ".txt") : "");
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  } catch (e) {
    if (current === readEpoch) {
      clearPreview();
      error.value = e instanceof Error ? e.message : "下载失败";
    }
  }
}
async function sendUpload() {
  const file = uploadFile.value;
  if (!file) return;
  const current = epoch;
  const result = await mutation.run(
    [identity.value, "upload", file.name, file.size, file.lastModified, file.type],
    (key) => assetsApi.upload(actor.value, file, key),
  );
  if (result && current === epoch) {
    uploadFile.value = undefined;
    if (upload.value) upload.value.value = "";
    notice.value = "上传已受理，文件处理完成后可以预览。";
    await load();
  }
}
function selectUpload(event: Event) {
  uploadFile.value = (event.target as HTMLInputElement).files?.[0];
  void sendUpload();
}
async function remove() {
  const item = deleting.value;
  if (!item) return;
  const current = epoch;
  const result = await mutation.run([identity.value, "delete", item], () =>
    item.kind === "file"
      ? assetsApi.deleteFile(actor.value, item.id)
      : assetsApi.deleteArtifact(actor.value, item.id),
  );
  if (result && current === epoch) {
    deleting.value = undefined;
    clearPreview();
    await load();
  }
}
async function revoke(item: ArtifactGrant) {
  const current = epoch;
  const result = await mutation.run([identity.value, "revoke", item.id, item.revision], (key) =>
    workspaceProjectsApi.revoke(item, key),
  );
  if (result && current === epoch) await load();
}
async function restore(item: TrashItem) {
  const current = epoch;
  const result = await mutation.run([identity.value, "restore", item], (key) =>
    workspaceProjectsApi.restore(item, key),
  );
  if (result && current === epoch) {
    notice.value = "已恢复。生成图片仍遵守原到期时间。";
    await load();
  }
}
watch(
  () => [route.query.file, route.query.artifact],
  async () => {
    const current = epoch;
    try {
      if (typeof route.query.file === "string") {
        const f = await assetsApi.file(actor.value, route.query.file);
        if (current === epoch) await viewFile(f);
      } else if (typeof route.query.artifact === "string") {
        const a = await assetsApi.artifact(actor.value, route.query.artifact);
        if (current === epoch) await viewFile(a.file, a.kind === "text" ? a.id : undefined);
      }
    } catch (e) {
      if (current === epoch) error.value = e instanceof Error ? e.message : "内容不可访问";
    }
  },
  { immediate: true },
);
let validationRunning = false;
const timer = setInterval(() => {
  const p = preview.value;
  if (!p) return;
  if (p.expires && Date.parse(p.expires) <= Date.now()) {
    clearPreview();
    error.value = "内容已到期";
    return;
  }
  if (validationRunning) return;
  validationRunning = true;
  const current = readEpoch;
  void (p.grantID ? workspaceProjectsApi.sharedItem(p.grantID) : assetsApi.file(actor.value, p.fileID))
    .then(
      () => {},
      () => {
        if (current === readEpoch) {
          clearPreview();
          error.value = "内容已删除或访问权限已撤回";
        }
      },
    )
    .finally(() => {
      validationRunning = false;
    });
}, 5000);
onBeforeUnmount(() => {
  epoch++;
  controller?.abort();
  clearPreview();
  clearTimeout(refreshTimer);
  clearInterval(timer);
  mutation.reset();
});
</script>
<template>
  <PortalPagePanel
    :icon="FolderOpen"
    :breadcrumbs="[{ label: '工作台', to: root }, { label: '资料与成果' }]"
    description="只显示自己拥有或被明确分享的内容"
  >
    <template #actions
      ><input
        ref="upload"
        type="file"
        hidden
        accept="image/png,image/jpeg,image/webp,text/plain,text/markdown,.md,.txt"
        @change="selectUpload"
      /><DsButton v-if="tab === 'files'" variant="primary" :disabled="busy" @click="upload?.click()"
        ><Upload :size="16" />上传文件</DsButton
      ><DsButton
        v-if="tab === 'artifacts' && actor === 'user'"
        :disabled="!artifacts.length"
        @click="shareOpen = true"
        >分享一份成果</DsButton
      ></template
    >
    <div class="library-workspace">
      <DsTabs v-model="tab" :tabs="tabs" />
      <p class="library-note">
        生成图片按后台保留期限自动清理，包括已保存成果、项目引用和分享副本。请及时下载；上传文件和文字另按各自规则管理。
      </p>
      <p v-if="notice" role="status">{{ notice }}</p>
      <p v-if="loadError" role="alert">{{ loadError }}<DsButton @click="load()">重试</DsButton></p>
      <p v-if="error" role="alert">
        {{ error }}<DsButton v-if="uploadFile" :disabled="busy" @click="sendUpload">重试本次上传</DsButton>
      </p>
      <DsSkeleton v-if="loading" />
      <template v-else-if="tab === 'files' || tab === 'artifacts'"
        ><div class="library-grid" v-if="(tab === 'files' ? files : artifacts).length">
          <article
            v-for="entry in tab === 'files' ? files.map((f) => ({ file: f, id: f.id })) : artifacts"
            :key="entry.id"
          >
            <component :is="entry.file.content_type.startsWith('image/') ? Image : FileText" :size="26" />
            <h2>{{ entry.file.name || "未命名成果" }}</h2>
            <DsTag>{{
              expired(entry.file)
                ? "已到期"
                : entry.file.state === "ready"
                  ? "可用"
                  : entry.file.state === "failed"
                    ? "处理失败"
                    : "处理中"
            }}</DsTag>
            <p>{{ (entry.file.bytes / 1024).toFixed(1) }} KB · {{ expiry(entry.file.expires_at) }}</p>
            <div>
              <DsButton
                :disabled="entry.file.state !== 'ready' || expired(entry.file)"
                @click="
                  viewFile(
                    entry.file,
                    tab === 'artifacts' && 'kind' in entry && entry.kind === 'text' ? entry.id : undefined,
                  )
                "
                >查看 / 下载</DsButton
              ><DsButton
                :disabled="busy"
                @click="
                  deleting = {
                    id: entry.id,
                    kind: tab === 'files' ? 'file' : 'artifact',
                    name: entry.file.name,
                  }
                "
                >删除</DsButton
              >
            </div>
          </article>
        </div>
        <DsEmpty
          v-else
          title="这里还没有内容"
          :description="
            tab === 'files'
              ? '支持 PNG、JPEG、WebP、TXT、Markdown，单个文件不超过 32 MiB。'
              : '在助手回复或生图结果上点击保存成果，即可集中管理。'
          "
      /></template>
      <template v-else-if="tab === 'shared'"
        ><article class="library-row" v-for="s in shared" :key="s.id">
          <div>
            <h2>{{ s.kind === "image" ? "图片成果" : "文字成果" }}</h2>
            <p>{{ expiry(s.expires_at) }}</p>
          </div>
          <DsButton @click="viewShared(s)">查看获分享内容</DsButton>
        </article>
        <DsEmpty
          v-if="!shared.length"
          title="暂无有效分享"
          description="只有明确分享给你的固定成果会出现在这里。"
      /></template>
      <template v-else-if="tab === 'grants'"
        ><article class="library-row" v-for="g in grants" :key="g.id">
          <div>
            <h2>分享给 {{ g.recipient_user_id }}</h2>
            <p>{{ new Date(g.expires_at).toLocaleString() }} 到期 · {{ g.revoked_at ? "已撤回" : "已授权" }}</p>
          </div>
          <DsButton :disabled="busy || !!g.revoked_at" @click="revoke(g)">撤回访问</DsButton>
        </article>
        <DsEmpty v-if="!grants.length" title="还没有分享记录"
      /></template>
      <template v-else
        ><p class="library-note">回收站仅能恢复尚未彻底清理的内容。生成图片到期后不可恢复。</p>
        <article class="library-row" v-for="item in trash" :key="`${item.kind}:${item.id}`">
          <div>
            <h2>{{ item.title || "未命名内容" }}</h2>
            <p>
              {{ { project: "项目", artifact: "成果", file: "文件" }[item.kind] }} ·
              {{ new Date(item.purge_at).toLocaleString() }} 后清理
            </p>
          </div>
          <DsButton :disabled="busy || Date.parse(item.purge_at) <= Date.now()" @click="restore(item)"
            >恢复</DsButton
          >
        </article>
        <DsEmpty v-if="!trash.length" title="回收站是空的" /></template
      ><DsButton v-if="cursor" :disabled="loading" @click="load(true)">加载更多</DsButton>
    </div>
    <DsModal :open="!!preview" :title="preview?.title" @close="clearPreview"
      ><div class="library-preview">
        <img v-if="preview?.url" :src="preview.url" alt="文件预览" />
        <pre v-if="preview?.text !== undefined">{{ preview.text }}</pre>
        <p v-if="preview?.truncated">仅预览前 50,000 个字符，下载与导入均使用完整原件。</p>
        <p>{{ expiry(preview?.expires) }}</p>
      </div>
      <ArtifactPageImport
        v-if="actor === 'user' && preview?.artifactID && !preview.grantID && preview.text !== undefined"
        :key="identity + preview.artifactID"
        :owner="identity"
        :artifact-id="preview.artifactID"
        :file-id="preview.fileID"
        :filename="preview.title"
      />
      <template #footer
        ><DsButton @click="clearPreview">关闭</DsButton
        ><DsButton variant="primary" @click="download">下载原件</DsButton></template
      ></DsModal
    >
    <DsModal :open="!!deleting" title="删除内容" @close="!busy && (deleting = undefined)"
      ><p class="library-confirm">
        确认删除「{{ deleting?.name }}」？相关访问和分享可能失效。尚未清理的本人内容可在回收站恢复。
      </p>
      <template #footer
        ><DsButton :disabled="busy" @click="deleting = undefined">取消</DsButton
        ><DsButton :disabled="busy" variant="primary" @click="remove">确认删除</DsButton></template
      ></DsModal
    >
    <ArtifactShareDialog
      :open="shareOpen"
      :identity="identity"
      :artifacts="shareOptions"
      @close="shareOpen = false"
      @shared="notice = '已分享指定成果，可在我的分享中撤回。'"
    />
  </PortalPagePanel>
</template>
<style scoped>
.library-workspace {
  padding: 28px;
  display: grid;
  gap: 20px;
}
.library-note {
  font-size: 13px;
  line-height: 1.7;
  color: var(--ds-muted);
  margin: 0;
}
.library-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
}
.library-grid article {
  padding: 22px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel);
  min-width: 0;
}
.library-grid article > svg {
  color: var(--ds-accent);
}
.library-grid h2,
.library-row h2 {
  font-size: 15px;
  overflow-wrap: anywhere;
}
.library-grid p,
.library-row p {
  font-size: 12px;
  line-height: 1.7;
  color: var(--ds-muted);
}
.library-grid article > div,
.library-row {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}
.library-row {
  align-items: center;
  justify-content: space-between;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  padding: 18px;
}
.library-preview {
  padding: 24px;
}
.library-preview img {
  max-width: 100%;
  max-height: 65vh;
  object-fit: contain;
}
.library-preview pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 60vh;
  overflow: auto;
  font: inherit;
  font-size: 14px;
  line-height: 1.8;
}
.library-preview p {
  font-size: 12px;
  color: var(--ds-muted);
}
.library-confirm {
  padding: 22px;
  font-size: 14px;
  line-height: 1.8;
}
@media (max-width: 900px) {
  .library-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 640px) {
  .library-workspace {
    padding: 16px;
  }
  .library-grid {
    grid-template-columns: 1fr;
  }
}
</style>
