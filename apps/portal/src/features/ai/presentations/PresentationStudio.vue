<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount } from "vue";
import { Presentation, ArrowLeft, Sparkles, Cloud, History } from "lucide-vue-next";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsSelect, DsTag } from "@/shared/ui";
import { presentationsApi as api, type PresentationSummary, type PresentationTask, type PresentationTaskRequest, type PresentationResult } from "@/api/workspacePresentations";
import { runtimeChatApi } from "@/api/aiCustomer";
import type { ChatModel } from "@/api/types/aiCustomer";
import { useWorkspaceContext, useWorkspaceMutation } from "../workbench/useWorkspaceContext";
import PresentationWorkspace from "./PresentationWorkspace.vue";
import PresentationCreation from "./PresentationCreation.vue";
import { stylePacks, parsePlan, type StyleID, type ContentPlan } from "./design";
import { readDraft, saveDraft } from "./drafts";
import { parseDocument, migrateDocument, applyTextChanges, plainText, type EditorState, type PresentationDocument } from "./document";
import { readGenerationIntent, writeGenerationIntent, clearGenerationIntent, type GenerationIntent } from "./requests";
import demoPlan from "./demo-plan.json";
import { demoCases } from "./demo-cases";

const props=defineProps<{demo?:boolean}>();
const {identity}=useWorkspaceContext(),mutation=useWorkspaceMutation();
const library=ref<PresentationSummary[]>([]),cursor=ref(""),tasks=ref<PresentationTask[]>([]),taskCursor=ref(""),tasksMore=ref(false);
const models=ref<ChatModel[]>([]),modelKey=ref(""),brief=ref(""),styleId=ref<StyleID>("editorial"),instruction=ref("更简洁，保留事实和关键信息");
const loading=ref(false),busy=ref(false),error=ref(""),notice=ref(""),pending=ref<GenerationIntent>(),activeTask=ref<PresentationTask>();
const candidate=ref<ContentPlan>(),candidateTask=ref<PresentationTask>(),candidateSeed=ref(0),creation=ref<InstanceType<typeof PresentationCreation>>();
watch(candidate,()=>{candidateSeed.value++;});
const demoScope=ref(""),demoDrafts=ref<Partial<Record<StyleID,{scope:string;title:string}>>>({});
const current=ref<PresentationSummary>(),document=ref<PresentationDocument>(),editor=ref<InstanceType<typeof PresentationWorkspace>>(),editorState=ref<EditorState>();
const editorKey=ref(0),preferCloud=ref(false),conflict=ref(false),lastCloudJSON=ref("");
const versions=ref<PresentationSummary[]>([]),versionChoice=ref(""),proposal=ref<PresentationResult>();
const modelOptions=computed(()=>models.value.map(m=>({value:`${m.group_id}|${m.model_code}`,label:m.model_code+(m.group_name?` · ${m.group_name}`:"")})));
const dirty=computed(()=>!!editorState.value && JSON.stringify(editorState.value.document)!==lastCloudJSON.value);
const working=computed(()=>busy.value||mutation.busy.value||loading.value);
const status=(s:string)=>({pending:"排队中",running:"生成中",completed:"可查看结果",failed:"生成未完成",cancelled:"已取消"}[s]||s);
let epoch=0,taskEpoch=0,abort:AbortController|undefined,timer:ReturnType<typeof setTimeout>|undefined;
function message(e:unknown){return e instanceof Error?e.message:"操作失败，请重试";}
async function readDemoDrafts(){
 if(!props.demo)return;
 const found:Partial<Record<StyleID,{scope:string;title:string}>>={};
 for(const pack of stylePacks){
  const style=pack.id as StyleID,prefixes=["1.2.0","1.1.0"].map(version=>"compiled-v2:"+version+":"+style);
  const latest=localStorage.getItem("presentation-demo-latest:"+style);
  const scopes=[...(latest&&prefixes.some(prefix=>latest.startsWith(prefix+":"))?[latest]:[]),...prefixes,"compiled-v2:"+style];
  for(const scope of scopes){const saved=await readDraft("local-presentation-validation:"+scope);if(saved){found[style]={scope,title:saved.document.title};break;}}
 }
 demoDrafts.value=found;
}
async function resumeDemoDraft(){await run(async()=>{
 const saved=demoDrafts.value[styleId.value];if(!saved)return;
 const draft=await readDraft("local-presentation-validation:"+saved.scope);
 if(!draft)throw new Error("未找到本地草稿，请重新选择文稿。");
 demoScope.value=saved.scope;document.value=draft.document;lastCloudJSON.value=JSON.stringify(draft.document);editorState.value=undefined;candidate.value=undefined;editorKey.value++;
 notice.value="已恢复本地草稿，保留原有版式和修改。";
});}
async function refresh(more=false){
 if(props.demo)return;const stamp=epoch;
 const [docs,jobs]=await Promise.all([api.list(more?cursor.value:undefined,abort?.signal),api.tasks(undefined,abort?.signal)]);
 if(stamp!==epoch)return;library.value=more?[...library.value,...(docs.items||[])]:docs.items||[];cursor.value=docs.next_cursor||"";tasks.value=jobs.items;tasksMore.value=jobs.has_more;taskCursor.value=jobs.items.at(-1)?.id||"";
}
async function setup(){
 const stamp=++epoch;taskEpoch++;abort?.abort();clearTimeout(timer);abort=new AbortController();mutation.reset();
 brief.value="";instruction.value="更简洁，保留事实和关键信息";candidateTask.value=undefined;versions.value=[];versionChoice.value="";conflict.value=false;lastCloudJSON.value="";preferCloud.value=false;
 library.value=[];tasks.value=[];current.value=undefined;document.value=undefined;editorState.value=undefined;candidate.value=undefined;proposal.value=undefined;activeTask.value=undefined;models.value=[];modelKey.value="";error.value="";notice.value="";pending.value=undefined;busy.value=false;
 if(props.demo){candidate.value=parsePlan(demoPlan);notice.value="这是本次对话编写的十页内容，用于验证排版与编辑；没有调用项目模型。";void readDemoDrafts().catch(e=>{error.value=message(e);});return;}
 loading.value=true;
 try{pending.value=readGenerationIntent(identity.value);const [,available]=await Promise.all([refresh(),runtimeChatApi.listModels()]);if(stamp!==epoch)return;models.value=available.filter(m=>m.status==="active"&&!!m.group_id);modelKey.value=modelOptions.value[0]?.value||"";}
 catch(e){if(stamp===epoch)error.value=message(e);}
 finally{if(stamp===epoch)loading.value=false;}
}
watch(identity,setup,{immediate:true});
onBeforeUnmount(()=>{epoch++;abort?.abort();clearTimeout(timer);});
async function run(fn:()=>Promise<void>){if(working.value)return;const stamp=epoch;busy.value=true;error.value="";notice.value="";try{await fn();}catch(e){if(stamp===epoch)error.value=message(e);}finally{if(stamp===epoch)busy.value=false;}}
async function open(id:string,cloudOnly=false){
 const stamp=epoch;taskEpoch++;clearTimeout(timer);await editor.value?.flushDraft();if(stamp!==epoch)return;const cloud=await api.get(id,0,abort?.signal);if(stamp!==epoch)return;
 const d=migrateDocument(parseDocument(JSON.parse(cloud.document)));
 current.value=cloud;document.value=d;lastCloudJSON.value=JSON.stringify(d);candidate.value=undefined;editorState.value=undefined;proposal.value=undefined;conflict.value=false;preferCloud.value=cloudOnly;editorKey.value++;versions.value=[];
 const items=await api.versions(id,abort?.signal);if(stamp===epoch&&current.value?.id===id){versions.value=items||[];versionChoice.value=String(items?.[0]?.revision||"");}
}
async function back(){await run(async()=>{const stamp=epoch;taskEpoch++;clearTimeout(timer);await creation.value?.flush();await editor.value?.flushDraft();if(stamp!==epoch)return;document.value=undefined;current.value=undefined;editorState.value=undefined;proposal.value=undefined;candidate.value=undefined;await refresh();});}
async function importConversation(event:Event){
 const input=event.target as HTMLInputElement,file=input.files?.[0];input.value="";if(!file)return;
 await run(async()=>{const stamp=epoch;if(file.size>120000)throw new Error("AI 结果文件过大");const raw=JSON.parse(await file.text());if(stamp!==epoch)return;
  if(raw.format!=="dai.presentation.ai"||raw.version!==1||raw.source!=="conversation")throw new Error("请导入当前对话提供的文稿 AI 结果文件");
  if(raw.plan){const plan=parsePlan(raw.plan);await editor.value?.flushDraft();if(stamp!==epoch)return;candidate.value=plan;candidateTask.value=undefined;notice.value="已导入对话生成的十页内容，没有调用项目模型。";}
  else if(raw.change && editor.value){const base=await editor.value.getSnapshot();if(stamp!==epoch)return;const c=raw.change,el=base.document.slides.find(s=>s.id===c.slideId)?.elements.find(e=>e.id===c.elementId);if(!el||el.type!=="text"||plainText(el.content)!==c.before||typeof c.text!=="string"||!c.text.trim()||c.text.length>1000)throw new Error("修改目标或原文已变化，建议未导入");proposal.value={state:"proposal_ready",style_id:styleId.value,document_id:current.value?.id,base_revision:current.value?.revision,slide_id:c.slideId,element_id:c.elementId,before:c.before,text:c.text};notice.value="已导入对话提供的局部改写，请确认后应用。";}
  else throw new Error("文件需要包含十页内容规划，或当前文稿的单处修改建议");
 });
}
function useDemo(id:string){const example=demoCases.find(c=>c.id===id);if(!example)return;styleId.value=example.style;candidateTask.value=undefined;candidate.value=parsePlan(example.plan);notice.value="当前对话编写的"+example.name+"示例，用于验证创作流程，没有调用项目模型。";}
function downloadJSON(value:unknown,name:string){const url=URL.createObjectURL(new Blob([JSON.stringify(value,null,2)],{type:"application/json"}));const a=window.document.createElement("a");a.href=url;a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(url),30000);}
async function exportTarget(){await run(async()=>{const stamp=epoch,target=await editor.value?.target();if(!target||stamp!==epoch)return;downloadJSON({format:"dai.presentation.ai-request",version:1,instruction:instruction.value,change:{slideId:target.slideId,elementId:target.elementId,before:target.before}},"presentation-ai-request.json");notice.value="已导出选中文字。将该文件交给当前对话，可生成对应修改建议。";});}
function selection(){const m=models.value.find(m=>`${m.group_id}|${m.model_code}`===modelKey.value);if(!m)throw new Error("请选择可用模型");return m;}
async function submit(input?:PresentationTaskRequest){
 await run(async()=>{
  const stamp=epoch,who=identity.value;
  let intent=pending.value;
  if(!intent){if(!input)throw new Error("没有待恢复请求");intent={key:crypto.randomUUID(),input};writeGenerationIntent(who,intent);pending.value=intent;}
  const accepted=await api.submit(intent.input,intent.key);if(stamp!==epoch)return;
  clearGenerationIntent(who);pending.value=undefined;notice.value="任务已提交，可离开页面后在生成记录中继续。";await inspect(accepted.id);
 });
}
async function generate(){try{const m=selection();await submit({kind:"plan",brief:brief.value.trim(),style_id:styleId.value,model_code:m.model_code,group_id:m.group_id});}catch(e){error.value=message(e);}}
async function inspect(id:string,pollVersion?:number){
 const stamp=epoch,inspection=pollVersion??++taskEpoch;clearTimeout(timer);const task=await api.task(id,abort?.signal);if(stamp!==epoch||inspection!==taskEpoch)return;activeTask.value=task;
 const old=tasks.value.findIndex(t=>t.id===id);if(old<0)tasks.value.unshift(task);else tasks.value[old]=task;
 if(task.status==="pending"||task.status==="running"){timer=setTimeout(()=>{void inspect(id,inspection).catch(e=>{if(stamp===epoch&&inspection===taskEpoch)error.value=message(e);});},1500);return;}
 if(task.status==="failed"){error.value=task.error?.message||"生成未完成";return;}
 if(task.result?.state==="design_ready" && task.result.plan){await editor.value?.flushDraft();if(stamp!==epoch||inspection!==taskEpoch)return;candidate.value=parsePlan(task.result.plan);candidateTask.value=task;styleId.value=task.result.style_id;}
 if(task.result?.state==="proposal_ready")proposal.value=task.result;
}
async function materialize(d:PresentationDocument){
 if(props.demo){await run(async()=>{
  const scope="compiled-v2:1.2.0:"+styleId.value+":"+crypto.randomUUID();
  await saveDraft("local-presentation-validation:"+scope,d,0);
  localStorage.setItem("presentation-demo-latest:"+styleId.value,scope);
  demoDrafts.value={...demoDrafts.value,[styleId.value]:{scope,title:d.title}};demoScope.value=scope;
  document.value=d;editorState.value=undefined;lastCloudJSON.value=JSON.stringify(d);candidate.value=undefined;editorKey.value++;
 });return;}
 const task=candidateTask.value,stamp=epoch;error.value="";
 const digest=await crypto.subtle.digest("SHA-256",new TextEncoder().encode(JSON.stringify(d)));
 if(stamp!==epoch)return;
 const fingerprint=Array.from(new Uint8Array(digest)).map(n=>n.toString(16).padStart(2,"0")).join("").slice(0,32);
 const saved=await mutation.run(["materialize",task?.id,styleId.value,JSON.stringify(d)],key=>api.create(JSON.stringify(d),task?"presentation:"+task.id+":"+fingerprint:key));
 if(saved&&stamp===epoch)await run(()=>open(saved.id));
}
async function save(copy=false):Promise<PresentationSummary|undefined>{
 const stamp=epoch,base=await editor.value?.getSnapshot(copy);if(!base||stamp!==epoch)return;
 if(!copy && conflict.value)throw new Error("云端已有其他修改，请另存副本或打开最新云端版本。");
 const raw=JSON.stringify(migrateDocument(base.document)),doc=current.value;
 const saved=await mutation.run(["save",copy?"copy":doc?.id,doc?.revision,raw],key=>copy||!doc?api.create(raw,key):api.save(doc.id,doc.revision,raw,key).catch(e=>{if((e as {status?:number})?.status===409)conflict.value=true;throw e;}));
 if(!saved||stamp!==epoch)return;
 lastCloudJSON.value=raw;current.value=saved;notice.value=`已保存到云端 · 版本 ${saved.revision}`;conflict.value=false;
 if(copy){document.value=parseDocument(JSON.parse(raw));editorKey.value++;preferCloud.value=true;}
 const items=await api.versions(saved.id,abort?.signal);if(stamp===epoch)versions.value=items||[];
 return saved;
}
async function rename(title:string){await run(async()=>{const value=title.trim();if(!value||value.length>120)throw new Error("文稿名称需要 1 至 120 字");const stamp=epoch,base=await editor.value?.getSnapshot();if(!base||stamp!==epoch)return;const d=parseDocument(base.document);d.title=value;if(d.design?.plan)d.design.plan.title=value;await editor.value!.replaceDocument(d,base.revision);});}
async function saveClick(copy=false){await run(async()=>{await save(copy);});}
async function rewrite(){
 if(pending.value){await submit();return;}
 await run(async()=>{
  const stamp=epoch,m=selection();if(!current.value||!editor.value)throw new Error("请先保存工程");
  const saved=await save();if(!saved||stamp!==epoch)return;
  const target=await editor.value.target();if(stamp!==epoch)return;
  // Persisted scene must still match the snapshot used for this paid request.
  if(JSON.stringify(target.base.document)!==lastCloudJSON.value)throw new Error("文稿在保存期间已变化，请重新提交改写。");
  const input:PresentationTaskRequest={kind:"rewrite",brief:instruction.value,style_id:(target.base.document.design?.styleId==="custom"?"business":target.base.document.design?.styleId)||styleId.value,group_id:m.group_id,model_code:m.model_code,document_id:saved.id,base_revision:saved.revision,slide_id:target.slideId,element_id:target.elementId};
  const intent={key:crypto.randomUUID(),input};writeGenerationIntent(identity.value,intent);pending.value=intent;
  const result=await api.submit(input,intent.key);if(stamp!==epoch)return;clearGenerationIntent(identity.value);pending.value=undefined;await inspect(result.id);
 });
}
async function applyProposal(){await run(async()=>{
 const stamp=epoch,p=proposal.value;if(!p||!editor.value||p.document_id!==current.value?.id||p.base_revision!==current.value?.revision)throw new Error("建议基于其他工程或旧版本，请打开对应工程或重新生成。");
 const base=await editor.value.getSnapshot();if(stamp!==epoch)return;const el=base.document.slides.find(s=>s.id===p.slide_id)?.elements.find(e=>e.id===p.element_id);
 if(!el||el.type!=="text"||plainText(el.content)!==p.before)throw new Error("原文已修改，建议未应用。");
 const next=applyTextChanges(base.document,[{slideId:p.slide_id!,elementId:p.element_id!,text:p.text!}]);
 await editor.value.replaceDocument(next,base.revision);proposal.value=undefined;notice.value="已应用局部修改，可撤销；保存到云端后会形成新版本。";
});}
async function restoreVersion(){await run(async()=>{
 if(!current.value||!editor.value)return;const stamp=epoch,base=await editor.value.getSnapshot();if(stamp!==epoch||!current.value)return;const id=current.value.id;
 const old=await api.get(id,Number(versionChoice.value),abort?.signal);if(stamp!==epoch||id!==current.value?.id)return;
 await editor.value.replaceDocument(migrateDocument(parseDocument(JSON.parse(old.document))),base.revision);notice.value="历史版本已载入画布，可撤销；保存后将创建一个新版本。";
});}
async function moreTasks(){await run(async()=>{const stamp=epoch,page=await api.tasks(taskCursor.value,abort?.signal);if(stamp!==epoch)return;tasks.value.push(...page.items);tasksMore.value=page.has_more;taskCursor.value=page.items.at(-1)?.id||taskCursor.value;});}
</script>
<template>
 <div class="presentation-studio">
 <PortalPagePanel :icon="Presentation" :breadcrumbs="[{label:props.demo?'演示设计室 · 创作流程':'演示文稿'}]" :description="props.demo?'本地工作流预览':'从内容构思到可编辑交付'">
 <template #actions><DsTag>{{props.demo?'本地预览':'试用版'}}</DsTag><DsButton v-if="document||candidate" :disabled="working" @click="back"><ArrowLeft :size="15" />我的文稿</DsButton></template>
 <div class="studio-body">
 <p v-if="error||mutation.error.value" class="studio-error" role="alert">{{error||mutation.error.value}}</p><p v-if="notice" class="studio-notice" role="status">{{notice}}</p>
 <div v-if="pending" class="resume-request"><strong>上次提交的结果尚未确认</strong><span>可使用同一请求标识恢复，避免重复创建任务。</span><DsButton :disabled="working" @click="submit()">恢复上次请求</DsButton></div>
 <div v-if="activeTask" class="active-task" role="status"><span>{{status(activeTask.status)}} · {{activeTask.model}}</span><span v-if="activeTask.usage">实际费用 ${{activeTask.usage.cost_usd.toFixed(6)}}</span><DsButton v-if="['pending','running'].includes(activeTask.status)" :disabled="working" @click="run(async()=>{await api.cancel(activeTask!.id);await inspect(activeTask!.id);})">取消生成</DsButton><DsButton :disabled="working" @click="run(()=>inspect(activeTask!.id))">重新读取结果</DsButton></div>
 <details class="conversation-details" :open="!candidate"><summary>对话 AI 内容与文件导入</summary><div class="conversation-import"><span>由当前对话提供 AI 内容</span><input type="file" accept=".json" aria-label="导入对话 AI 结果" :disabled="working" @change="importConversation" /><DsButton v-if="document" :disabled="working" @click="exportTarget">导出选中文字给 AI</DsButton></div></details>
 <template v-if="candidate">
  <div v-if="props.demo&&demoDrafts[styleId]" class="local-draft-resume"><span>此风格已有本地草稿，原有修改仍然保留。</span><DsButton :disabled="working" @click="resumeDemoDraft">继续本地草稿</DsButton></div>
  <PresentationCreation :key="identity+':'+candidateSeed" ref="creation" :plan="candidate" :identity="props.demo?'local-presentation-validation':identity" :style-id="styleId" :demo="props.demo" :task-id="candidateTask?.id" :request-id="candidateTask?.request_id" :busy="working" @style-change="styleId=$event" @adopt="materialize" />
 </template>
 <template v-else-if="document">
  <div class="cloud-toolbar"><input :value="editorState?.document.title||document.title" aria-label="文稿名称" maxlength="120" :disabled="working" @change="rename(($event.target as HTMLInputElement).value)" /><DsTag v-if="current">云端版本 {{current.revision}}</DsTag><span>{{dirty?'有未同步修改':'画面已同步'}}</span><DsButton v-if="!props.demo" variant="primary" :disabled="working||conflict" @click="saveClick()"><Cloud :size="15" />保存到云端</DsButton><DsButton v-if="!props.demo" :disabled="working" @click="saveClick(true)">另存副本</DsButton><DsButton v-if="conflict&&current" :disabled="working" @click="run(()=>open(current!.id,true))">打开最新云端版本</DsButton></div>
  <div v-if="!props.demo" class="revision-tools"><History :size="17" /><DsSelect v-model="versionChoice" aria-label="云端历史版本" :options="versions.map(v=>({value:String(v.revision),label:`版本 ${v.revision} · ${new Date(v.updated_at).toLocaleString()}`}))" /><DsButton :disabled="working||!versionChoice" @click="restoreVersion">载入历史版本</DsButton><span>保留最近 20 次云端保存；载入后仍可撤销。</span></div>
  <div v-if="!props.demo" class="rewrite-tools"><Sparkles :size="18" /><DsSelect v-model="modelKey" aria-label="改写模型" :options="modelOptions" /><input v-model="instruction" aria-label="AI 改写要求" maxlength="2000" /><DsButton :disabled="working||!modelKey||!current||conflict||!instruction.trim()" @click="rewrite">保存并改写选中文字</DsButton></div>
  <div v-if="proposal" class="proposal"><strong>AI 修改建议</strong><p class="before">{{proposal.before}}</p><p>{{proposal.text}}</p><DsButton variant="primary" :disabled="working" @click="applyProposal">应用这处修改</DsButton><DsButton @click="proposal=undefined">忽略建议</DsButton></div>
 </template>
 <template v-else>
  <div class="studio-intro"><p class="eyebrow">LANMIAO / PRESENTATION STUDIO</p><h2>先把故事想清楚，<br />再让设计帮你表达。</h2><p>输入主题和材料，确认大纲、规划页面、选择风格，再进入画布继续打磨。</p></div>
  <div class="composer"><label><strong>01 / 主题与材料</strong><textarea v-model="brief" maxlength="6000" rows="6" aria-label="演示主题与材料" placeholder="例如：为内部团队介绍产品方案。说明目标听众、核心结论与可使用的事实材料…" /></label>
   <div><strong>02 / 参考风格</strong><div class="style-cards"><button v-for="pack in stylePacks" :key="pack.id" :aria-pressed="styleId===pack.id" :class="{selected:styleId===pack.id}" @click="styleId=pack.id as StyleID"><img :src="pack.art.cover" :alt="pack.name+'风格配图'" /><strong>{{pack.name}}</strong><span>{{pack.description}}</span></button></div><p class="hint">上图为风格配图；生成后会用你的内容展示完整样页。</p></div>
   <div v-if="!props.demo" class="generate-row"><DsSelect v-model="modelKey" aria-label="文稿生成模型" placeholder="选择当前账号可用模型" :options="modelOptions" :disabled="working" /><DsButton variant="primary" :disabled="working||!brief.trim()||!modelKey||!!pending" @click="generate"><Sparkles :size="16" />生成十页内容</DsButton><span>模型调用按实际用量计费。</span></div>
   <div v-else class="demo-cases"><h3>用不同内容验证创作流程</h3><p class="hint">以下示例由当前对话编写。网页尚未连接可实时生成任意主题的模型服务。</p><div class="document-list"><button v-for="example in demoCases" :key="example.id" :aria-label="'使用'+example.name+'示例'" @click="useDemo(example.id)"><strong>{{example.name}}</strong><span>{{example.description}}</span></button></div></div>
  </div>
  <div v-if="loading" role="status">正在读取文稿与可用模型…</div>
  <section v-if="!props.demo" class="cloud-library"><div class="library-heading"><h3>我的文稿</h3><DsButton :disabled="working" @click="run(()=>refresh())">刷新列表</DsButton></div><p v-if="!library.length&&!loading" class="hint">保存的文稿会出现在这里，可在其他浏览器继续编辑。</p><div class="document-list"><button v-for="d in library" :key="d.id" :disabled="working" @click="run(()=>open(d.id))"><Presentation :size="24" /><strong>{{d.title}}</strong><span>{{d.pages}} 页 · 版本 {{d.revision}}</span><span>{{new Date(d.updated_at).toLocaleString()}}</span></button></div><DsButton v-if="cursor" :disabled="working" @click="run(()=>refresh(true))">更多文稿</DsButton></section>
 </template>
 <section v-if="!props.demo&&tasks.length" class="task-history"><h3>生成记录</h3><div v-for="t in tasks" :key="t.id"><span>{{new Date(t.created_at).toLocaleString()}}</span><span>{{t.model}}</span><DsTag>{{status(t.status)}}</DsTag><span v-if="t.usage">${{t.usage.cost_usd.toFixed(6)}}</span><DsButton :disabled="working" @click="run(()=>inspect(t.id))">查看 / 继续</DsButton></div><DsButton v-if="tasksMore" :disabled="working" @click="moreTasks">更早的生成记录</DsButton></section>
 </div>
 </PortalPagePanel>
 <PresentationWorkspace v-if="document&&!candidate" :key="`${identity}:${editorKey}`" ref="editor" managed :standalone="props.demo" :initial-document="document" :draft-scope="props.demo?demoScope:`cloud:${current?.id}`" :cloud-revision="current?.revision||0" :prefer-cloud="preferCloud" @state="editorState=$event" @conflict="conflict=$event" />
 </div>
</template>
<style scoped>
.presentation-studio{display:grid;gap:20px;min-width:0}.presentation-studio>*{min-width:0}.studio-body>*{min-width:0}.studio-body{display:grid;min-width:0;gap:22px;padding:24px 28px}.eyebrow{font:12px var(--ds-font-mono);letter-spacing:.14em;color:var(--ds-muted)}.studio-intro h2{font-size:clamp(28px,3vw,44px);line-height:1.25;letter-spacing:-.03em;margin:16px 0}.studio-intro>p:last-child,.design-heading p,.hint{color:var(--ds-muted);font-size:13px;line-height:1.8}.composer{display:grid;gap:24px}.composer label{display:grid;gap:12px}textarea,input{border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);background:var(--ds-panel);color:var(--ds-ink);font:inherit;padding:12px;box-sizing:border-box}textarea{resize:vertical;width:100%;font-size:14px;line-height:1.8}.style-cards,.design-options{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:18px}.style-cards{margin-top:14px}.style-cards button,.design-options button,.document-list button{text-align:left;padding:0;border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);background:var(--ds-panel);color:var(--ds-ink);overflow:hidden;cursor:pointer}.style-cards button.selected,.design-options button.selected{border-color:var(--ds-accent);box-shadow:var(--ds-shadow-accent-outline)}button:focus-visible{outline:2px solid var(--ds-accent);outline-offset:3px}.style-cards img{width:100%;display:block;aspect-ratio:16/9;object-fit:cover}.style-cards strong,.style-cards span{display:block;margin:12px 16px}.style-cards span,.design-options span{font-size:12px;line-height:1.7;color:var(--ds-muted)}.design-options button{padding:0;display:block;min-width:0}.conversation-import,.generate-row,.cloud-toolbar,.revision-tools,.rewrite-tools,.active-task,.resume-request{display:flex;align-items:center;gap:12px;flex-wrap:wrap}.generate-row span,.cloud-toolbar>span,.revision-tools>span{font-size:12px;color:var(--ds-muted)}.design-heading,.library-heading{display:flex;justify-content:space-between;align-items:center;gap:20px}.design-heading h2{font-size:26px;margin:8px 0}.design-heading p{margin:8px 0}.cloud-library,.task-history{border-top:1px solid var(--ds-line);padding-top:16px}.document-list{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:16px}.document-list button{padding:22px;display:grid;gap:12px}.document-list svg{color:var(--ds-accent)}.document-list span{color:var(--ds-muted);font-size:12px}.task-history>div{display:flex;align-items:center;gap:15px;padding:10px 0;border-top:1px solid var(--ds-line);font-size:12px;color:var(--ds-muted)}.task-history>div>button{margin-left:auto}.studio-error,.studio-notice,.resume-request,.active-task,.proposal{margin:0;padding:14px 18px;border-radius:var(--ds-radius-control);font-size:13px;line-height:1.8}.studio-error{background:var(--ds-danger-soft);color:var(--ds-danger)}.studio-notice,.resume-request,.active-task{background:var(--ds-panel-muted);color:var(--ds-muted)}.proposal{border:1px solid var(--ds-accent);background:var(--ds-accent-soft)}.proposal .before{color:var(--ds-muted);text-decoration:line-through}.rewrite-tools input{flex:1;min-width:200px;font-size:13px}.cloud-toolbar>input{flex:1;min-width:240px;font-weight:700}.studio-body details{font-size:13px;line-height:1.8}h3{font-size:17px}@media(max-width:800px){.style-cards,.design-options,.document-list{grid-template-columns:1fr}.design-heading{align-items:flex-start;flex-direction:column}.studio-body{padding:18px}.task-history>div{flex-wrap:wrap}}

.direction-caption{padding:14px 16px;display:grid;gap:6px}.direction-caption strong{font-size:14px}.conversation-details{color:var(--ds-muted)}.conversation-details summary{cursor:pointer;font-size:12px}.conversation-import{margin-top:12px}.conversation-import input{font-size:12px;padding:8px}.design-stage{display:grid;grid-template-columns:156px minmax(0,1fr);gap:22px;align-items:start}.page-filmstrip{display:flex;flex-direction:column;gap:14px;max-height:680px;overflow:auto;padding:3px 8px 10px 3px;scrollbar-width:thin}.page-filmstrip button{padding:4px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);background:var(--ds-panel);text-align:left;cursor:pointer;min-width:0;color:var(--ds-muted)}.page-filmstrip button.active{border-color:var(--ds-accent);box-shadow:var(--ds-shadow-accent-outline);color:var(--ds-ink)}.page-filmstrip button>span{display:flex;gap:8px;font-size:11px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;padding:8px 3px 2px}.page-filmstrip b{font-family:var(--ds-font-mono);font-weight:500;color:var(--ds-accent)}.page-stage{min-width:0;display:grid;gap:12px}.page-tools{display:flex;align-items:center;gap:16px;min-width:0;font-size:12px;color:var(--ds-muted)}.page-tools label{display:flex;align-items:center;gap:8px;margin-left:auto}.page-tools :deep(select){min-width:124px}.page-counter{font-family:var(--ds-font-mono);white-space:nowrap}.page-caption{display:flex;gap:16px;margin:0;font-size:12px;color:var(--ds-ink);line-height:1.7}.page-caption span{color:var(--ds-muted)}.local-draft-resume{display:flex;align-items:center;gap:12px;font-size:12px;color:var(--ds-muted)}.art-fallback{display:flex;align-items:center;gap:12px;font-size:12px;color:var(--ds-muted)}
@media(max-width:1100px){.design-stage{grid-template-columns:minmax(0,1fr)}.page-filmstrip{flex-direction:row;max-height:none;gap:12px;padding:3px 3px 10px}.page-filmstrip button{flex:0 0 132px}.design-options{gap:12px}.direction-caption{padding:10px 12px}.direction-caption>span{display:none}}
@media(max-width:800px){.design-options{grid-template-columns:repeat(3,minmax(0,1fr))}.design-heading h2{font-size:21px}.page-tools{gap:8px}.page-tools label{gap:5px}.page-caption span{display:none}.direction-caption strong{font-size:12px}.page-filmstrip button{flex-basis:116px}}
</style>
