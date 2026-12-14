<script setup lang="ts">
import { ref, watch, nextTick, onMounted, onBeforeUnmount } from "vue";
import { useMainStore, useSlidesStore, useSnapshotStore, useScreenStore } from "@/store";
import Editor from "@/views/Editor/index.vue";
import Screen from "@/views/Screen/index.vue";
import ThumbnailSlide from "@/views/components/ThumbnailSlide/index.vue";
import useExport from "@/hooks/useExport";
import {
  parseDocument, reconcileDesign, ENGINE_REVISION, type PresentationDocument
} from "../portal/src/features/ai/presentations/document";

import { useDocumentMetadata } from "./metadata";
const metadata = useDocumentMetadata();
const slides = useSlidesStore(), main = useMainStore(), history = useSnapshotStore(), screen = useScreenStore();
const { exportPPTX } = useExport();
const initialized = ref(false), revision = ref(0);
const preview = ref<PresentationDocument>();
const channel = location.hash.slice(1);
const previewOnly = new URLSearchParams(location.search).get("preview") === "1";
let timer: ReturnType<typeof setTimeout>, queue = Promise.resolve();
function current(): PresentationDocument {
  return JSON.parse(JSON.stringify({
    format: "dai.presentation", version: metadata.version, engineRevision: ENGINE_REVISION,
    design: metadata.design ? reconcileDesign(metadata.design, slides.slides) : undefined,
    title: slides.title, viewportSize: slides.viewportSize, viewportRatio: slides.viewportRatio,
    theme: slides.theme, slides: slides.slides
  }));
}
function state() {
  return {
    revision: revision.value, preview: !!preview.value, document: current(), slideIndex: slides.slideIndex,
    selectedIds: [...main.activeElementIdList], canUndo: history.canUndo, canRedo: history.canRedo
  };
}
function post(value: Record<string, unknown>) {
  if (window.parent !== window && channel) parent.postMessage({ protocol: "dai.pptist.v1", channel, ...value }, location.origin);
}
watch(() => [slides.slides, slides.theme, slides.title, slides.viewportSize, slides.viewportRatio], () => {
  revision.value++;
}, { deep: true, flush: "sync" });
watch(() => [revision.value, slides.slideIndex, main.activeElementIdList, history.snapshotCursor], () => {
  clearTimeout(timer);
  if (initialized.value) timer = setTimeout(() => post({ kind: "state", state: state() }), 120);
}, { deep: true });

function setDocument(d: PresentationDocument) {
  metadata.version = d.version; metadata.design = d.design;
  slides.setSlides(d.slides); slides.setTheme(d.theme); slides.setTitle(d.title);
  slides.setViewportSize(d.viewportSize); slides.setViewportRatio(d.viewportRatio);
  slides.updateSlideIndex(Math.min(slides.slideIndex, d.slides.length - 1));
  slides.templates = []; main.setActiveElementIdList([]);
}
async function execute(command: string, payload: any) {
  if (command === "load") {
    preview.value = undefined;
    setDocument(parseDocument(payload.document)); slides.updateSlideIndex(0);
    initialized.value = true; await nextTick(); await history.initSnapshotDatabase();
  } else {
    if (!initialized.value) throw new Error("编辑器尚未载入文稿。");
    if (command === "preview") {
      if (payload.revision !== revision.value) throw new Error("文稿已发生变化，请重新选择风格。");
      const d = parseDocument(payload.document);
      if (!preview.value) { await history.addSnapshot(); preview.value = current(); }
      (document.activeElement as HTMLElement)?.blur();
      setDocument(d);
    } else if (command === "cancelPreview") {
      if (preview.value) setDocument(preview.value);
      preview.value = undefined;
    } else if (command === "commitPreview") {
      preview.value = undefined; await history.addSnapshot();
    } else if (preview.value && command !== "state") throw new Error("请先保留或取消风格预览。");
    else if (command === "replace") {
      if (payload.revision !== revision.value) throw new Error("文稿已发生变化，请重新预览修改。");
      const d = parseDocument(payload.document);
      await history.addSnapshot(); setDocument(d); await nextTick(); await history.addSnapshot();
    } else if (command === "undo") await history.unDo();
    else if (command === "redo") await history.reDo();
    else if (command === "select") {
      const slideIndex = slides.slides.findIndex(s => s.id === payload.slideId);
      if (slideIndex < 0 || !slides.slides[slideIndex].elements.some(e => e.id === payload.elementId)) throw new Error("找不到选中的元素。");
      slides.updateSlideIndex(slideIndex); main.setActiveElementIdList([payload.elementId]);
    } else if (command === "export") {
      parseDocument(current());
      await exportPPTX(slides.slides, false, true);
    } else if (command === "present") screen.setScreening(true);
    else if (command !== "state") throw new Error("不支持的编辑动作。");
  }
  await nextTick();
  return state();
}
function receive(event: MessageEvent) {
  const m = event.data;
  if (event.source !== parent || event.origin !== location.origin || !m || m.protocol !== "dai.pptist.v1" ||
      m.channel !== channel || typeof m.id !== "string" || typeof m.command !== "string") return;
  queue = queue.then(async () => {
    try { post({ kind: "reply", id: m.id, state: await execute(m.command, m.payload || {}) }); }
    catch (error) { post({ kind: "reply", id: m.id, error: error instanceof Error ? error.message : "编辑失败。" }); }
  });
}
function guardPreview(event: KeyboardEvent) {
  if (preview.value) { event.preventDefault(); event.stopImmediatePropagation(); }
}
onMounted(() => { window.addEventListener("message", receive); window.addEventListener("keydown", guardPreview, true); });
onBeforeUnmount(() => { window.removeEventListener("message", receive); window.removeEventListener("keydown", guardPreview, true); clearTimeout(timer); });
</script>

<template>
  <div v-if="initialized && previewOnly" class="sample-preview"><ThumbnailSlide v-for="slide in slides.slides" :key="slide.id" :slide="slide" :size="slides.viewportSize" /></div>
  <div v-else-if="initialized" class="editor-root" :inert="!!preview"><Screen v-if="screen.screening" /><Editor v-else /></div>
</template>

<style>
html,body,#app,.editor-root{height:100%;margin:0}
/* The host provides title, AI, save/export and provenance controls. */
.pptist-editor > .layout-header{display:none}
.pptist-editor > .layout-content{height:100%}
.sample-preview{display:grid;gap:16px;width:max-content}
</style>
