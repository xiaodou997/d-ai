<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { ArrowLeft, PanelsTopLeft } from "lucide-vue-next";
import { DsButton } from "@/shared/ui";
import PresentationWorkspace from "./PresentationWorkspace.vue";
import PresentationStudio from "./PresentationStudio.vue";
import VisualSamples from "./VisualSamples.vue";
import VisualSampleRender from "./VisualSampleRender.vue";
import { MAX_DOCUMENT_BYTES, parseDocument, type PresentationDocument } from "./document";
import samples from "./visual-samples.json";
import outline from "../../../../../../docs/fixtures/presentations/codex-outline.json";

const studio = ref(new URLSearchParams(location.search).get("studio") === "1");
const selected = ref(""), document = ref<PresentationDocument>(), busy = ref(false), error = ref("");
const workspace = ref<InstanceType<typeof PresentationWorkspace>>();
const rendering = new URLSearchParams(location.search).get("render") || "";
const current = computed(() => samples.find(s => s.id === selected.value));
let requestVersion = 0;
async function open(id: string, updateLocation = true) {
  const version = ++requestVersion;
  busy.value = true; error.value = "";
  try {
    await workspace.value?.flushDraft();
    let next: PresentationDocument | undefined;
    if (id && id !== "legacy") {
      if (!samples.some(s => s.id === id)) throw new Error("找不到这个视觉样稿。");
      const response = await fetch(`/presentation-samples/${id}.json`,{cache:"no-cache"});
      if (!response.ok) throw new Error("样稿暂时无法载入，请重试。");
      const raw = await response.text();
      if (new TextEncoder().encode(raw).length > MAX_DOCUMENT_BYTES) throw new Error("样稿超过容量限制。");
      next = parseDocument(JSON.parse(raw));
    }
    if (version !== requestVersion) return;
    document.value = next; selected.value = id;
    if (updateLocation) {
      const url = new URL(location.href);
      if (id) url.searchParams.set("sample",id); else url.searchParams.delete("sample");
      history.pushState({},"",url);
    }
  } catch(e) { if (version === requestVersion) error.value = e instanceof Error ? e.message : "样稿载入失败"; }
  finally { if (version === requestVersion) busy.value = false; }
}
function restoreLocation() { void open(rendering || new URLSearchParams(location.search).get("sample") || "",false); }
onMounted(()=>{ restoreLocation(); window.addEventListener("popstate",restoreLocation); });
onBeforeUnmount(()=>{ requestVersion++; window.removeEventListener("popstate",restoreLocation); });
</script>
<template>
  <VisualSampleRender v-if="rendering && document" :document="document" />
  <main v-else class="local-validation ds-theme-customer">
    <header class="validation-header"><div><PanelsTopLeft :size="20" /><strong>蓝喵 / 演示设计室</strong><span>视觉样稿</span></div><DsButton v-if="studio" @click="studio=false">返回视觉方向</DsButton><DsButton v-else-if="selected" :disabled="busy" @click="open('')"><ArrowLeft :size="15" />返回视觉方向</DsButton><div v-else><DsButton :disabled="busy" @click="studio=true">打开十页工作流</DsButton><DsButton :disabled="busy" @click="open('legacy')">打开原五页验证稿</DsButton></div></header>
    <p v-if="error" class="validation-error" role="alert">{{error}}</p>
    <p v-if="busy" role="status" class="validation-loading">正在载入样稿…</p>
    <PresentationStudio v-if="studio" demo />
    <VisualSamples v-else-if="!selected" :busy="busy" @open="open" />
    <PresentationWorkspace v-else-if="selected==='legacy'" ref="workspace" key="legacy" standalone :initial-outline="JSON.stringify(outline)" />
    <PresentationWorkspace v-else-if="document && current" ref="workspace" :key="current.id" standalone :initial-document="document" :draft-scope="`visual-v1:${current.id}`" :visual-direction="current.name" />
  </main>
</template>
<style>
body{margin:0;background:var(--ds-paper);color:var(--ds-ink);font-family:var(--ds-font-body)}
.local-validation{padding:24px 32px;max-width:1600px;margin:auto}.validation-header{display:flex;justify-content:space-between;align-items:center;gap:16px;padding-bottom:22px;border-bottom:1px solid var(--ds-line);margin-bottom:22px}.validation-header>div{display:flex;align-items:center;gap:10px}.validation-header strong{font-size:15px;letter-spacing:-.02em}.validation-header svg{color:var(--ds-accent)}.validation-header span{font-size:11px;color:var(--ds-muted);margin-left:8px}.validation-error{padding:12px;background:var(--ds-danger-soft);color:var(--ds-danger);border-radius:var(--ds-radius-control);font-size:13px}.validation-loading{font-size:13px;color:var(--ds-muted)}@media(max-width:700px){.local-validation{padding:16px}.validation-header span{display:none}.validation-header{flex-wrap:wrap}}
</style>
