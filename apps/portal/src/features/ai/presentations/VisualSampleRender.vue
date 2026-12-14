<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import { EditorBridge } from "./bridge";
import { parseDocument, type PresentationDocument } from "./document";
const props = defineProps<{ document: PresentationDocument }>();
const frame = ref<HTMLIFrameElement>(), ready = ref(false), error = ref("");
const channel = crypto.randomUUID();
let bridge: EditorBridge | undefined;
async function load() {
  bridge?.dispose();
  bridge = new EditorBridge(frame.value!.contentWindow!,channel,()=>{});
  try { await bridge.request("load",{document:parseDocument(props.document)}); ready.value=true; }
  catch(e){ error.value=e instanceof Error?e.message:"样页载入失败"; }
}
onBeforeUnmount(()=>bridge?.dispose());
</script>
<template><div class="sample-render" :data-render-ready="ready"><p v-if="error" role="alert">{{error}}</p><iframe ref="frame" :src="`/presentation-editor/index.html?preview=1#${channel}`" title="样页渲染" sandbox="allow-scripts allow-same-origin" @load="load" /></div></template>
<style scoped>.sample-render iframe{width:1280px;height:2208px;border:0;display:block}</style>
