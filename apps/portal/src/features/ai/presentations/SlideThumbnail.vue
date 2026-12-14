<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from "vue";
import type { Slide } from "@dai/pptist/src/types/slides";
const props=defineProps<{slide:Slide;label?:string}>();
const host=ref<HTMLElement>(),scale=ref(.1);let observer:ResizeObserver|undefined;
onMounted(()=>{observer=new ResizeObserver(()=>{scale.value=(host.value?.clientWidth||128)/1280;});if(host.value)observer.observe(host.value);});
onBeforeUnmount(()=>observer?.disconnect());
// Only compiler-produced, parseDocument-sanitized scenes reach this lightweight
// navigation renderer. The large preview uses the actual PPTist renderer.
</script>
<template>
 <div ref="host" class="slide-thumbnail" aria-hidden="true">
  <div class="thumbnail-scene" :style="{transform:'scale('+scale+')',background:props.slide.background?.type==='solid'?props.slide.background.color:undefined}">
   <template v-for="el in props.slide.elements" :key="el.id">
    <div v-if="el.type==='text'" class="thumbnail-text" :style="{left:el.left+'px',top:el.top+'px',width:el.width+'px',height:el.height+'px',color:el.defaultColor,fontFamily:el.defaultFontName,lineHeight:el.lineHeight,transform:'rotate('+el.rotate+'deg)'}" v-html="el.content" />
    <svg v-else-if="el.type==='shape'" class="thumbnail-shape" :style="{left:el.left+'px',top:el.top+'px',width:el.width+'px',height:el.height+'px'}" :viewBox="'0 0 '+el.viewBox[0]+' '+el.viewBox[1]" preserveAspectRatio="none"><path :d="el.path" :fill="el.fill" /></svg>
    <img v-else-if="el.type==='image'" :src="el.src" alt="" :style="{left:el.left+'px',top:el.top+'px',width:el.width+'px',height:el.height+'px'}" />
   </template>
  </div>
 </div>
</template>
<style scoped>
.slide-thumbnail{position:relative;width:100%;aspect-ratio:16/9;overflow:hidden;background:var(--ds-panel-muted);pointer-events:none;contain:layout paint}
.thumbnail-scene{position:absolute;left:0;top:0;width:1280px;height:720px;transform-origin:top left}
.thumbnail-text,.thumbnail-shape,.thumbnail-scene>img{position:absolute;box-sizing:border-box}
.thumbnail-text{overflow:hidden;white-space:normal;overflow-wrap:break-word;word-break:normal}
.thumbnail-text :deep(p){margin:0;padding:0}.thumbnail-scene>img{object-fit:cover}
</style>
