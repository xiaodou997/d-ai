<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { Sparkles, Send, Bookmark, Image } from "lucide-vue-next";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsEmpty, DsInput, DsSelect, DsSkeleton, DsTag } from "@/shared/ui";
import { assistantsApi, type CatalogAssistant } from "@/api/workspaceAssistants";
import { workspaceRuntimeApi as api, type WorkspaceSession, type WorkspaceMessage, type AssistantTaskView } from "@/api/workspaceRuntime";
import { assetsApi, type WorkspaceFile, type WorkspaceArtifact } from "@/api/workspaceAssets";
import { workspaceProjectsApi, type WorkspaceProject } from "@/api/workspaceProjects";
import { useWorkspaceContext, useWorkspaceMutation } from "../workbench/useWorkspaceContext";
import { takeDraft, transferDraft } from "../workbench/draftTransfer";
const {role,identity,root}=useWorkspaceContext();const route=useRoute(),router=useRouter();
const actor=computed(()=>role.value==='tenant'?'tenant':'user');
const assistant=ref<CatalogAssistant>(),session=ref<WorkspaceSession>(),messages=ref<WorkspaceMessage[]>([]),view=ref<AssistantTaskView>();
const values=reactive<Record<string,string>>({}),content=ref(''),loading=ref(true),loadError=ref(''),pollError=ref(''),notice=ref(''),availableModels=ref(0),projects=ref<WorkspaceProject[]>([]),projectID=ref('');
const savedArtifacts=ref<Record<string,WorkspaceArtifact>>({}),linkedArtifacts=ref<Set<string>>(new Set());
const files=ref<WorkspaceFile[]>([]),fileIDs=ref<string[]>([]),fileCursor=ref(""),filesLoading=ref(false);
const lastAssistantID=computed(()=>messages.value.filter(m=>m.role==="assistant").at(-1)?.id);
const mutation=useWorkspaceMutation(),saving=useWorkspaceMutation();const {busy,error}=mutation;
const running=computed(()=>!!view.value&&['pending','running'].includes(view.value.task.status));
const taskID=ref('');let epoch=0,controller:AbortController|undefined,timer:ReturnType<typeof setTimeout>|undefined;
const ready=computed(()=>!!session.value||!!assistant.value&&availableModels.value>0);
const label=(status:string)=>({pending:'等待执行',running:'正在回复',succeeded:'已完成',completed:'已完成',failed:'执行失败',canceled:'已取消',cancelled:'已取消'})[status]||status;
async function load(){
 const current=++epoch;clearTimeout(timer);controller?.abort();controller=new AbortController();const signal=controller.signal;
 session.value=undefined;assistant.value=undefined;messages.value=[];view.value=undefined;taskID.value='';projects.value=[];projectID.value='';for(const k in values)delete values[k];mutation.reset();saving.reset();loading.value=true;loadError.value='';pollError.value='';notice.value='';
 savedArtifacts.value={};linkedArtifacts.value=new Set();files.value=[];fileIDs.value=[];fileCursor.value="";filesLoading.value=false;
 content.value=takeDraft(identity.value,'assistant');
 try{
  const sessionID=typeof route.params.sessionId==='string'?route.params.sessionId:typeof route.query.session==='string'?route.query.session:'';
  if(sessionID){const detail=await api.session(actor.value,sessionID,signal);if(current!==epoch)return;if(!detail.session.assistant_bound)throw new Error('此会话不是助手会话，请从普通对话中打开');session.value=detail.session;messages.value=detail.messages||[];}
  else{
   const modelResult=await api.models(actor.value,signal);if(current!==epoch)return;availableModels.value=(modelResult.items||[]).length;
   let after:string|undefined;do{const page=await assistantsApi.catalog(actor.value,after,signal);if(current!==epoch)return;assistant.value=(page.items||[]).find(a=>a.id===route.params.assistantId);after=page.next_cursor||undefined;}while(!assistant.value&&after);
   if(!assistant.value)throw new Error('助手已停用、撤回或不在当前授权范围内');
   const first=assistant.value.inputs?.[0];if(first){values[first.name]=content.value;content.value='请按以上内容完成任务。';}
  }
  if(actor.value==='user'){const page=await workspaceProjectsApi.list('active',undefined,signal);if(current!==epoch)return;projects.value=page.items||[];}
  if(current!==epoch)return;
  projectID.value=typeof route.query.project==='string'&&projects.value.some(p=>p.id===route.query.project)?route.query.project:'';
  taskID.value=typeof route.query.task==='string'?route.query.task:session.value?await api.activeTask(actor.value,session.value.id,signal):'';if(current!==epoch)return;if(session.value&&taskID.value)await poll();
 }catch(e){if(current===epoch&&!signal.aborted)loadError.value=e instanceof Error?e.message:'读取失败';}
 finally{if(current===epoch)loading.value=false;}
}
watch([identity,()=>route.params.assistantId,()=>route.params.sessionId],()=>{void load();},{immediate:true});
async function poll(){
 if(!session.value||!taskID.value)return;const current=epoch;clearTimeout(timer);pollError.value='';
 try{const result=await api.task(session.value.id,taskID.value,controller?.signal);if(current!==epoch)return;view.value=result;
  if(['pending','running'].includes(result.task.status)){timer=setTimeout(()=>void poll(),1000);}
  else {const detail=await api.session(actor.value,session.value.id,controller?.signal);if(current===epoch)messages.value=detail.messages||[];}
 }catch(e){if(current===epoch&&!controller?.signal.aborted){view.value=undefined;pollError.value=e instanceof Error?e.message:'连接中断，请重新读取任务';}}
}
async function loadFiles(more=false){const current=epoch;filesLoading.value=true;try{const page=await assetsApi.files(actor.value,more?fileCursor.value:undefined,controller?.signal);if(current!==epoch)return;const ready=(page.items||[]).filter(f=>f.state==='ready'&&f.content_type.startsWith('text/'));files.value=more?[...files.value,...ready]:ready;fileCursor.value=page.next_cursor||'';}catch(e){if(current===epoch)error.value=e instanceof Error?e.message:'文件读取失败';}finally{if(current===epoch)filesLoading.value=false;}}
async function send(regenerate?:string){
 if(loading.value||busy.value||running.value||pollError.value||!ready.value||(!content.value.trim()&&!regenerate))return;
 const current=epoch,who=identity.value;
 if(!session.value){
  const created=await mutation.run([who,'session',assistant.value?.id,values],()=>api.create(actor.value,{assistant_id:assistant.value!.id,values:{...values},title:assistant.value!.name}));
  if(!created||current!==epoch)return;session.value=created;
  // Keep only the durable session ID in the URL before any paid submission.
  // Refresh can recover accepted work without storing private input locally.
  await router.replace({query:{session:created.id,...(projectID.value?{project:projectID.value}:{})}});
  if(current!==epoch)return;
 }
 const id=session.value!.id;
 if(projectID.value){const p=await mutation.run([who,'project-read',projectID.value],()=>workspaceProjectsApi.get(projectID.value));if(!p||current!==epoch)return;const linked=await mutation.run([who,'link',p.id,p.revision,id],key=>workspaceProjectsApi.link(p,{kind:'thread',resource_id:id},false,key));if(!linked||current!==epoch)return;}
 const body=regenerate?{regenerate_message_id:regenerate,project_id:projectID.value||undefined}:{content:content.value.trim(),project_id:projectID.value||undefined,...(fileIDs.value.length?{file_ids:[...fileIDs.value]}:{})};
 const result=await mutation.run([who,id,body],key=>api.submit(id,body,key));
 if(!result||current!==epoch)return;
 content.value='';fileIDs.value=[];taskID.value=result.id;view.value={task:{id:result.id,status:'pending'}};
 if(route.params.sessionId!==id){await router.replace({path:`${root.value}/sessions/${id}`,query:{task:result.id,...(projectID.value?{project:projectID.value}:{})}});}else{await router.replace({query:{task:result.id,...(projectID.value?{project:projectID.value}:{})}});void poll();}
}
async function cancel(){if(!taskID.value)return;const current=epoch;const result=await mutation.run([identity.value,'cancel',taskID.value],()=>api.cancel(taskID.value));if(result&&current===epoch)void poll();}
async function save(message:WorkspaceMessage){
 const current=epoch;
 const result=savedArtifacts.value[message.id]||await saving.run([identity.value,'save',message.id],key=>assetsApi.save(actor.value,{source_kind:'message',source_id:message.id,output_index:0},key));
 if(!result||current!==epoch)return;
 savedArtifacts.value[message.id]=result;
 notice.value='已保存到资料与成果。保存不会再次调用模型。';
 if(actor.value==='user'&&projectID.value){
  const p=await saving.run([identity.value,'project',projectID.value],()=>workspaceProjectsApi.get(projectID.value));if(!p||current!==epoch)return;
  const linked=await saving.run([identity.value,'saved-link',result.id,p.id,p.revision],key=>workspaceProjectsApi.link(p,{kind:'artifact',resource_id:result.id},false,key));if(current!==epoch)return;
  if(linked){linkedArtifacts.value.add(message.id);notice.value='成果已保存，并加入当前项目。';}else notice.value='成果已保存；处理完成后可重试加入项目，不会重复保存或生成。';
 }
}
function saveLabel(message:WorkspaceMessage){return savedArtifacts.value[message.id]?projectID.value&&!linkedArtifacts.value.has(message.id)?'重试加入项目':'已保存':'保存成果';}

function toImage(text:string){transferDraft(identity.value,'image',text);void router.push(`${root.value}/images`);}
onBeforeUnmount(()=>{epoch++;controller?.abort();clearTimeout(timer);mutation.reset();saving.reset();});
</script>
<template>
 <PortalPagePanel :icon="Sparkles" :breadcrumbs="[{label:'工作台',to:root},{label:'助手',to:`${root}/assistants`},{label:assistant?.name||session?.title||'使用助手'}]" description="一次设置，专注完成眼前的事">
  <div class="assistant-run">
   <DsSkeleton v-if="loading" />
   <DsEmpty v-else-if="loadError" title="暂时无法使用" :description="loadError"><template #action><DsButton @click="load">重试</DsButton><DsButton @click="router.push(`${root}/assistants`)">选择其他助手</DsButton></template></DsEmpty>
   <template v-else>
    <section v-if="!session" class="run-setup"><div><DsTag>{{assistant?.source==='platform'?'官方助手':assistant?.source==='tenant'?'空间助手':'我的助手'}}</DsTag><h1>{{assistant?.name}}</h1><p>{{assistant?.description}}</p><small>版本 {{assistant?.version_number}} · 只使用你有权限访问的模型</small></div>
     <label v-for="field in assistant?.inputs||[]" :key="field.name">{{field.label}}{{field.required?' *':''}}<DsSelect v-if="field.type==='select'" v-model="values[field.name]" :options="(field.options||[]).map(v=>({value:v,label:v}))" /><textarea v-else-if="field.type==='long_text'" v-model="values[field.name]" rows="3" :required="field.required"/><DsInput v-else v-model="values[field.name]" :required="field.required" /></label>
     <p v-if="!availableModels" role="alert">当前没有可用模型，请联系空间管理员配置服务后重试。</p>
    </section>
    <p v-else class="run-meta">{{session.model_code}} · 本会话绑定固定助手版本；新消息会重新检查当前权限。</p>
    <div class="run-messages" aria-live="polite"><article v-for="message in messages.filter(m=>m.role!=='system'&&m.content)" :key="message.id" :class="['run-message',{'is-user':message.role==='user'}]"><strong>{{message.role==='user'?'你':'助手'}}</strong><p>{{message.content}}</p><div v-if="message.role==='assistant'&&message.content" class="run-actions"><DsButton :disabled="saving.busy.value||!!savedArtifacts[message.id]&&(!projectID||linkedArtifacts.has(message.id))" @click="save(message)"><Bookmark :size="14"/>{{saveLabel(message)}}</DsButton><DsButton v-if="message.id===lastAssistantID" :disabled="running||busy||!!pollError" @click="send(message.id)">重新生成</DsButton><DsButton @click="toImage(message.content)"><Image :size="14"/>用于生图</DsButton></div></article>
     <article v-if="running" class="run-message"><strong>助手 · {{label(view!.task.status)}}</strong><p>{{view?.run?.content||'正在准备回复…'}}</p></article>
    </div>
    <p v-if="view?.task.error" role="alert">{{view.task.error.message}}</p>
    <div v-if="view&&!running" class="run-meta">{{label(view.task.status)}}<span v-if="view.run"> · 本次费用 ${{(view.run.caller_charge_micro/1000000).toFixed(6)}}</span></div>
    <p v-if="notice" role="status">{{notice}}</p><p v-if="saving.error.value" role="alert">{{saving.error.value}}。可重试保存，模型不会重新执行。</p>
    <p v-if="pollError" role="alert">{{pollError}}。任务可能仍在执行。<DsButton @click="poll">重新连接原任务</DsButton></p>
    <form class="run-composer" @submit.prevent="send()"><label>这次想让助手做什么？<textarea v-model="content" rows="4" maxlength="12000" :placeholder="assistant?.example_input||'输入你的问题或要求…'" :disabled="running||busy" /></label>
     <details><summary>添加自己的文本资料（可选）</summary><DsButton :disabled="filesLoading||busy||running" @click="loadFiles()">选择 TXT / Markdown</DsButton><div class="run-files"><label v-for="file in files" :key="file.id"><input v-model="fileIDs" type="checkbox" :value="file.id" :disabled="busy||running||(!fileIDs.includes(file.id)&&fileIDs.length>=4)"/>{{file.name}}</label></div><DsButton v-if="fileCursor" :disabled="filesLoading" @click="loadFiles(true)">加载更多文件</DsButton><p>最多 4 份，连同消息合计不超过 12,000 字。发送会将所选文字存入自己的会话；删除原文件不会同时删除会话中的文字。</p></details>
     <DsButton v-if="view?.run&&!running&&['failed','cancelled'].includes(view.task.status)" :disabled="busy||!!pollError" @click="send(view!.run!.assistant_message_id)">重新生成上次回复（按实际用量计费）</DsButton>
     <div class="run-actions"><DsSelect v-if="actor==='user'" v-model="projectID" aria-label="关联项目" :disabled="busy||running||!!session" :options="[{value:'',label:'不关联项目'},...projects.map(p=>({value:p.id,label:p.title}))]"/><DsButton v-if="running" :disabled="busy" @click="cancel">停止生成</DsButton><DsButton v-else type="submit" variant="primary" :disabled="loading||busy||!ready||!content.trim()||!!pollError||(assistant?.inputs||[]).some(f=>f.required&&!values[f.name]?.trim())"><Send :size="15"/>{{busy?'提交中…':'发送'}}</DsButton></div><p>发送后按实际用量计费；停止生成仍可能产生已用部分的费用。图片提示词转入生图页后，可编辑并自行确认生成。</p><p v-if="error" role="alert">{{error}}。可重试本次提交。{{session?'刷新后会先恢复原会话并检查任务。':'请检查输入或当前服务权限。'}}</p>
    </form>
   </template>
  </div>
 </PortalPagePanel>
</template>
<style scoped>
.assistant-run{max-width:900px;margin:0 auto;padding:28px;display:grid;gap:22px}.run-setup{padding:24px;background:var(--ds-panel);border:1px solid var(--ds-line);border-radius:var(--ds-radius-panel);display:grid;gap:18px}.run-setup h1{font-size:24px;margin:12px 0}.run-setup p,.run-meta,.run-composer>p,.run-setup small{color:var(--ds-muted);font-size:13px;line-height:1.7}.assistant-run label{display:grid;gap:8px;font-size:14px}.assistant-run textarea{width:100%;box-sizing:border-box;border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);padding:12px;background:var(--ds-panel);color:var(--ds-ink);font:inherit;resize:vertical}.run-messages{display:grid;gap:18px}.run-message{padding:22px;background:var(--ds-panel);border:1px solid var(--ds-line);border-radius:var(--ds-radius-panel);min-width:0}.run-message.is-user{background:var(--ds-accent-soft)}.run-message p{white-space:pre-wrap;overflow-wrap:anywhere;line-height:1.8;font-size:14px}.run-actions{display:flex;gap:8px;flex-wrap:wrap;align-items:center}.run-files{display:grid;gap:8px;padding:12px 0}.run-files label{display:flex;gap:8px;align-items:center;overflow-wrap:anywhere}.run-composer details{font-size:13px}.run-composer details p{color:var(--ds-muted);line-height:1.7}.run-composer summary{cursor:pointer;margin-bottom:12px}.run-composer{display:grid;gap:14px}.run-composer>p{margin:0}@media(max-width:640px){.assistant-run{padding:16px}.run-message,.run-setup{padding:16px}.run-actions>*{max-width:100%}}
</style>
