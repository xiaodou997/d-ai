<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { Sparkles, Plus, ArrowUpRight, WandSparkles } from "lucide-vue-next";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsEmpty, DsInput, DsModal, DsSelect, DsSkeleton, DsTabs, DsTag } from "@/shared/ui";
import { assistantsApi, type AssistantDefinition, type AssistantDraft, type AssistantSummary, type CatalogAssistant, type OfficialAssistant, type AssistantSubmission } from "@/api/workspaceAssistants";
import { useWorkspaceContext, useWorkspaceMutation } from "../workbench/useWorkspaceContext";
import { takeDraft, transferDraft } from "../workbench/draftTransfer";
import { assistantPresets } from "./presets";
import AssistantEditor from "./AssistantEditor.vue";
const { role, identity, root }=useWorkspaceContext(); const router=useRouter(), route=useRoute();
const handoff = ref(takeDraft(identity.value, "catalog"));
watch(identity, () => { handoff.value = ""; });
async function startAssistant(id:string) {
 const project = role.value==="user" && typeof route.query.project==="string" ? route.query.project : undefined;
 const clear = transferDraft(identity.value, "assistant", handoff.value);
 try {
  if (await router.push({ path: `${root.value}/assistants/${id}/run`, query: { project } })) clear();
 } catch (e) { clear(); throw e; }
}
const tab=ref("catalog"),search=ref(""),source=ref("all"),loading=ref(false),loadError=ref("");
const owned=ref<AssistantSummary[]>([]),catalog=ref<CatalogAssistant[]>([]),official=ref<OfficialAssistant[]>([]),submissions=ref<AssistantSubmission[]>([]),cursor=ref("");
const copyPermission=ref(false);
const editor=ref(false),draft=ref<AssistantDraft>(),preset=ref<AssistantDefinition>();
const confirm=ref<{kind:"submit"|"state"|"review"|"official"|"distribution"|"revoke-version"; id:string; title:string; revision:number; state?:"active"|"disabled"|"archived"; disableOfficial?:boolean; approve?:boolean; item?:OfficialAssistant; submission?:AssistantSubmission; definition?:AssistantDefinition}>();
const note=ref(""),allowCopy=ref(false),tenantIDs=ref(""),audience=ref<"all_tenants"|"selected_tenants">("selected_tenants"),versions=ref<{id:string;number:number}[]>([]),versionID=ref("");
const mutation=useWorkspaceMutation();const {busy,error}=mutation;
let generation=0,controller:AbortController|undefined;
const sourceLabel=(value:string)=>({platform:"官方",tenant:"空间",user:"我的"})[value]||value;
const tabs=computed(()=>role.value==="admin"?[{key:"owned",label:"官方助手"}]:role.value==="tenant"?[{key:"owned",label:"空间助手"},{key:"official",label:"官方启用"},{key:"submissions",label:"模板审核"},{key:"catalog",label:"可用助手"}]:[{key:"catalog",label:"全部助手"},{key:"owned",label:"我的助手"},{key:"submissions",label:"我的提交"}]);
const cards=computed(()=> (tab.value==="catalog"?catalog.value:owned.value).filter(item=>(source.value==="all"||item.source===source.value)&&`${item.name} ${item.description}`.toLowerCase().includes(search.value.trim().toLowerCase())));
async function load(more=false){
 controller?.abort();controller=new AbortController();const signal=controller.signal,epoch=++generation;loading.value=true;loadError.value="";
 try {
  const after=more?cursor.value:undefined;
  if(tab.value==="owned"){const result=await assistantsApi.list(role.value,after,signal);if(epoch===generation){owned.value=more?[...owned.value,...result.items||[]]:result.items||[];cursor.value=result.next_cursor||"";}}
  else if(tab.value==="catalog"&&role.value!=="admin"){const result=await assistantsApi.catalog(role.value,after,signal);if(epoch===generation){catalog.value=more?[...catalog.value,...result.items||[]]:result.items||[];cursor.value=result.next_cursor||"";}}
  else if(tab.value==="official"){const result=await assistantsApi.officials(after,signal);if(epoch===generation){official.value=more?[...official.value,...result.items||[]]:result.items||[];cursor.value=result.next_cursor||"";}}
  else if(role.value!=="admin"){const result=await assistantsApi.submissions(role.value,after,signal);if(epoch===generation){submissions.value=more?[...submissions.value,...result.items||[]]:result.items||[];cursor.value=result.next_cursor||"";}}
 }catch(e){if(!signal.aborted&&epoch===generation)loadError.value=e instanceof Error?e.message:"读取助手失败";}
 finally{if(epoch===generation)loading.value=false;}
}
watch([identity,tab],()=>{owned.value=[];catalog.value=[];official.value=[];submissions.value=[];cursor.value="";source.value="all";editor.value=false;confirm.value=undefined;mutation.reset();void load();},{immediate:true});
watch(role,()=>{tab.value=role.value==="user"?"catalog":"owned";},{immediate:true});
function create(template?:AssistantDefinition){copyPermission.value=false;draft.value=undefined;preset.value=template;editor.value=true;}
async function edit(item:AssistantSummary){const epoch=generation;error.value="";try{const result=await assistantsApi.draft(role.value,item.id);if(epoch===generation){copyPermission.value=item.allow_copy;draft.value=result;preset.value=undefined;editor.value=true;}}catch(e){if(epoch===generation)error.value=e instanceof Error?e.message:"无法读取草稿";}}
async function copy(item:CatalogAssistant|AssistantSummary){const who=identity.value;const result=await mutation.run([who,"copy",item.id],key=>assistantsApi.copy(role.value,item.id,key));if(result&&who===identity.value){copyPermission.value=false;draft.value=result;editor.value=true;await load();editor.value=true;}}
async function submit(item:AssistantSummary){const epoch=generation;try{const result=await assistantsApi.draft(role.value,item.id);if(epoch===generation)confirm.value={kind:"submit",id:item.id,title:"提交固定配置给空间审核",revision:result.revision,definition:result.definition};}catch(e){if(epoch===generation)error.value=e instanceof Error?e.message:"读取待提交内容失败";}}
async function distribution(item:AssistantSummary){const epoch=generation;try{const [d,v]=await Promise.all([assistantsApi.distribution(item.id),assistantsApi.versions("admin",item.id)]);if(epoch!==generation)return;audience.value=d.audience;tenantIDs.value=(d.tenant_ids||[]).join('\n');versions.value=v.items||[];versionID.value="";confirm.value={kind:"distribution",id:item.id,title:"官方助手授权范围",revision:d.revision};}catch(e){if(epoch===generation)error.value=e instanceof Error?e.message:"读取范围失败";}}
async function commit(){
 const c=confirm.value;if(!c)return;const who=identity.value;
 const result=await mutation.run([who,c,note.value,allowCopy.value,tenantIDs.value,audience.value,versionID.value],async key=>{
  switch(c.kind){
   case "submit":return assistantsApi.submit(c.id,c.revision,key);
   case "state":return assistantsApi.state(role.value,c.id,c.state!,c.revision,key);
   case "official": { const enabled=!c.disableOfficial&&(!c.item!.enabled||c.item!.update_available);return assistantsApi.officialSettings(c.item!,enabled,enabled?c.item!.latest_version_id:"",key); }
   case "review":return assistantsApi.review(c.submission!,!!c.approve,note.value,allowCopy.value,key);
   case "revoke-version":return assistantsApi.revokeVersion(c.id,versionID.value,c.revision,key);
   case "distribution":return assistantsApi.setDistribution(c.id,{audience:audience.value,tenant_ids:audience.value==="all_tenants"?[]:tenantIDs.value.split(/[\s,]+/).filter(Boolean)},c.revision,key);
  }
 });
 if(result&&who===identity.value){confirm.value=undefined;await load();}
}
async function withdraw(item:AssistantSubmission){const who=identity.value;const result=await mutation.run([who,"withdraw",item.id,item.revision],key=>assistantsApi.withdraw(item,key));if(result&&who===identity.value)await load();}
onBeforeUnmount(()=>{generation++;controller?.abort();});
</script>
<template>
 <PortalPagePanel :icon="Sparkles" :breadcrumbs="[{label:role==='admin'?'平台管理':role==='tenant'?'空间管理':'工作台',to:role==='user'?root:undefined},{label:role==='admin'?'官方助手':role==='tenant'?'助手管理':'助手'}]" description="把常用提示词变成随时可用的小帮手">
  <template #actions><DsButton variant="primary" @click="create()"><Plus :size="16" />创建助手</DsButton></template>
  <div class="assistant-page">
   <DsTabs v-if="tabs.length > 1" v-model="tab" :tabs="tabs" />
   <p v-if="handoff && tab === 'catalog'" role="status">
    选择助手后将带入工作台草稿，可编辑后再发送。
    <DsButton size="sm" variant="link" @click="handoff = ''">清除草稿</DsButton>
   </p>
   <div class="assistant-toolbar" v-if="tab==='catalog'||tab==='owned'"><DsInput v-model="search" placeholder="搜索当前已加载的助手" aria-label="搜索助手" /><DsSelect v-if="tab==='catalog'" v-model="source" aria-label="助手来源" :options="[{value:'all',label:'全部来源'},{value:'platform',label:'官方'},{value:'tenant',label:'空间'},{value:'user',label:'我的'}]" /></div>
   <p v-if="loadError" role="alert">{{loadError}} <DsButton @click="load()">重试</DsButton></p><p v-if="error&&!confirm" role="alert">{{error}}</p>
   <DsSkeleton v-if="loading&&!cards.length&&!official.length&&!submissions.length" />
   <template v-else-if="tab==='catalog'||tab==='owned'">
    <div v-if="cards.length" class="assistant-grid">
     <article v-for="item in cards" :key="item.id" class="assistant-card">
      <div class="assistant-card__top"><span class="assistant-symbol"><WandSparkles :size="22" /></span><DsTag>{{sourceLabel(item.source)}}</DsTag></div>
      <h2>{{item.name}}</h2><p>{{item.description||'一个为日常任务准备的助手'}}</p>
      <p class="assistant-version" v-if="'version_number' in item">版本 {{item.version_number}}</p><p class="assistant-version" v-else>{{item.state==='archived'?'已归档':item.state==='disabled'?'已停用':!item.version_id?'草稿':item.has_unpublished_changes?'有未发布修改':'已发布'}}</p>
      <div class="assistant-card__actions">
       <DsButton v-if="tab==='catalog'" variant="primary" @click="startAssistant(item.id)">使用助手<ArrowUpRight :size="14" /></DsButton>
       <DsButton v-if="tab==='owned'" @click="edit(item as AssistantSummary)">编辑</DsButton>
       <DsButton v-if="item.can_copy&&item.version_id" :disabled="busy" @click="copy(item)">复制</DsButton>
       <DsButton v-if="tab==='owned'&&role==='user'" :disabled="busy" @click="submit(item as AssistantSummary)">提交给空间</DsButton>
       <DsButton v-if="tab==='owned'&&role==='admin'" @click="distribution(item as AssistantSummary)">授权范围</DsButton>
       <template v-if="tab==='owned'&&'revision' in item"><DsButton :disabled="busy" @click="confirm={kind:'state',id:item.id,title:item.state==='active'?'停用助手':'恢复助手',revision:item.revision,state:item.state==='active'?'disabled':'active'}">{{item.state==='active'?'停用':'恢复'}}</DsButton><DsButton v-if="item.state!=='archived'" :disabled="busy" @click="confirm={kind:'state',id:item.id,title:'归档助手',revision:item.revision,state:'archived'}">归档</DsButton></template>
      </div>
     </article>
    </div>
    <DsEmpty v-else title="还没有符合条件的助手" description="可以先创建自己的助手，或继续使用普通对话。"><template #action><DsButton @click="create()">创建第一个助手</DsButton><DsButton v-if="role!=='admin'" @click="router.push(`${root}/chat`)">普通对话</DsButton></template></DsEmpty>
    <section class="assistant-presets"><h2>从常用模板开始</h2><p>先创建到自己的范围，检查内容后再保存或发布。</p><div><DsButton v-for="item in assistantPresets" :key="item.name" @click="create(item)">{{item.name}}</DsButton></div></section>
   </template>
   <template v-else-if="tab==='official'">
    <p>平台授权后，空间自行决定是否启用。新版本需要明确接受，已有会话继续使用绑定的版本。</p>
    <article v-for="item in official" :key="item.id" class="assistant-row"><div><h2>{{item.name}}</h2><p>{{item.description}}</p><DsTag>{{item.usable?'已启用':item.enabled?'当前版本不可用':'未启用'}}</DsTag><DsTag v-if="item.update_available">有新版本</DsTag></div><DsButton :disabled="busy||(!item.enabled&&(!item.latest_version_id||item.latest_version_revoked))" @click="confirm={kind:'official',id:item.id,title:item.update_available?'接受最新版本':item.enabled?'停用官方助手':'启用官方助手',revision:item.revision,item}">{{item.update_available?'接受更新':item.enabled?'停用':'启用'}}</DsButton><DsButton v-if="item.enabled&&item.update_available" :disabled="busy" @click="confirm={kind:'official',id:item.id,title:'停用官方助手',revision:item.revision,item,disableOfficial:true}">停用</DsButton></article>
    <DsEmpty v-if="!official.length" title="暂无获授权的官方助手" description="平台管理员发布并授权后，这里会出现可启用的助手。" />
   </template>
   <template v-else>
    <article v-for="item in submissions" :key="item.id" class="assistant-row"><div><h2>{{item.definition.name}}</h2><p>{{({pending:'待审核',approved:'已通过',rejected:'已拒绝',withdrawn:'已撤回'})[item.state]||item.state}} · {{item.review_note}}</p><details><summary>查看已提交的配置副本</summary><pre>{{JSON.stringify(item.definition,null,2)}}</pre></details></div><div v-if="item.state==='pending'" class="assistant-card__actions"><template v-if="role==='tenant'"><DsButton @click="note='';allowCopy=false;confirm={kind:'review',id:item.id,title:'通过并创建空间助手',revision:item.revision,submission:item,approve:true}">通过</DsButton><DsButton @click="note='';confirm={kind:'review',id:item.id,title:'拒绝此提交',revision:item.revision,submission:item,approve:false}">拒绝</DsButton></template><DsButton v-else :disabled="busy" @click="withdraw(item)">撤回提交</DsButton></div></article>
    <DsEmpty v-if="!submissions.length" title="暂无模板提交" description="只会显示主动提交的配置副本，私人对话和文件不会随之开放。" />
   </template>
   <DsButton v-if="cursor" :disabled="loading" @click="load(true)">加载更多</DsButton>
  </div>
  <AssistantEditor :open="editor" :role="role" :identity="identity" :draft="draft" :preset="preset" :initial-allow-copy="copyPermission" @close="editor=false" @saved="load()" />
  <DsModal :open="!!confirm" :title="confirm?.title" @close="!busy&&(confirm=undefined)">
   <div class="assistant-confirm">
    <template v-if="confirm?.kind==='submit'"><p>下面的配置副本会提交给空间管理员。私人会话、文件和生成结果不会提交。</p><pre>{{JSON.stringify(confirm.definition,null,2)}}</pre></template>
    <template v-else-if="confirm?.kind==='distribution'"><label>授权范围<DsSelect v-model="audience" :options="[{value:'selected_tenants',label:'指定租户'},{value:'all_tenants',label:'所有租户'}]" /></label><label v-if="audience==='selected_tenants'">租户 ID（每行一个）<textarea v-model="tenantIDs" rows="4" /></label><p>空的指定名单会撤销所有租户的新访问权限。授权不会替租户自动启用。</p><details><summary>撤回存在问题的版本</summary><DsSelect v-model="versionID" aria-label="待撤回版本" :options="versions.map(v=>({value:v.id,label:`版本 ${v.number}`}))" /><DsButton :disabled="!versionID||busy" @click="confirm={...confirm!,kind:'revoke-version',title:'确认撤回所选版本'}">撤回此版本</DsButton></details></template>
    <template v-else-if="confirm?.kind==='review'"><label>审核说明<DsInput v-model="note" maxlength="500" /></label><label v-if="confirm.approve"><input v-model="allowCopy" type="checkbox" />允许使用者复制配置</label><p>通过后创建空间拥有的独立助手，用户私人原版保持原状。</p></template>
    <p v-else>此操作会影响后续使用资格。已有成果和费用记录保留；恢复不会重新开放已经撤销的授权。</p>
    <p v-if="error" role="alert">{{error}}</p>
   </div><template #footer><DsButton :disabled="busy" @click="confirm=undefined">取消</DsButton><DsButton variant="primary" :disabled="busy" @click="commit">{{busy?'处理中…':'确认'}}</DsButton></template>
  </DsModal>
 </PortalPagePanel>
</template>
<style scoped>
.assistant-page{padding:24px;display:grid;gap:24px;min-width:0;}.assistant-toolbar{display:flex;gap:12px;flex-wrap:wrap;}.assistant-toolbar>:first-child{flex:1;min-width:180px;}.assistant-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(250px,1fr));gap:18px;}.assistant-card{padding:22px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-xl);background:var(--ds-panel);display:flex;flex-direction:column;gap:14px;min-width:0;}.assistant-card__top{display:flex;justify-content:space-between;align-items:center;}.assistant-symbol{display:grid;place-items:center;width:44px;height:44px;border-radius:var(--ds-radius-control);background:var(--ds-accent-soft);color:var(--ds-accent);}.assistant-page h2{font-size:16px;margin:0;}.assistant-page p{font-size:13px;line-height:1.7;color:var(--ds-muted);margin:0;}.assistant-card__actions{display:flex;gap:8px;flex-wrap:wrap;margin-top:auto;}.assistant-presets{padding-top:22px;border-top:1px solid var(--ds-line);display:grid;gap:12px;}.assistant-presets>div{display:flex;gap:8px;flex-wrap:wrap;}.assistant-row{display:flex;justify-content:space-between;align-items:flex-start;gap:18px;flex-wrap:wrap;padding:18px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-panel);}.assistant-row>div{min-width:0;}.assistant-page pre,.assistant-confirm pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:320px;overflow:auto;font-size:12px;}.assistant-confirm{padding:20px;display:grid;gap:14px;}.assistant-confirm label{display:grid;gap:8px;font-size:13px;}.assistant-confirm textarea{padding:12px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);background:var(--ds-panel);color:var(--ds-ink);}.assistant-confirm p{color:var(--ds-muted);font-size:13px;line-height:1.7;}@media(max-width:600px){.assistant-page{padding:16px;gap:18px;}.assistant-grid{grid-template-columns:1fr;}}
</style>
