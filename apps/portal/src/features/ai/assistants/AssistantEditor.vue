<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from "vue";
import { DsButton, DsDrawer, DsInput, DsSelect } from "@/shared/ui";
import { assistantsApi, type AssistantDefinition, type AssistantDraft, type AssistantVersion, type WorkspaceRole } from "@/api/workspaceAssistants";
import { useWorkspaceMutation } from "../workbench/useWorkspaceContext";
import { emptyAssistant } from "./presets";
const props = defineProps<{ open: boolean; initialAllowCopy?:boolean; role: WorkspaceRole; identity: string; draft?: AssistantDraft; preset?: AssistantDefinition }>();
const emit = defineEmits<{ close: []; saved: [] }>();
const definition = reactive<AssistantDefinition>(emptyAssistant()), current = ref<AssistantDraft>();
const changeNote = ref(""), allowCopy = ref(false), preview = ref(""), versions = ref<AssistantVersion[]>([]), previewValues = reactive<Record<string,string>>({});
const mutation = useWorkspaceMutation(); const { busy, error } = mutation;
let generation = 0;
const versionCursor=ref("");
const fields = computed(() => definition.inputs ?? []);
watch(() => [props.open, props.identity, props.draft, props.preset], () => {
  generation++; mutation.reset(); preview.value = ""; versions.value = []; versionCursor.value=""; changeNote.value = ""; allowCopy.value = props.initialAllowCopy??false;
  for (const k of Object.keys(previewValues)) delete previewValues[k];
  current.value = props.draft;
  Object.assign(definition, JSON.parse(JSON.stringify(props.draft?.definition || props.preset || emptyAssistant())));
}, { immediate: true });
async function save() {
  const epoch = generation;
  const body = JSON.parse(JSON.stringify(definition)) as AssistantDefinition;
  const draft = current.value;
  if (draft && JSON.stringify(body)===JSON.stringify(draft.definition)) return draft;
  const result = await mutation.run([props.identity,"draft",draft?.assistant_id,draft?.revision,body], key => draft ? assistantsApi.update(props.role,draft.assistant_id,body,draft.revision,key) : assistantsApi.create(props.role,body,key));
  if (result && epoch===generation) { current.value=result; emit("saved"); }
  return result && epoch===generation ? result : undefined;
}
async function publish() {
  const draft = await save(); if (!draft) return;
  const epoch=generation, body={allow_copy:allowCopy.value,change_note:changeNote.value};
  const result=await mutation.run([props.identity,"publish",draft.assistant_id,draft.revision,body],key=>assistantsApi.publish(props.role,draft.assistant_id,body,draft.revision,key));
  if(result&&epoch===generation){emit("saved");emit("close");}
}
async function showPreview() {
  const draft=await save();if(!draft)return;const epoch=generation;
  try { const result=await assistantsApi.preview(props.role,draft.assistant_id,{...previewValues});if(epoch===generation)preview.value=result.instructions; }
  catch(e){if(epoch===generation)error.value=e instanceof Error?e.message:"预览失败";}
}
async function history(more=false) {
  if(!current.value)return;const epoch=generation;
  try {const result=await assistantsApi.versions(props.role,current.value.assistant_id,undefined,more?versionCursor.value:undefined);if(epoch===generation){versions.value=more?[...versions.value,...result.items||[]]:result.items||[];versionCursor.value=result.next_cursor||"";}}
  catch(e){if(epoch===generation)error.value=e instanceof Error?e.message:"读取版本失败";}
}
onBeforeUnmount(()=>{generation++;mutation.reset();});
function addField() { definition.inputs=[...fields.value,{name:`field${fields.value.length+1}`,label:"新输入",type:"short_text",required:false}]; }
</script>
<template>
  <DsDrawer :open="open" :title="current ? '编辑助手' : '创建助手'" subtitle="先保存草稿，再发布可使用的固定版本" width="680px" @close="!busy && emit('close')">
    <div class="assistant-editor">
      <label>助手名称<DsInput v-model="definition.name" maxlength="80" :disabled="busy" placeholder="例如：我的写作助手" /></label>
      <label>一句话介绍<DsInput v-model="definition.description" maxlength="500" :disabled="busy" placeholder="说明这个助手能帮忙做什么" /></label>
      <label>分类<DsInput v-model="definition.category" maxlength="40" :disabled="busy" /></label>
      <label>输出方式<DsSelect v-model="definition.output_mode" :disabled="busy" :options="[{value:'chat',label:'文字回复'},{value:'image_prompt',label:'可编辑的生图提示词'}]" /></label>
      <section><h3>用户需要填写什么</h3>
        <div v-for="(field,index) in fields" :key="index" class="assistant-field">
          <label>显示名称<DsInput v-model="field.label" :disabled="busy" /></label><label>变量名<DsInput v-model="field.name" :disabled="busy" placeholder="例如 content" /></label>
          <label>类型<DsSelect v-model="field.type" :disabled="busy" :options="[{value:'short_text',label:'短文本'},{value:'long_text',label:'长文本'},{value:'select',label:'单选'}]" /></label>
          <label v-if="field.type==='select'">选项（每行一个）<textarea :value="(field.options||[]).join('\n')" :disabled="busy" @input="field.options=($event.target as HTMLTextAreaElement).value.split('\n').filter(Boolean)" /></label>
          <label class="inline"><input v-model="field.required" type="checkbox" :disabled="busy" />必填</label><DsButton :disabled="busy" @click="definition.inputs=fields.filter((_,i)=>i!==index)">移除输入</DsButton>
        </div><DsButton :disabled="busy || fields.length>=20" @click="addField">添加输入项</DsButton>
      </section>
      <label>助手指令<textarea v-model="definition.instructions" rows="8" maxlength="16000" :disabled="busy" /></label>
      <p>在指令中使用双花括号引用变量，例如 <code v-pre>{{content}}</code>。不要放入密码或密钥。</p>
      <label>示例输入<textarea v-model="definition.example_input" rows="3" maxlength="4000" :disabled="busy" /></label>
      <details><summary>模型偏好（可选）</summary><label>优先模型<DsInput v-model="definition.model_preference" :disabled="busy" placeholder="留空，自动选择运行者可用的模型" /></label></details>
      <label class="inline"><input v-model="allowCopy" type="checkbox" :disabled="busy" />允许获准使用者复制提示词配置</label>
      <label>版本说明<DsInput v-model="changeNote" maxlength="500" :disabled="busy" /></label>
      <details><summary>配置预览 · 不调用模型、不计费</summary><label v-for="field in fields" :key="field.name">{{ field.label }}<DsInput v-model="previewValues[field.name]" /></label><DsButton :disabled="busy" @click="showPreview">保存草稿并预览</DsButton><pre v-if="preview">{{ preview }}</pre></details>
      <DsButton v-if="current" :disabled="busy" @click="history()">查看历史版本</DsButton>
      <details v-for="version in versions" :key="version.id"><summary>版本 {{version.number}} · {{version.change_note || '未填写说明'}}</summary><pre>{{JSON.stringify(version.definition,null,2)}}</pre></details>
      <DsButton v-if="versionCursor" :disabled="busy" @click="history(true)">加载更多版本</DsButton>
      <p v-if="role==='admin'">官方版本发布后，还需设置授权范围，由租户确认启用。</p>
      <p v-if="error" role="alert">{{error}}。修改冲突时请保留当前内容，关闭后重新载入最新版本。</p>
    </div>
    <template #footer><DsButton :disabled="busy" @click="emit('close')">关闭</DsButton><DsButton :disabled="busy || !definition.name.trim()" @click="save">保存草稿</DsButton><DsButton variant="primary" :disabled="busy || !definition.name.trim()" @click="publish">{{busy?'保存中…':role==='user'?'保存可用版本':'发布版本'}}</DsButton></template>
  </DsDrawer>
</template>
<style scoped>
.assistant-editor {display:grid;gap:18px;padding:22px;}
.assistant-editor label {display:grid;gap:7px;font-size:13px;color:var(--ds-ink);}
.assistant-editor textarea {width:100%;box-sizing:border-box;padding:10px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);background:var(--ds-panel);color:var(--ds-ink);font:inherit;resize:vertical;}
.assistant-editor p {font-size:12px;color:var(--ds-muted);line-height:1.7;margin:0;}
.assistant-editor h3 {font-size:14px;margin:0 0 12px;}
.assistant-field {display:grid;gap:10px;padding:14px;margin-bottom:12px;background:var(--ds-paper);border-radius:var(--ds-radius-panel);}
.assistant-editor label.inline {display:flex;align-items:center;gap:8px;}
.assistant-editor pre {white-space:pre-wrap;overflow-wrap:anywhere;max-height:300px;overflow:auto;font-size:12px;}
.assistant-editor summary {cursor:pointer;font-size:13px;margin-bottom:10px;}
</style>
