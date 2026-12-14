<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { DsButton, DsInput, DsSelect } from "@/shared/ui";
import { copy, kindNames, planningIssues, type CreationDraft } from "./creation";
import type { PageKind } from "./design";
const props=defineProps<{draft:CreationDraft}>();
const emit=defineEmits<{change:[draft:CreationDraft]}>();
const selected=ref(0),undo=ref<CreationDraft>();
const page=computed(()=>props.draft.plan.pages[selected.value]),intent=computed(()=>props.draft.pages[selected.value]);
const issues=computed(()=>planningIssues(props.draft.plan));
watch(()=>props.draft.plan.pages.length,n=>{selected.value=Math.min(selected.value,n-1);});
const middle=computed(()=>selected.value>0&&selected.value<props.draft.plan.pages.length-1);
const types=computed(()=>Object.entries(kindNames).filter(([kind])=>middle.value?!["cover","closing"].includes(kind):kind===page.value.kind).map(([value,label])=>({value,label})));
function change(fn:(d:CreationDraft)=>void,structural=false){
 const d=copy(props.draft);if(structural)undo.value=copy(d);fn(d);d.stage="outline";emit("change",d);
}
function title(value:string){change(d=>{const old=d.plan.pages[selected.value].title;d.plan.pages[selected.value].title=value;if(d.pages[selected.value].goal===old.replaceAll("\n",""))d.pages[selected.value].goal=value.replaceAll("\n","").slice(0,300);});}
function kind(value:string|number){change(d=>{d.plan.pages[selected.value].kind=value as PageKind;d.pages[selected.value].layouts={};});}
function add(duplicate=false){
 change(d=>{
  const at=Math.min(selected.value+1,d.plan.pages.length-1),source=d.plan.pages[selected.value];
  d.plan.pages.splice(at,0,duplicate?{...copy(source),kind:["cover","closing"].includes(source.kind)?"statement":source.kind}:{kind:"statement",title:"新的核心观点",body:"",points:[]});
  d.pages.splice(at,0,{id:crypto.randomUUID(),goal:duplicate?intent.value.goal:"新的核心观点",visual:"auto",imageBrief:"",layouts:{}});
  selected.value=at;
 },true);
}
function move(delta:number){change(d=>{const at=selected.value,to=at+delta;[d.plan.pages[at],d.plan.pages[to]]=[d.plan.pages[to],d.plan.pages[at]];[d.pages[at],d.pages[to]]=[d.pages[to],d.pages[at]];selected.value=to;},true);}
function remove(){change(d=>{d.plan.pages.splice(selected.value,1);d.pages.splice(selected.value,1);selected.value=Math.min(selected.value,d.plan.pages.length-2);},true);}
function split(){change(d=>{
 const at=selected.value,p=d.plan.pages[at],next=copy(p);next.title=p.title+"（续）";next.points=p.points.splice(2);
 d.plan.pages.splice(at+1,0,next);d.pages.splice(at+1,0,{...copy(d.pages[at]),id:crypto.randomUUID(),layouts:{}});
},true);}
function restore(){if(!undo.value)return;emit("change",undo.value);undo.value=undefined;}
</script>
<template>
 <div class="outline-planner">
  <div class="creation-fields two">
   <label>文稿名称<DsInput :model-value="draft.plan.title" aria-label="大纲文稿名称" maxlength="120" @update:model-value="v=>change(d=>d.plan.title=v)" /></label>
   <label>目标听众<DsInput :model-value="draft.audience" aria-label="目标听众" placeholder="例如：产品团队、潜在客户" maxlength="200" @update:model-value="v=>change(d=>d.audience=v)" /></label>
  </div>
  <label class="creation-field">这次演示希望达成什么<DsInput :model-value="draft.purpose" aria-label="演示目的" placeholder="例如：让听众理解方案，并确定下一步行动" maxlength="300" @update:model-value="v=>change(d=>d.purpose=v)" /></label>
  <div class="outline-grid">
   <nav class="outline-nav" aria-label="大纲页面列表">
    <button v-for="(p,i) in draft.plan.pages" :key="draft.pages[i].id" :aria-current="selected===i?'true':undefined" :class="{active:selected===i}" @click="selected=i"><b>{{String(i+1).padStart(2,'0')}}</b><span>{{p.title||'未命名页面'}}<small>{{kindNames[p.kind]}} · {{p.points.length}} 个要点</small></span></button>
    <DsButton :disabled="draft.plan.pages.length>=30" @click="add()">添加内容页</DsButton>
   </nav>
   <section class="outline-editor" :aria-label="'第 '+(selected+1)+' 页内容'">
    <div class="creation-row"><strong>第 {{selected+1}} 页</strong><DsSelect :model-value="page.kind" aria-label="页面类型" :options="types" @update:model-value="kind" /><span class="creation-muted">{{draft.plan.pages.length}} / 30 页</span></div>
    <label class="creation-field">页面标题 <small>{{Array.from(page.title).length}} / 36 字</small><textarea :value="page.title" rows="2" maxlength="2000" aria-label="页面标题" @input="title(($event.target as HTMLTextAreaElement).value)" /></label>
    <label class="creation-field">引导正文 <small>{{Array.from(page.body).length}} / 120 字</small><textarea :value="page.body" rows="3" maxlength="6000" aria-label="页面引导正文" @input="change(d=>d.plan.pages[selected].body=($event.target as HTMLTextAreaElement).value)" /></label>
    <div class="outline-points">
     <div v-for="(pt,j) in page.points" :key="intent.id+':'+j" class="outline-point">
      <div class="creation-row"><strong>要点 {{j+1}}</strong><DsButton @click="change(d=>d.plan.pages[selected].points.splice(j,1),true)">移除要点 {{j+1}}</DsButton></div>
      <label>标题 <small>{{Array.from(pt.title).length}} / 18 字</small><DsInput :model-value="pt.title" :aria-label="'要点 '+(j+1)+' 标题'" maxlength="2000" @update:model-value="v=>change(d=>d.plan.pages[selected].points[j].title=v)" /></label>
      <label>说明 <small>{{Array.from(pt.body).length}} / 80 字</small><textarea :value="pt.body" rows="2" maxlength="6000" :aria-label="'要点 '+(j+1)+' 说明'" @input="change(d=>d.plan.pages[selected].points[j].body=($event.target as HTMLTextAreaElement).value)" /></label>
     </div>
     <DsButton v-if="!['cover','section','closing'].includes(page.kind)" :disabled="page.points.length>=4" @click="change(d=>d.plan.pages[selected].points.push({title:'新要点',body:'补充此要点的说明。'}),true)">添加要点</DsButton>
    </div>
    <div class="creation-row wrap">
     <DsButton :disabled="!middle||selected<=1" @click="move(-1)">上移页面</DsButton><DsButton :disabled="!middle||selected>=draft.plan.pages.length-2" @click="move(1)">下移页面</DsButton>
     <DsButton :disabled="draft.plan.pages.length>=30" @click="add(true)">复制此页</DsButton><DsButton :disabled="!middle||page.points.length!==4||draft.plan.pages.length>=30" @click="split">拆为两页</DsButton>
     <DsButton :disabled="!middle" @click="remove">移除此页</DsButton><DsButton v-if="undo" @click="restore">撤销结构调整</DsButton>
    </div>
    <p class="creation-muted">封面与结束页固定在首尾。四个要点可拆成两页；内容超长会提示，不会自动删减。</p>
   </section>
  </div>
  <div v-if="issues.length" class="creation-warning" role="alert"><strong>确认前请调整</strong><ul><li v-for="issue in issues" :key="issue">{{issue}}</li></ul></div>
 </div>
</template>
