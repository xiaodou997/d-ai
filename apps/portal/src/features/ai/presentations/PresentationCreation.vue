<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { DsButton, DsInput, DsSelect, DsTag } from "@/shared/ui";
import { parsePlan, stylePacks, layoutOptions, layoutNames, type ContentPlan, type LayoutID, type StyleID } from "./design";
import { builtinDefinition, copy, createDraft, validateDraft, creationMetadata, summarizeLayouts, planningIssues, kindNames, visualNames, type CreationDraft, type PresetSelection, type VisualMode, type StyleDefinition } from "./creation";
import { readStudioRecord, updateStudioRecord } from "./studio-storage";
import { compilePlan } from "./compiler";
import { loadVisualAssets, type VisualAssets } from "./visual-assets";
import { parseDocument, type PresentationDocument } from "./document";
import OutlinePlanner from "./OutlinePlanner.vue";
import PresentationStyleLibrary from "./PresentationStyleLibrary.vue";
import DesignPreview from "./DesignPreview.vue";
import SlideThumbnail from "./SlideThumbnail.vue";
import "./creation.css";
const props=defineProps<{plan:ContentPlan;identity:string;styleId:StyleID;demo?:boolean;taskId?:string;requestId?:string;busy?:boolean}>();
const emit=defineEmits<{adopt:[document:PresentationDocument];styleChange:[styleId:StyleID]}>();
const owner=props.identity,draft=ref(createDraft(props.plan,props.styleId)),pageIndex=ref(0),focus=ref(false),ready=ref(false),saving=ref(false),saved=ref(false),error=ref(""),storageError=ref(""),artError=ref(""),artLoading=ref(false);
const assets=ref<Partial<Record<StyleID,VisualAssets>>>({});
let alive=true,key="",revision=0,dirty=false,blocked=false,timer:ReturnType<typeof setTimeout>|undefined,inFlight:Promise<void>|undefined;
const steps=[{id:"outline",name:"确认大纲"},{id:"planning",name:"规划页面"},{id:"design",name:"选择风格"}] as const;
const page=computed(()=>draft.value.plan.pages[pageIndex.value]),intent=computed(()=>draft.value.pages[pageIndex.value]);
const contentIssues=computed(()=>planningIssues(draft.value.plan));
const definition=computed(()=>draft.value.preset?.revision.definition||builtinDefinition(draft.value.styleId));
const options=(style:StyleID)=>({assets:assets.value[style],visuals:draft.value.pages.map(p=>p.visual),layouts:Object.fromEntries(draft.value.pages.flatMap((p,i)=>p.layouts[style]?[[i,p.layouts[style]]]:[])),taskId:props.taskId,requestId:props.requestId});
const directions=computed(()=>{
 if(draft.value.stage==="outline")return;
 try{const plan=parsePlan(draft.value.plan,true);return Object.fromEntries(stylePacks.map(p=>[p.id,compilePlan(plan,p.id as StyleID,options(p.id as StyleID))])) as Record<StyleID,ReturnType<typeof compilePlan>>;}catch{return;}
});
const compiled=computed(()=>draft.value.preset&&directions.value?compilePlan(draft.value.plan,draft.value.styleId,{...options(draft.value.styleId),style:definition.value}):directions.value?.[draft.value.styleId]);
const previews=computed(()=>Object.fromEntries(stylePacks.map(p=>[p.id,directions.value?.[p.id as StyleID].document.slides[0]])));
const currentLayout=computed(()=>compiled.value?.document.design?.layouts?.[pageIndex.value]);
const savedDefinition=computed(()=>summarizeLayouts(draft.value,compiled.value?.document.design?.layouts||[]));
function previewStyle(style:StyleDefinition){return compilePlan({title:draft.value.plan.title,pages:[draft.value.plan.pages[0],draft.value.plan.pages.at(-1)!]},style.baseStyleId,{assets:assets.value[style.baseStyleId],style}).document.slides[0];}
const choices=computed(()=>{
 const useArt=intent.value.visual!=="text"&&(definition.value.imagePolicy!=="none"||intent.value.visual==="artwork"),art=useArt?assets.value[draft.value.styleId]:undefined;
 return layoutOptions(page.value.kind,draft.value.styleId).filter(l=>{
  if(l==="image-cover")return !!art?.cover;
  if(l==="photo-notes")return !!art?.detail&&page.value.points.length<=3;
  if(l==="editorial-feature")return !!art?.workshop&&page.value.points.length<=3;
  if(l==="editorial-atlas")return !!art?.archive&&page.value.points.length<=3;
  if(l==="editorial-gallery")return !!art?.gallery?.length;
  if(l==="editorial-chapter")return !!art?.cover&&!!art?.workshop;
  if(l==="editorial-dialogue")return page.value.points.length===2;
  return true;
 });
});
async function loadArt(){artLoading.value=true;artError.value="";try{const all=await loadVisualAssets();if(alive)assets.value=all;}catch(e){if(alive)artError.value=e instanceof Error?e.message:"配图加载失败";}finally{if(alive)artLoading.value=false;}}
onMounted(async()=>{
 void loadArt();
 try{
  const hash=await crypto.subtle.digest("SHA-256",new TextEncoder().encode(JSON.stringify(props.plan)));
  key="workflow:"+(props.taskId||Array.from(new Uint8Array(hash)).map(n=>n.toString(16).padStart(2,"0")).join(""));
  const stored=await readStudioRecord<CreationDraft>(owner,key);if(!alive)return;
  if(stored){const restored=validateDraft(stored.value);if(restored.stage!=="outline")parsePlan(restored.plan,true);draft.value=restored;revision=stored.revision;saved.value=true;emit("styleChange",restored.styleId);}
 }catch(e){if(alive){storageError.value=e instanceof Error?e.message:"创作规划无法恢复";blocked=true;}}
 finally{if(alive)ready.value=true;}
});
watch(draft,()=>{
 if(!ready.value)return;dirty=true;saved.value=false;clearTimeout(timer);timer=setTimeout(()=>{void flush();},450);
},{deep:true,flush:"sync"});
function update(value:CreationDraft){draft.value=validateDraft(value);pageIndex.value=Math.min(pageIndex.value,value.pages.length-1);error.value="";}
async function flush(){
 clearTimeout(timer);if(inFlight){await inFlight;return flush();}
 if(!ready.value||!dirty||!key||blocked)return;
 const snapshot=validateDraft(draft.value);dirty=false;saving.value=true;
 inFlight=updateStudioRecord<CreationDraft>(owner,key,()=>snapshot,revision).then(r=>{revision=r.revision;if(alive){saved.value=!dirty;storageError.value="";}}).catch(e=>{dirty=true;blocked=true;if(alive)storageError.value=e instanceof Error?e.message:"保存规划失败。";}).finally(()=>{inFlight=undefined;if(alive)saving.value=false;});
 await inFlight;
}
async function restore(){
 try{const stored=await readStudioRecord<CreationDraft>(owner,key);if(!stored||!alive)return;draft.value=validateDraft(stored.value);revision=stored.revision;dirty=false;blocked=false;storageError.value="";saved.value=true;pageIndex.value=0;emit("styleChange",draft.value.styleId);}catch(e){error.value=e instanceof Error?e.message:"读取失败。";}
}
onBeforeUnmount(()=>{clearTimeout(timer);void flush();alive=false;});
defineExpose({flush});
async function advance(){
 error.value="";
 try{
  parsePlan(draft.value.plan,true);
  if(draft.value.stage==="planning"&&draft.value.pages.some(p=>!p.goal.trim()))throw new Error("请为每页填写一个表达目标。");
  draft.value.stage=draft.value.stage==="outline"?"planning":"design";await flush();
 }catch(e){error.value=e instanceof Error?e.message:"请检查内容。";}
}
function previous(stage:CreationDraft["stage"]){draft.value.stage=stage;focus.value=false;error.value="";}
function selectStyle(styleId:StyleID,preset?:PresetSelection){
 const changedPreset=draft.value.preset?.revision.id!==preset?.revision.id;
 if(changedPreset)draft.value.pages.forEach(p=>delete p.layouts[styleId]);
 draft.value.styleId=styleId;draft.value.preset=preset?copy(preset):undefined;emit("styleChange",styleId);
}
function changeLayout(value:string|number){intent.value.layouts[draft.value.styleId]=value as LayoutID;}
function visual(value:string|number){intent.value.visual=value as VisualMode;}
async function adopt(){
 if(!compiled.value||props.busy||artLoading.value)return;await flush();
 const document=copy(compiled.value.document);document.design!.creation=creationMetadata(draft.value);emit("adopt",parseDocument(document));
}
function exportDraft(){const url=URL.createObjectURL(new Blob([JSON.stringify({format:"dai.presentation.workflow",version:1,draft:draft.value},null,2)],{type:"application/json"}));const a=document.createElement("a");a.href=url;a.download="presentation-workflow.json";a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);}
async function importDraft(event:Event){const input=event.target as HTMLInputElement,file=input.files?.[0];input.value="";if(!file)return;try{
 if(file.size>1000000)throw new Error("规划文件过大。");
 const raw=JSON.parse(await file.text());if(!alive)return;
 if(raw.format!=="dai.presentation.workflow"||raw.version!==1)throw new Error("请选择导出的创作规划。");
 const imported=validateDraft(raw.draft);imported.stage="outline";update(imported);emit("styleChange",imported.styleId);await flush();
}catch(e){error.value=e instanceof Error?e.message:"导入失败。";}}
function previewKey(event:KeyboardEvent,index:number){const n=draft.value.pages.length;let next=index;if(event.key==="ArrowRight"||event.key==="ArrowDown")next=(index+1)%n;else if(event.key==="ArrowLeft"||event.key==="ArrowUp")next=(index+n-1)%n;else if(event.key==="Home")next=0;else if(event.key==="End")next=n-1;else return;event.preventDefault();pageIndex.value=next;document.getElementById("creation-page-"+next)?.focus();}
</script>
<template>
 <div class="presentation-creation" :aria-busy="!ready">
  <nav class="creation-steps" aria-label="创作步骤"><button v-for="(step,i) in steps" :key="step.id" :aria-current="draft.stage===step.id?'step':undefined" :disabled="i>steps.findIndex(s=>s.id===draft.stage)||!ready" @click="previous(step.id)"><b>{{String(i+1).padStart(2,'0')}}</b>{{step.name}}</button><span><b>04</b>画布编辑</span></nav>
  <div class="creation-heading">
   <div><p class="creation-eyebrow">{{draft.stage==='outline'?'先确定要讲什么':draft.stage==='planning'?'为每一页确定表达方式':'让同一份内容呈现不同气质'}}</p><h2>{{draft.stage==='outline'?'确认你的内容大纲':draft.stage==='planning'?'规划每一页的画面':draft.plan.title}}</h2><p>{{draft.stage==='outline'?'调整顺序、完善观点，再进入设计。':draft.stage==='planning'?'写清表达目标，确定图片需求，预览适合的版式。':'选择或积累风格，确认后进入可编辑画布。'}}</p></div>
   <DsButton v-if="draft.stage!=='design'" variant="primary" :disabled="!ready||!!contentIssues.length" @click="advance">{{draft.stage==='outline'?'确认大纲，规划页面':'确认设计，选择风格'}}</DsButton>
   <DsButton v-else variant="primary" :disabled="!compiled||busy||artLoading||!ready" @click="adopt">{{demo?(draft.plan.pages.length===10?'进入十页编辑':'进入 '+draft.plan.pages.length+' 页编辑'):'采用此风格并保存工程'}}</DsButton>
  </div>
  <div class="creation-row wrap creation-persistence"><span role="status">{{!ready?'正在读取创作规划…':saving?'正在保存规划…':saved?'创作规划已保存到当前浏览器':'规划会自动保存在当前浏览器'}}</span><DsButton @click="exportDraft">导出创作规划</DsButton><label class="creation-file">导入规划<input type="file" accept=".json" aria-label="导入创作规划" :disabled="!ready" @change="importDraft" /></label></div>
  <p v-if="error" class="creation-warning" role="alert">{{error}}</p><div v-if="storageError" class="creation-warning" role="alert">{{storageError}} <DsButton :disabled="!key" @click="restore">载入已保存规划</DsButton></div>
  <div :inert="!ready||undefined">
   <OutlinePlanner v-if="draft.stage==='outline'" :draft="draft" @change="update" />
   <template v-else-if="compiled">
    <PresentationStyleLibrary v-if="draft.stage==='design'&&!focus" :identity="identity" :style-id="draft.styleId" :preset="draft.preset" :definition="savedDefinition" :previews="previews" :preview-style="previewStyle" @select="selectStyle" />
    <div v-if="artError" class="creation-row wrap creation-warning"><span>{{artError}} 当前使用文字版式，内容仍然完整。</span><DsButton @click="loadArt">重试配图</DsButton></div>
    <p v-if="artLoading" class="creation-muted" role="status">正在准备风格配图…</p>
    <div class="creation-canvas-grid">
     <nav class="creation-filmstrip" role="tablist" aria-label="页面预览">
      <button v-for="(slide,i) in compiled.document.slides" :id="'creation-page-'+i" :key="draft.pages[i].id" role="tab" :aria-label="String(i+1).padStart(2,'0')+' '+draft.plan.pages[i].title" :aria-selected="pageIndex===i" :tabindex="pageIndex===i?0:-1" :class="{active:pageIndex===i}" @click="pageIndex=i" @keydown="previewKey($event,i)"><SlideThumbnail :slide="slide" /><span><b>{{String(i+1).padStart(2,'0')}}</b>{{draft.plan.pages[i].title}}</span></button>
     </nav>
     <div class="creation-page">
      <div v-if="draft.stage==='planning'" class="planning-form">
       <div class="creation-row"><DsTag>{{kindNames[page.kind]}}</DsTag><strong>第 {{pageIndex+1}} 页的设计规划</strong></div>
       <label>这一页要传达什么<DsInput v-model="intent.goal" aria-label="本页表达目标" maxlength="300" /></label>
       <div class="creation-fields two"><label>画面表达<DsSelect :model-value="intent.visual" aria-label="本页画面表达" :options="Object.entries(visualNames).map(([value,label])=>({value,label}))" @update:model-value="visual" /></label><label>配图需求<DsInput v-model="intent.imageBrief" aria-label="本页配图需求" maxlength="500" placeholder="例如：手工制作细节，暖色侧光" /></label></div>
       <p class="creation-muted">配图需求会随工程保存。当前使用内置风格插图，尚未自动生成主题图片；进入画布后可替换。</p>
      </div>
      <div class="creation-row page-controls"><span>{{pageIndex+1}} / {{draft.plan.pages.length}}</span><label>本页版式<DsSelect :model-value="currentLayout" aria-label="本页版式" :options="choices.map(value=>({value,label:layoutNames[value]}))" @update:model-value="changeLayout" /></label><DsButton v-if="draft.stage==='design'" :aria-pressed="focus" @click="focus=!focus">{{focus?'显示风格':'专注预览'}}</DsButton></div>
      <DesignPreview :document="compiled.document" :page="pageIndex" />
      <p class="creation-muted">{{layoutNames[currentLayout!]}} · {{intent.goal}}</p>
     </div>
    </div>
    <p v-if="compiled.issues.length" class="creation-warning">有 {{compiled.issues.length}} 处文字容量提示，进入画布后请检查：{{compiled.issues[0].message}}。</p>
   </template>
  </div>
 </div>
</template>
