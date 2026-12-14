<script setup lang="ts">
import { ref, watch, onBeforeUnmount, onMounted } from "vue";
import { EditorBridge } from "./bridge";
import { clone, parseDocument, type PresentationDocument } from "./document";
const props=defineProps<{document:PresentationDocument;page?:number}>();
const host=ref<HTMLElement>(),frame=ref<HTMLIFrameElement>(),scale=ref(.5),error=ref("");const channel=crypto.randomUUID();let bridge:EditorBridge|undefined,observer:ResizeObserver|undefined,version=0;
async function render(){if(!bridge)return;const stamp=++version;try{const d=clone(props.document);d.slides=[d.slides[props.page||0]];await bridge.request("load",{document:parseDocument(d)});if(stamp===version)error.value="";}catch(e){if(stamp===version)error.value=e instanceof Error?e.message:"预览失败";}}
async function load(){bridge?.dispose();bridge=new EditorBridge(frame.value!.contentWindow!,channel,()=>{});await render();}
watch(()=>[props.document,props.page],render);
onMounted(()=>{observer=new ResizeObserver(()=>{if(host.value)scale.value=host.value.clientWidth/1280;});if(host.value)observer.observe(host.value);});
onBeforeUnmount(()=>{bridge?.dispose();observer?.disconnect();});
</script>
<template><div ref="host" class="design-preview"><p v-if="error" role="alert">{{error}}</p><iframe ref="frame" :src="`/presentation-editor/index.html?preview=1#${channel}`" title="当前内容的风格预览" sandbox="allow-scripts allow-same-origin" :style="{transform:`scale(${scale})`}" @load="load" /></div></template>
<style scoped>.design-preview{position:relative;width:100%;aspect-ratio:16/9;overflow:hidden;border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);background:var(--ds-panel)}iframe{width:1280px;height:720px;transform-origin:top left;border:0;display:block}.design-preview p{position:absolute;z-index:1;color:var(--ds-danger);background:var(--ds-panel);padding:12px}</style>
