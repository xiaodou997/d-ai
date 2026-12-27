<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { FileText } from "lucide-vue-next";
import { DsButton, DsInput } from "@/shared/ui";
import { assetsApi } from "@/api/workspaceAssets";
import { artifactDocument } from "../content-pages/artifactDocument";
import { MAX_DOCUMENT_BYTES } from "../content-pages/model";
import { artifactDrafts, PageConflict, savePage } from "../content-pages/storage";

const props = defineProps<{ owner: string; artifactId: string; fileId: string; filename: string }>();
const { owner, artifactId, fileId } = props;
const router = useRouter();
const title = ref(
  props.filename
    .replace(/\.(?:md|txt|markdown)$/i, "")
    .trim()
    .slice(0, 240) || "我的图文报告",
);
const confirming = ref(false);
const busy = ref(true);
const draft = ref("");
const error = ref("");
const controller = new AbortController();
const { signal } = controller;
onBeforeUnmount(() => controller.abort());

async function lookup() {
  const drafts = await artifactDrafts(owner, [artifactId]);
  if (!signal.aborted) draft.value = drafts.get(artifactId) ?? "";
}
onMounted(async () => {
  try {
    await lookup();
  } catch {
    error.value = "本机存储不可用，请允许浏览器保存数据或下载原件。";
  } finally {
    busy.value = false;
  }
});

async function openPage() {
  if (!draft.value || signal.aborted) return;
  try {
    const failure = await router.push({
      path: "/customer/workbench/content-pages",
      query: { draft: draft.value },
    });
    if (failure) error.value = "本机内容页已保存，请重试打开。";
  } catch {
    error.value = "本机内容页已保存，可在“我的内容页”中继续编辑。";
  }
}

async function create() {
  if (busy.value || signal.aborted || !title.value.trim()) return;
  busy.value = true;
  error.value = "";
  try {
    const artifact = await assetsApi.artifact("user", artifactId, signal);
    signal.throwIfAborted();
    const file = artifact.file;
    if (
      artifact.id !== artifactId ||
      artifact.kind !== "text" ||
      file.id !== fileId ||
      !file.content_type.startsWith("text/") ||
      file.state !== "ready" ||
      (file.expires_at && Date.parse(file.expires_at) <= Date.now())
    ) {
      throw new Error("原成果已变更或不可用，请重新打开。");
    }
    if (file.bytes > MAX_DOCUMENT_BYTES) throw new Error("成果过大，请先拆分文本或下载原件。");
    // Preview text can be truncated. Read the complete owned original again.
    const blob = await assetsApi.read("user", fileId, "original", signal);
    signal.throwIfAborted();
    if (blob.size > MAX_DOCUMENT_BYTES) throw new Error("成果过大，请先拆分文本或下载原件。");
    const text = new TextDecoder("utf-8", { fatal: true }).decode(await blob.arrayBuffer());
    signal.throwIfAborted();
    const page = artifactDocument(title.value, file.name, text);
    try {
      const saved = await savePage(owner, page, 0, "导入原稿", artifactId);
      draft.value = saved.document.id;
    } catch (e) {
      if (!(e instanceof PageConflict)) throw e;
      await lookup();
      if (!draft.value) throw e;
    }
    confirming.value = false;
    await openPage();
  } catch (e) {
    if (!signal.aborted) error.value = e instanceof Error ? e.message : "创建内容页失败，请重试。";
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section class="page-import" aria-label="内容页副本">
    <DsButton v-if="draft" :disabled="busy" @click="openPage"
      ><FileText :size="15" />继续编辑本机内容页</DsButton
    >
    <DsButton v-else-if="!confirming" :disabled="busy" @click="confirming = true"
      ><FileText :size="15" />转为内容页</DsButton
    >
    <form v-else @submit.prevent="create">
      <label
        >内容页标题<DsInput v-model="title" aria-label="内容页标题" maxlength="240" :disabled="busy"
      /></label>
      <p>
        完整正文和来源文件名将保存在当前账号的此浏览器，并保留“导入原稿”版本。删除原成果后，本机副本仍保留。不会发送给模型或发布到网上。
      </p>
      <div>
        <DsButton :disabled="busy" @click="confirming = false">取消</DsButton>
        <DsButton type="submit" variant="primary" :loading="busy" :disabled="!title.trim()"
          >确认创建本机副本</DsButton
        >
      </div>
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
  </section>
</template>

<style scoped>
.page-import {
  padding: 14px 20px;
  border-top: 1px solid var(--ds-line);
}
.page-import form,
.page-import label {
  display: grid;
  gap: 8px;
  font-size: 13px;
  color: var(--ds-ink);
}
.page-import p {
  margin: 0;
  color: var(--ds-ink-soft);
  font-size: 12px;
  line-height: 1.65;
}
.page-import p[role="alert"] {
  margin-top: 8px;
  color: var(--ds-danger);
}
.page-import form div {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
}
</style>
