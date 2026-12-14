<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { DsButton, DsInput, DsModal, DsSelect, DsTag } from "@/shared/ui";
import type { Slide } from "@dai/pptist/src/types/slides";
import { stylePacks, type StyleID } from "./design";
import { copy, validateCatalog, type StyleCatalog, type StyleDefinition, type PresetSelection, type PersonalStyle } from "./creation";
import { readStudioRecord, updateStudioRecord } from "./studio-storage";
import SlideThumbnail from "./SlideThumbnail.vue";
const props=defineProps<{identity:string;styleId:StyleID;preset?:PresetSelection;definition:StyleDefinition;previews:Partial<Record<StyleID,Slide>>;previewStyle:(definition:StyleDefinition)=>Slide}>();
const emit=defineEmits<{select:[styleId:StyleID,preset?:PresetSelection]}>();
const catalog=ref<StyleCatalog>({version:1,favorites:[],styles:[]}),filter=ref("all"),error=ref(""),notice=ref(""),busy=ref(false),ready=ref(false);
const modal=ref<"copy"|"version">(),name=ref(""),description=ref(""),versionName=ref(""),imagePolicy=ref<"artwork"|"none">("artwork"),titleFont=ref("Songti SC");
let alive=true;onBeforeUnmount(()=>{alive=false;});
const selectedId=computed(()=>props.preset?.id||props.styleId);
const owned=computed(()=>catalog.value.styles.find(s=>s.id===props.preset?.id));
const builtin=computed(()=>filter.value==="personal"?[]:stylePacks.filter(p=>filter.value!=="favorites"||catalog.value.favorites.includes(p.id)));
const personal=computed(()=>catalog.value.styles.filter(p=>filter.value!=="favorites"||catalog.value.favorites.includes(p.id)));
const personalPreviews=computed(()=>Object.fromEntries(personal.value.map(p=>[p.id,props.previewStyle(p.versions.at(-1)!.definition)])));
async function load(){try{const stored=await readStudioRecord<StyleCatalog>(props.identity,"styles");if(alive){catalog.value=stored?validateCatalog(stored.value):{version:1,favorites:[],styles:[]};ready.value=true;}}catch(e){if(alive)error.value=String(e);}}
onMounted(load);
async function mutate(fn:(c:StyleCatalog)=>void){
 if(busy.value||!ready.value)return;busy.value=true;error.value="";
 try{const r=await updateStudioRecord<StyleCatalog>(props.identity,"styles",previous=>{const c=previous?validateCatalog(previous):{version:1 as const,favorites:[],styles:[]};fn(c);return validateCatalog(c);});if(alive)catalog.value=r.value;}
 catch(e){if(alive)error.value=e instanceof Error?e.message:"保存风格失败。";throw e;}finally{if(alive)busy.value=false;}
}
async function favorite(id:string){try{await mutate(c=>{const i=c.favorites.indexOf(id);if(i<0)c.favorites.push(id);else c.favorites.splice(i,1);});}catch{}}
function selectPersonal(style:PersonalStyle,revision=style.versions.at(-1)!.id){
 const chosen=style.versions.find(v=>v.id===revision)!;emit("select",chosen.definition.baseStyleId,{id:style.id,name:style.name,revision:copy(chosen)});
}
function open(mode:"copy"|"version"){
 modal.value=mode;name.value=props.preset?.name||stylePacks.find(p=>p.id===props.styleId)!.name+" · 我的风格";
 description.value=owned.value?.description||"";
 versionName.value=mode==="version"?"版本 "+((owned.value?.versions.length||0)+1):"初版";
 imagePolicy.value=props.definition.imagePolicy;titleFont.value=props.definition.fonts.title;
}
async function save(){
 if(!name.value.trim()||!versionName.value.trim())return;
 const id=modal.value==="version"?owned.value?.id:crypto.randomUUID();if(!id)return;
 const revision={id:crypto.randomUUID(),name:versionName.value.trim(),createdAt:new Date().toISOString(),definition:{...copy(props.definition),imagePolicy:imagePolicy.value,fonts:{...props.definition.fonts,title:titleFont.value}}};
 try{
  await mutate(c=>{
   if(modal.value==="version"){const target=c.styles.find(s=>s.id===id);if(!target)throw new Error("此风格已不可用，请复制为新风格。");if(target.versions.some(v=>v.name===revision.name))throw new Error("版本名称已存在，请换一个名称。");target.versions.push(revision);}
   else c.styles.push({id,name:name.value.trim(),description:description.value.trim(),versions:[revision]});
  });
  if(!alive)return;const saved=catalog.value.styles.find(s=>s.id===id);if(!saved)return;
  selectPersonal(saved,revision.id);modal.value=undefined;filter.value="all";notice.value="已保存到此账号的当前浏览器，可导出风格备份。";
 }catch{}
}
function download(value:unknown,filename:string){const url=URL.createObjectURL(new Blob([JSON.stringify(value,null,2)],{type:"application/json"}));const a=document.createElement("a");a.href=url;a.download=filename;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);}
function exportStyle(){if(owned.value)download({format:"dai.presentation.style",version:1,style:owned.value},"presentation-style.json");}
async function importStyle(event:Event){
 const input=event.target as HTMLInputElement,file=input.files?.[0];input.value="";if(!file)return;
 try{
  if(file.size>300000)throw new Error("风格文件过大。");
  const raw=JSON.parse(await file.text());if(!alive)return;
  if(raw.format!=="dai.presentation.style"||raw.version!==1)throw new Error("请选择导出的风格文件。");
  const style=validateCatalog({version:1,favorites:[],styles:[raw.style]}).styles[0];style.id=crypto.randomUUID();
  await mutate(c=>c.styles.push(style));if(alive){selectPersonal(style);notice.value="已导入为独立风格，原有版本保持不变。";}
 }catch(e){if(alive)error.value=e instanceof Error?e.message:"导入失败。";}
}
</script>
<template>
 <section class="creation-style-library" aria-label="风格库">
  <div class="creation-row wrap"><strong>风格库</strong><DsTag>当前浏览器</DsTag><div class="creation-row"><DsButton v-for="item in [{id:'all',name:'全部'},{id:'favorites',name:'已收藏'},{id:'personal',name:'我的风格'}]" :key="item.id" :aria-pressed="filter===item.id" @click="filter=item.id">{{item.name}}</DsButton></div></div>
  <p class="creation-muted">保存配色、字体、配图规则与各类页面的版式偏好。风格不包含正文或创作材料。</p>
  <p v-if="error" class="creation-warning" role="alert">{{error}}</p><p v-if="notice" class="creation-muted" role="status">{{notice}}</p>
  <div class="creation-style-grid">
   <article v-for="pack in builtin" :key="pack.id" :class="{selected:selectedId===pack.id}">
    <button class="style-pick" :aria-label="pack.name+' '+pack.description" :aria-pressed="selectedId===pack.id" @click="emit('select',pack.id as StyleID)">
     <SlideThumbnail v-if="previews[pack.id as StyleID]" :slide="previews[pack.id as StyleID]!" /><img v-else :src="pack.art.cover" :alt="pack.name+'风格配图'" />
     <div class="style-copy"><strong>{{pack.name}}</strong><p>{{pack.description}}</p><small>内置 · {{pack.version}}</small></div>
    </button>
    <DsButton :disabled="busy||!ready" :aria-label="(catalog.favorites.includes(pack.id)?'取消收藏':'收藏')+pack.name" @click="favorite(pack.id)">{{catalog.favorites.includes(pack.id)?'已收藏':'收藏'}}</DsButton>
   </article>
   <article v-for="style in personal" :key="style.id" :class="{selected:selectedId===style.id}">
    <button class="style-pick" :aria-label="'使用风格 '+style.name" :aria-pressed="selectedId===style.id" @click="selectPersonal(style)">
     <SlideThumbnail :slide="personalPreviews[style.id]" />
     <div class="style-copy"><strong>{{style.name}}</strong><p>{{style.description||'基于内置风格积累的个人版式。'}}</p><small>我的风格 · {{style.versions.length}} 个版本</small></div>
    </button>
    <DsButton :disabled="busy" :aria-label="(catalog.favorites.includes(style.id)?'取消收藏':'收藏')+style.name" @click="favorite(style.id)">{{catalog.favorites.includes(style.id)?'已收藏':'收藏'}}</DsButton>
   </article>
  </div>
  <p v-if="!builtin.length&&!personal.length" class="creation-empty">{{filter==='favorites'?'还没有收藏的风格。':'还没有个人风格，先选择一个内置方向，再保存为自己的版本。'}}</p>
  <div class="creation-row wrap">
   <DsTag>{{preset?.name||stylePacks.find(p=>p.id===styleId)?.name}}</DsTag>
   <DsSelect v-if="owned" :model-value="preset?.revision.id" aria-label="风格版本" :options="owned.versions.map(v=>({value:v.id,label:v.name}))" @update:model-value="v=>selectPersonal(owned!,String(v))" />
   <DsButton :disabled="!ready||busy" @click="open('copy')">复制为我的风格</DsButton>
   <DsButton v-if="owned" :disabled="busy||owned.versions.length>=20" @click="open('version')">保存为新版本</DsButton>
   <DsButton v-if="owned" @click="exportStyle">导出此风格</DsButton>
   <label class="creation-file">导入风格<input type="file" accept=".json" aria-label="导入风格" :disabled="busy||!ready" @change="importStyle" /></label>
  </div>
  <p class="creation-muted">标题：{{definition.fonts.title}} · 正文：{{definition.fonts.body}} · {{definition.imagePolicy==='none'?'默认使用文字与图形':'默认使用风格配图'}}。个人风格在此浏览器按账号隔离保存，尚未同步到云端。</p>
  <DsModal :open="!!modal" :title="modal==='version'?'保存风格新版本':'复制为我的风格'" @close="modal=undefined">
   <div class="creation-fields">
    <label>风格名称<DsInput v-model="name" aria-label="风格名称" maxlength="60" :disabled="modal==='version'" /></label>
    <label v-if="modal==='copy'">适用场景<textarea v-model="description" aria-label="风格适用场景" maxlength="180" rows="2" /></label>
    <label>版本名称<DsInput v-model="versionName" aria-label="版本名称" maxlength="40" /></label>
    <label>标题字体<DsSelect v-model="titleFont" aria-label="风格标题字体" :options="[{value:'Songti SC',label:'宋体 · 叙事感'},{value:'PingFang SC',label:'苹方 · 清晰简洁'},{value:'Menlo',label:'Menlo · 等宽'}]" /></label>
    <label>配图规则<DsSelect v-model="imagePolicy" aria-label="风格配图规则" :options="[{value:'artwork',label:'使用风格配图'},{value:'none',label:'文字与图形优先'}]" /></label>
    <p>保留当前配色与页面版式偏好，不保存文稿内容。已有版本保持不变。</p>
   </div>
   <template #footer><DsButton :disabled="busy" @click="modal=undefined">取消</DsButton><DsButton variant="primary" :disabled="busy||!name.trim()||!versionName.trim()" @click="save">保存风格</DsButton></template>
  </DsModal>
 </section>
</template>
