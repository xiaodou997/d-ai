<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, shallowRef, watch } from "vue";
import PortalImageComposer from "./PortalImageComposer.vue";
import PortalImageTaskCard from "./PortalImageTaskCard.vue";
import { usePortalImageJobs } from "./usePortalImageJobs";
import { PORTAL_IMAGE_ACTIVE_STATUSES } from "./usePortalImageTaskQueue";
import { buildImageJobCard, type PortalImagePreviewAsset } from "./imageJobPresentation";
import { usePrivateImageAssets } from "./usePrivateImageAssets";
import { customerRechargePath } from "../requestFailure";
import type { PortalImageWorkspaceProps, PortalImageJobRecord } from "./types";

const props = withDefaults(defineProps<PortalImageWorkspaceProps>(), {
  usageMessage: "消耗会计入当前用量",
  pollIntervalMs: 20_000
});

const {
  models,
  jobs,
  loading,
  submitting,
  submitFailure,
  cancellingJobId,
  deletingJobId,
  errors,
  pendingDetails,
  refreshAll,
  submitTask,
  retryJob,
  copyPrompt,
  cancelJob,
  deleteJob
} = usePortalImageJobs(props, () => void scrollToBottom());
let scrollTimer: number | undefined;

const savingJobId = shallowRef("");
async function saveResults(job: PortalImageJobRecord) {
  if (!props.api.saveArtifact || savingJobId.value) return;
  const identity = props.api.assetIdentity?.(); savingJobId.value = job.id;
  try {
    for (const [position, asset] of (job.assets || []).entries()) {
      const index = asset.index ?? position;
      if (identity !== props.api.assetIdentity?.()) return;
      await props.api.saveArtifact(job.id,index);
    }
    if (identity === props.api.assetIdentity?.()) props.notifySuccess?.("已保存到资料与成果；到期时间不会延长。");
  } catch { if (identity === props.api.assetIdentity?.()) props.notifyError?.("保存未完成，可重试保存；不会再次生成图片。"); }
  finally { savingJobId.value = ""; }
}
const activeFilter = shallowRef<"all" | "active" | "completed" | "failed">("all");

const previewImage = shallowRef("");
const previewOriginal = shallowRef("");
const downloadsInProgress = shallowRef(0);

const resultStreamRef = shallowRef<HTMLElement | null>(null);

const expandedPromptState = shallowRef<Record<string, boolean>>({});

const activeStatuses = PORTAL_IMAGE_ACTIVE_STATUSES;

const queueCounts = computed(() => ({
  all: jobs.value.length,
  active: jobs.value.filter((job) => activeStatuses.has(job.status)).length,
  completed: jobs.value.filter((job) => job.status === "completed").length,
  failed: jobs.value.filter((job) => job.status === "failed").length
}));

const filterOptions = computed(() => [
  { label: `全部 ${queueCounts.value.all}`, value: "all" },
  { label: `进行中 ${queueCounts.value.active}`, value: "active" },
  { label: `完成 ${queueCounts.value.completed}`, value: "completed" },
  { label: `失败 ${queueCounts.value.failed}`, value: "failed" }
]);

const visibleJobs = computed(() => {
  const filtered = jobs.value.filter((job) => {
    if (activeFilter.value === "active") return activeStatuses.has(job.status);
    if (activeFilter.value === "completed") return job.status === "completed";
    if (activeFilter.value === "failed") return job.status === "failed";
    return true;
  });
  return [...filtered].sort((a, b) => (a.created_at || 0) - (b.created_at || 0));
});

const previewVisible = computed({
  get: () => Boolean(previewImage.value),
  set: (value: boolean) => {
    if (!value) {
      previewImage.value = "";
      previewOriginal.value = "";
    }
  }
});

function togglePrompt(job: PortalImageJobRecord) {
  expandedPromptState.value = {
    ...expandedPromptState.value,
    [job.id]: !expandedPromptState.value[job.id]
  };
}

async function scrollToBottom() {
  await nextTick();
  const el = resultStreamRef.value;
  if (!el) return;
  const showLatest = (target: HTMLElement) => {
    if (getComputedStyle(target).overflowY === "visible") {
      target.querySelector(".task-card:last-child")?.scrollIntoView({ block: "start" });
    } else {
      target.scrollTop = target.scrollHeight;
    }
  };
  showLatest(el);
  // 缩略图异步加载后高度会变，稍后再兜一次，确保停在最新任务
  window.clearTimeout(scrollTimer);
  scrollTimer = window.setTimeout(() => {
    const target = resultStreamRef.value;
    if (target) showLatest(target);
  }, 150);
}

function openPreview(src: string) {
  previewImage.value = src;
  previewOriginal.value = "";
}

function openResultPreview(image: PortalImagePreviewAsset) {
  previewImage.value = image.preview;
  previewOriginal.value = image.original;
}

async function downloadImage(src: string) {
  downloadsInProgress.value++;
  try { await privateImages.download(src); } catch { props.notifyError?.("图片下载失败，请刷新重试。"); }
  finally { downloadsInProgress.value--; }
}

function downloadAll(images: PortalImagePreviewAsset[]) {
  for (const image of images) {
    if (image.original) downloadImage(image.original);
  }
}

const rawJobCards = computed(() => visibleJobs.value.map((job) => buildImageJobCard(job, {
  assetBaseUrl: props.assetBaseUrl,
  cancellingJobId: cancellingJobId.value,
  deletingJobId: deletingJobId.value,
  awaitingDetails: pendingDetails.value.has(job.id),
  promptExpanded: Boolean(expandedPromptState.value[job.id])
})));
const privateImages = usePrivateImageAssets(() => rawJobCards.value.flatMap((card) => card.images.map((image) => image.preview)), props.api);
const visibleJobCards = computed(() => rawJobCards.value.map((card) => {
  const images = card.images.map((image) => ({ ...image, preview: privateImages.preview(image.preview) })).filter((image) => image.preview);
  return { ...card, images, canDownload: card.canDownload && images.length > 0, awaitingDetails: card.awaitingDetails || (card.images.length > 0 && !images.length && !privateImages.error.value),
    visualHint: card.images.length && !images.length ? privateImages.error.value : card.visualHint };
}));
watch(privateImages.urls, (urls) => { if (props.api.readAsset && previewOriginal.value && !Object.values(urls).includes(previewImage.value)) previewVisible.value = false; });

watch(
  visibleJobCards,
  (items) => {
    const keep = new Set(items.map((item) => item.job.id));
    const next = Object.fromEntries(
      Object.entries(expandedPromptState.value).filter(([jobId, expanded]) => keep.has(jobId) && expanded)
    );
    if (Object.keys(next).length !== Object.keys(expandedPromptState.value).length) {
      expandedPromptState.value = next;
    }
  },
  { immediate: true }
);

onMounted(async () => {
  await refreshAll();
  void scrollToBottom();
});
onUnmounted(() => window.clearTimeout(scrollTimer));
</script>

<template>
  <div class="image-page">
    <header class="studio-bar">
      <div class="studio-bar__title">
        <span class="studio-bar__eyebrow">在线体验 · AI GATEWAY</span>
        <h1>AI 生图</h1>
      </div>
      <div class="studio-bar__actions">
        <el-segmented v-model="activeFilter" size="small" :options="filterOptions" />
        <el-button class="studio-bar__refresh" :icon="refreshIcon" :loading="loading" text @click="refreshAll">刷新</el-button>
      </div>
    </header>

    <p class="image-retention-notice">图片按后台期限自动清理，请及时下载；保存到成果或项目不会延长保留时间。</p>

    <div v-if="errors.length" class="studio-errors" role="alert" aria-label="图片工作区更新失败">
      <p v-for="error in errors" :key="error">{{ error }}</p>
      <el-button size="small" :loading="loading" @click="refreshAll">重新加载</el-button>
    </div>

    <div ref="resultStreamRef" class="result-stream" role="region" aria-label="生成结果" tabindex="0">
      <div v-if="visibleJobCards.length" class="result-list">
        <PortalImageTaskCard
          v-for="card in visibleJobCards"
          :key="card.job.id"
          :card="card"
          :formatUSD="formatUSD"
          :cancelling="cancellingJobId === card.job.id"
          :deleting="deletingJobId === card.job.id"
          :can-save="!!api.saveArtifact"
          :customer-account="customerAccount"
          :saving="savingJobId === card.job.id"
          @save="saveResults"
          @preview="openResultPreview"
          @download="downloadImage"
          @download-all="downloadAll"
          @copy="copyPrompt"
          @retry="retryJob"
          @cancel="cancelJob"
          @delete="deleteJob"
          @toggle-prompt="togglePrompt"
        />
      </div>

      <div v-else-if="!loading && !errors.length" class="stream-empty">
        <span class="stream-empty__icon">🎨</span>
        <h2>想生成什么？</h2>
        <p>在下方输入提示词，选择模型与参数，点击发送即可加入生成队列。</p>
      </div>
    </div>

    <div v-if="submitFailure" class="studio-errors" role="alert">
      <p>{{ submitFailure.message }} 本次请求未发往上游，未扣费。</p>
      <RouterLink v-if="submitFailure.recharge" :to="customerRechargePath">去充值</RouterLink>
    </div>
    <PortalImageComposer
      :initial-prompt="initialPrompt"
      :models="models"
      :submitting="submitting"
      :submit-icon="submitIcon"
      :notify-error="notifyError"
      :submit-task="submitTask"
      @preview="openPreview"
    />

    <el-dialog v-model="previewVisible" title="图片预览" width="min(920px, calc(100vw - 24px))" align-center append-to-body>
      <img v-if="previewImage" class="preview-image" :src="previewImage" alt="图片预览" />
      <template #footer>
        <el-button @click="previewVisible = false">关闭</el-button>
        <el-button v-if="previewOriginal" type="primary" :loading="downloadsInProgress > 0" @click="downloadImage(previewOriginal)">下载原图</el-button>
      </template>
    </el-dialog>

  </div>
</template>

<style scoped>
.image-retention-notice { margin: 0; padding: 12px 24px; color: var(--ds-muted); font-size: 12px; line-height: 1.6; }
.image-page {
  --studio-content-width: 960px;
  min-height: calc(100dvh - 56px - 76px);
  display: flex;
  flex-direction: column;
  color: var(--ds-ink);
  background: var(--ds-paper);
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-shell);
  overflow: hidden;
}
.studio-bar {
  flex-shrink: 0;
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  padding: 15px 22px 13px;
  border-bottom: 1px solid var(--ds-line);
  background: linear-gradient(180deg, var(--ds-panel), color-mix(in srgb, var(--ds-panel) 55%, var(--ds-paper)));
}

.studio-bar__title {
  min-width: 0;
}

.studio-bar__eyebrow {
  display: block;
  margin-bottom: 3px;
  color: var(--ds-faint);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.08em;
}

.studio-bar__title h1 {
  margin: 0;
  font-size: 20px;
  font-weight: 750;
  letter-spacing: 0;
  color: var(--ds-ink);
}

.studio-bar__actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.studio-bar :deep(.el-segmented) {
  --el-segmented-item-selected-bg-color: var(--ds-accent);
  --el-segmented-item-selected-color: var(--ds-white);
  border-radius: var(--ds-radius-pill);
  padding: 3px;
}

.studio-bar__refresh {
  color: var(--ds-muted);
}
.result-stream {
  flex: 1 0 auto;
  /* Keep results usable on short laptop windows; the page can scroll instead
     of squeezing this region underneath the composer. */
  min-height: 320px;
  max-height: max(320px, calc(100dvh - 360px));
  overflow-y: auto;
  scroll-padding: 16px;
  padding: 20px 20px 12px;
  scroll-behavior: smooth;
}

.result-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  box-sizing: border-box;
  width: min(100%, var(--studio-content-width));
  margin: 0 auto;
}

.studio-errors {
  flex-shrink: 0;
  box-sizing: border-box;
  width: min(calc(100% - 40px), var(--studio-content-width));
  margin: 14px auto 0;
  padding: 14px;
  border: 1px solid var(--ds-warning);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-warning-soft);
  color: var(--ds-ink);
  font-size: 13px;
}

.studio-errors p {
  margin: 0 0 8px;
}

.stream-empty {
  height: 100%;
  min-height: 260px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  color: var(--ds-muted);
  text-align: center;
}

.stream-empty__icon {
  font-size: 44px;
  opacity: 0.9;
}

.stream-empty h2 {
  margin: 10px 0 0;
  color: var(--ds-ink);
  font-size: 18px;
  font-weight: 750;
  letter-spacing: 0;
}

.stream-empty p {
  margin: 0;
  font-size: 13px;
}

.action-buttons {
  display: flex;
  align-items: center;
  gap: 6px;
}

.preview-image {
  display: block;
  max-width: 100%;
  max-height: calc(100dvh - 180px);
  margin: 0 auto;
  border-radius: var(--ds-radius-panel);
}

@media (max-width: 960px) {
  .image-page {
    height: auto;
    min-height: 0;
  }
}

@media (max-height: 800px), (max-width: 960px) {
  .result-stream {
    min-height: 260px;
    max-height: none;
    overflow: visible;
  }
}

@media (max-width: 560px) {
  .studio-bar {
    align-items: stretch;
    flex-direction: column;
    padding: 12px;
  }

  .studio-bar__actions {
    min-width: 0;
    flex-wrap: wrap;
    justify-content: space-between;
  }

  .image-retention-notice { padding: 10px 12px; }
  .result-stream { padding: 12px; }

  .studio-bar__actions :deep(.el-segmented) {
    min-width: 0;
  }

  .studio-bar__title h1 {
    white-space: nowrap;
  }
}
</style>
