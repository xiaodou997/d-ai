<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount } from "vue";
import { Presentation, Sparkles } from "lucide-vue-next";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsInput, DsSelect, DsTag } from "@/shared/ui";
import { runtimeChatApi, streamRuntimeChatMessage } from "@/api/aiCustomer";
import type { ChatModel } from "@/api/types/aiCustomer";
import { useWorkspaceContext } from "../workbench/useWorkspaceContext";
import { EditorBridge } from "./bridge";
import { readDraft, saveDraft } from "./drafts";
import { applyStyle, presentationStyles } from "./styles";
import { parseOutline, parseRewrite, parseImportedAI } from "./ai";
import { createSample, parseDocument, plainText, textElements, applyTextChanges, MAX_DOCUMENT_BYTES, type PresentationDocument, type EditorState, type TextChange } from "./document";

const props = defineProps<{ standalone?: boolean; managed?: boolean; cloudRevision?: number; preferCloud?: boolean; initialOutline?: string; initialDocument?: PresentationDocument; draftScope?: string; visualDirection?: string }>();
const emit = defineEmits<{ state: [state: EditorState]; conflict: [conflict: boolean] }>();
const { identity: accountIdentity } = useWorkspaceContext();
const identity = computed(() => props.standalone ? "local-presentation-validation" + (props.draftScope ? ":" + props.draftScope : "") : accountIdentity.value + (props.draftScope ? ":" + props.draftScope : ""));
const frame = ref<HTMLIFrameElement>(), state = ref<EditorState>(), channel = ref(crypto.randomUUID());
const error = ref(""), notice = ref(""), saving = ref("正在读取草稿"), ready = ref(false), actionBusy = ref(false);
const selected = ref(""), editText = ref(""), styleId = ref("business"), topic = ref("介绍蓝喵如何帮助用户制作可编辑的演示文稿");
const instruction = ref("表达更简洁，保留核心意思"), models = ref<ChatModel[]>([]), modelKey = ref(""), modelError = ref("");
const aiBusy = ref(false), suggestion = ref<{ revision: number; changes: TextChange[] }>(), aiOutput = ref("");
const elements = computed(() => state.value ? textElements(state.value.document, state.value.slideIndex) : []);
const currentElement = computed(() => elements.value.find(el => el.id === selected.value));
const disabled = computed(() => !ready.value || actionBusy.value || !!state.value?.preview);
const modelOptions = computed(() => models.value.map(m => ({ value: m.group_id + "|" + m.model_code, label: m.model_code + (m.group_name ? " · " + m.group_name : "") })));
const frameSrc = computed(() => "/presentation-editor/index.html#" + channel.value);
let bridge: EditorBridge | undefined, epoch = 0, draftVersion = 0, savedJSON = "", dirty = false, persisting = false, blocked = false;
let saveTimer: ReturnType<typeof setTimeout>, abort: AbortController | undefined;
let saveTask: Promise<void> | undefined;

function update(next: EditorState) {
  state.value = next;
  emit("state", next);
  if (!ready.value || next.preview) return;
  const content = JSON.stringify(next.document);
  if (savedJSON === content) {
    if (dirty && !persisting && !blocked) { clearTimeout(saveTimer); saveTimer = setTimeout(() => void persist(), 400); }
    return;
  }
  savedJSON = content; dirty = true; saving.value = "有未保存修改";
  clearTimeout(saveTimer); saveTimer = setTimeout(() => void persist(), 400);
}
function persist(): Promise<void> {
  if (saveTask) return saveTask;
  const task = persistNow(); saveTask = task;
  void task.finally(() => { if (saveTask === task) saveTask = undefined; });
  return task;
}
async function persistNow() {
  if (persisting || blocked || !dirty || !state.value || state.value.preview) return;
  const current = epoch, who = identity.value;
  persisting = true;
  try {
    while (dirty && current === epoch && !state.value?.preview) {
      dirty = false; saving.value = "保存中";
      const nextVersion = await saveDraft(who, state.value!.document, draftVersion, props.cloudRevision);
      if (current !== epoch) return;
      draftVersion = nextVersion;
      saving.value = "已保存到当前浏览器";
    }
  } catch (e) {
    if (current === epoch) { dirty = true; blocked = true; saving.value = "自动保存已暂停"; error.value = message(e); if(props.managed) emit("conflict",true); }
  } finally { if (current === epoch) persisting = false; }
}
async function flushDraft() {
  clearTimeout(saveTimer);
  if (ready.value && bridge) await bridge.request(state.value?.preview ? "cancelPreview" : "state");
  await persist();
  if (dirty && blocked) throw new Error("草稿尚未保存，请先下载工程备份后再离开。");
}
async function getSnapshot(allowUnsaved = false) { if(!allowUnsaved) await flushDraft(); if(!bridge || !ready.value) throw new Error("编辑器尚未就绪"); return bridge.request("state"); }
async function replaceDocument(document: PresentationDocument, revision?: number) {
  if(!bridge || !ready.value) throw new Error("编辑器尚未就绪");
  const base = await bridge.request("state");
  if(revision!==undefined && revision!==base.revision) throw new Error("文稿已变化，请重新生成建议。");
  return bridge.request("replace",{revision:base.revision,document:parseDocument(document)});
}
async function target() { const base=await getSnapshot(); const el=base.document.slides[base.slideIndex]?.elements.find(e=>e.id===selected.value);if(!el || el.type!=="text" || el.lock) throw new Error("请选择未锁定的文字元素"); return {base,slideId:base.document.slides[base.slideIndex].id,elementId:el.id,before:plainText(el.content)}; }
defineExpose({ flushDraft, getSnapshot, replaceDocument, target });
watch(()=>props.cloudRevision,()=>{if(ready.value){dirty=true;void persist();}});
async function initialize() {
  const current = ++epoch;
  bridge?.dispose(); abort?.abort(); clearTimeout(saveTimer);
  ready.value = false; actionBusy.value = false; aiBusy.value = false; state.value = undefined; suggestion.value = undefined;
  dirty = false; blocked = false; persisting = false; saveTask = undefined; draftVersion = 0; error.value = ""; saving.value = "正在读取草稿";
  bridge = new EditorBridge(frame.value!.contentWindow!, channel.value, update);
  let doc = props.initialDocument ? parseDocument(props.initialDocument) : createSample();
  if (props.standalone && props.initialOutline) doc = applyTextChanges(doc, parseImportedAI(props.initialOutline, doc));
  try {
    const saved = await readDraft(identity.value);
    if (current !== epoch) return;
    if (saved) {
      draftVersion = saved.version;
      if(!props.preferCloud) {
        if(props.managed && (saved.cloudRevision||0)!==(props.cloudRevision||0) && JSON.stringify(saved.document)!==JSON.stringify(doc)) {
          emit("conflict",true);error.value="本机草稿基于较早的云端版本，已保留本机修改。可另存副本，或打开最新云端版本。";
        }
        doc = saved.document;
      }
    }
  } catch (e) { if (current !== epoch) return; blocked = true; error.value = message(e); }
  try {
    const loaded = await bridge.request("load", { document: doc });
    if (current !== epoch) return;
    savedJSON = JSON.stringify(loaded.document); ready.value = true;
    saving.value = blocked ? "自动保存不可用，请下载工程" : draftVersion ? "已恢复浏览器草稿" : `${loaded.document.slides.length} 页样稿已载入`;
  } catch (e) { if (current === epoch) error.value = message(e); }
}
watch(identity, () => {
  epoch++; abort?.abort(); bridge?.dispose(); clearTimeout(saveTimer);
  ready.value = false; state.value = undefined; suggestion.value = undefined; aiOutput.value = "";
  models.value = []; modelKey.value = ""; modelError.value = "";
  selected.value = ""; editText.value = ""; channel.value = crypto.randomUUID(); aiBusy.value = false; actionBusy.value = false;
});
watch(() => [state.value?.slideIndex, state.value?.selectedIds.join(",")], () => {
  selected.value = elements.value.find(e => state.value?.selectedIds.includes(e.id))?.id || elements.value.find(e => e.textType === "title")?.id || elements.value[0]?.id || "";
});
watch([currentElement, () => state.value?.revision], () => { editText.value = currentElement.value ? plainText(currentElement.value.content) : ""; });
async function chooseElement() {
  if (state.value && selected.value) await perform(() => bridge!.request("select", {
    slideId: state.value!.document.slides[state.value!.slideIndex].id, elementId: selected.value
  }));
}
function message(e: unknown) { return e instanceof Error ? e.message : "操作失败，请重试。"; }
async function perform(fn: () => Promise<unknown>) {
  if (actionBusy.value) return;
  const current = epoch; actionBusy.value = true; error.value = ""; notice.value = "";
  try { await fn(); } catch (e) { if (current === epoch) error.value = message(e); }
  finally { if (current === epoch) actionBusy.value = false; }
}
async function command(name: string) { await perform(() => bridge!.request(name)); }
async function replaceText() {
  if (!state.value || !currentElement.value) return;
  const editor = bridge!, text = editText.value, elementId = selected.value;
  await perform(async () => {
    const base = await editor.request("state");
    const doc = applyTextChanges(base.document, [{ slideId: base.document.slides[base.slideIndex].id, elementId, text }]);
    await editor.request("replace", { revision: base.revision, document: doc });
  });
}
async function previewStyle() {
  const editor = bridge!;
  await perform(async () => {
    const base = await editor.request("state");
    await editor.request("preview", { revision: base.revision, document: applyStyle(base.document, styleId.value) });
  });
}
function downloadProject() {
  const editor = bridge!, current = epoch;
  void perform(async () => {
    const base = await editor.request("state"), doc = parseDocument(base.document);
    if (current !== epoch) return;
    const url = URL.createObjectURL(new Blob([JSON.stringify(doc, null, 2)], { type: "application/json" }));
    const a = document.createElement("a"); a.href = url; a.download = doc.title.replace(/[\\/]/g, "-") + ".dai-presentation.json"; a.click();
    setTimeout(() => URL.revokeObjectURL(url), 30000);
  });
}
async function importProject(event: Event) {
  const input = event.target as HTMLInputElement, file = input.files?.[0]; input.value = "";
  if (!file) return;
  const editor = bridge!, current = epoch;
  await perform(async () => {
    if (file.size > MAX_DOCUMENT_BYTES) throw new Error("工程文件超过 8 MiB 限制。");
    const doc = parseDocument(JSON.parse(await file.text()));
    if (current !== epoch) return;
    const base = await editor.request("state");
    await editor.request("replace", { revision: base.revision, document: doc });
    notice.value = "工程已载入，可以撤销本次替换。";
  });
}
async function importAI(event: Event) {
  const input = event.target as HTMLInputElement, file = input.files?.[0]; input.value = "";
  if (!file) return;
  const editor = bridge!, current = epoch;
  await perform(async () => {
    if (file.size > 120000) throw new Error("AI 内容文件过大。");
    const raw = await file.text();
    if (current !== epoch) return;
    const base = await editor.request("state"), changes = parseImportedAI(raw, base.document);
    if (current !== epoch) return;
    suggestion.value = { revision: base.revision, changes };
    aiOutput.value = ""; notice.value = "已导入当前对话生成的内容，请预览后应用。此操作没有调用项目模型。";
  });
}
async function loadModels() {
  const current = epoch; modelError.value = "";
  try {
    const values = await runtimeChatApi.listModels();
    if (current !== epoch) return;
    models.value = values.filter(m => m.status === "active" && m.supports_stream && !!m.group_id);
    modelKey.value = modelOptions.value[0]?.value || "";
  } catch (e) { if (current === epoch) modelError.value = message(e); }
}
async function generate(mode: "outline" | "rewrite") {
  const model = models.value.find(m => m.group_id + "|" + m.model_code === modelKey.value);
  if (!model || aiBusy.value || disabled.value) return;
  const current = epoch; abort = new AbortController(); const signal = abort.signal;
  aiBusy.value = true; error.value = ""; aiOutput.value = ""; suggestion.value = undefined;
  try {
    const base = await bridge!.request("state");
    const target = base.document.slides[base.slideIndex].elements.find(e => e.id === selected.value && e.type === "text");
    if (mode === "rewrite" && (!target || target.type !== "text" || target.lock)) throw new Error("请先选择未锁定的文字元素。");
    if (mode === "outline" && base.document.slides.length !== 5) throw new Error("验证版内容生成需要五页文稿。");
    const prompt = mode === "outline"
      ? '为主题生成五页演示文稿内容，仅返回 JSON {"slides":[{"title":"标题","body":"正文"}]}。恰好五页，每页标题不超过40字、正文不超过260字，不要 Markdown 代码块。主题：' + topic.value
      : '只改写下方文字，返回 JSON {"text":"修改后的文字"}，不超过1000字，不要 Markdown 代码块。要求：' + instruction.value + "\n原文：" + plainText(target!.type === "text" ? target!.content : "");
    const session = await runtimeChatApi.createSession({ model_code: model.model_code, group_id: model.group_id, title: "演示文稿 · " + (mode === "outline" ? "五页内容" : "局部改写") });
    if (current !== epoch || signal.aborted) return;
    let output = "";
    await streamRuntimeChatMessage({
      sessionId: session.id, model: model.model_code, messages: [{ role: "user", content: prompt }], signal,
      onEvent(type) { if (type === "error") throw new Error("模型调用失败，请查看对话或用量记录。"); },
      onDelta(delta) {
        if (current !== epoch) return;
        output += delta;
        if (output.length > 30000) { abort?.abort(); throw new Error("模型返回内容过长。"); }
        aiOutput.value = output;
      }
    });
    if (current !== epoch || signal.aborted) return;
    const changes = mode === "outline" ? parseOutline(output, base.document) : parseRewrite(output, { slideId: base.document.slides[base.slideIndex].id, elementId: target!.id });
    applyTextChanges(base.document, changes);
    suggestion.value = { revision: base.revision, changes };
    notice.value = "修改建议已生成。应用前可预览，费用以用量记录为准。";
  } catch (e) {
    if (current === epoch) error.value = signal.aborted ? "生成已停止，已发生的调用仍按实际用量计费。" : message(e) + " 本次请求不会自动重发。";
  } finally { if (current === epoch) aiBusy.value = false; }
}
async function applySuggestion() {
  const editor = bridge!;
  await perform(async () => {
    const proposal = suggestion.value!, base = await editor.request("state");
    if (base.revision !== proposal.revision) throw new Error("生成期间文稿已变化，请重新生成建议。原有内容已保留。");
    await editor.request("replace", { revision: proposal.revision, document: applyTextChanges(base.document, proposal.changes) });
    suggestion.value = undefined; notice.value = "AI 修改已应用，可一次撤销。";
  });
}
watch(ready, value => { if (value && !props.standalone && !props.managed) void loadModels(); });
onBeforeUnmount(() => { epoch++; abort?.abort(); bridge?.dispose(); clearTimeout(saveTimer); });
</script>

<template>
  <PortalPagePanel :icon="Presentation" :breadcrumbs="props.standalone ? [{label:props.visualDirection || '演示文稿验证'}] : [{label:'工作台',to:'/customer/workbench'},{label:props.managed?'编辑演示文稿':'演示文稿验证'}]" :description="`${state?.document.slides.length || props.initialDocument?.slides.length || 5} 页样稿 · 当前浏览器草稿`">
    <template #actions><DsTag>{{props.managed ? "可编辑文稿" : "验证版"}}</DsTag><span class="save-status" role="status">{{saving}}</span></template>
    <div class="presentation-workspace">
      <div class="presentation-actions">
        <DsButton :disabled="disabled || !state?.canUndo" @click="command('undo')">撤销</DsButton>
        <DsButton :disabled="disabled || !state?.canRedo" @click="command('redo')">重做</DsButton>
        <DsButton :disabled="disabled" @click="command('present')">放映</DsButton>
        <DsButton :disabled="disabled" @click="downloadProject">下载工程</DsButton>
        <label class="import-label">{{props.managed?"替换当前文稿":"打开工程"}}<input type="file" accept=".json" aria-label="打开演示文稿工程" :disabled="disabled" @change="importProject" /></label>
        <DsButton variant="primary" :disabled="disabled" @click="command('export')">导出 PPTX</DsButton>
      </div>
      <p v-if="error" class="feedback error" role="alert">{{error}}</p>
      <p v-if="notice" class="feedback" role="status">{{notice}}</p>
      <div v-if="state?.preview" class="style-preview" role="status"><span>正在预览风格，尚未保存。</span><DsButton :disabled="actionBusy" variant="primary" @click="command('commitPreview')">保留此风格</DsButton><DsButton :disabled="actionBusy" @click="command('cancelPreview')">取消预览</DsButton></div>
      <div class="presentation-layout">
        <div class="editor-container">
          <iframe :key="channel" ref="frame" :src="frameSrc" title="幻灯片编辑器" sandbox="allow-scripts allow-same-origin allow-downloads" @load="initialize" />
          <div v-if="!ready" class="editor-loading">正在载入编辑器…</div>
        </div>
        <aside class="presentation-tools" aria-label="文稿与 AI 操作">
          <section v-if="props.visualDirection"><h2>{{props.visualDirection}}</h2><p>当前为独立的三页视觉样稿。可在画布中调整文字、图形和排版，修改将保存在本方向的草稿中。</p><p>返回样稿页可比较其他视觉方向。</p></section>
          <section v-else-if="!props.managed"><h2>参考风格</h2><p>用当前内容预览两种风格，再决定是否应用。</p>
            <DsSelect v-model="styleId" aria-label="选择风格" :options="presentationStyles.map(s=>({value:s.id,label:s.name}))" :disabled="!ready || actionBusy" />
            <DsButton :disabled="!ready || actionBusy" @click="previewStyle">预览风格</DsButton>
          </section>
          <section><h2>当前页文字</h2><p>第 {{(state?.slideIndex||0)+1}} / {{state?.document.slides.length||5}} 页 · 也可直接在画布中双击文字</p>
            <DsSelect v-model="selected" aria-label="选择文字元素" :disabled="disabled" :options="elements.map(e=>({value:e.id,label:e.name || plainText(e.content).slice(0,20)}))" @update:model-value="chooseElement" />
            <textarea v-model="editText" aria-label="元素文字" rows="4" maxlength="1000" :disabled="disabled || !currentElement" />
            <DsButton :disabled="disabled || !currentElement || !editText.trim()" @click="replaceText">更新文字</DsButton>
          </section>
          <section v-if="!props.managed"><h2><Sparkles :size="16" /> AI 内容</h2>
            <p>可导入当前对话生成的内容或修改建议，先预览再应用。</p>
            <input type="file" accept=".json" aria-label="导入 AI 内容或修改建议" :disabled="disabled || aiBusy" @change="importAI" />
            <details v-if="!props.standalone"><summary>连接项目 AI（可选）</summary>
            <p>使用当前账号的模型，生成和改写按实际用量计费。结果先预览，再应用。</p>
            <p v-if="modelError" class="error">{{modelError}}</p>
            <DsButton v-if="!models.length" :disabled="!ready || aiBusy" @click="loadModels">重新读取可用模型</DsButton>
            <DsSelect v-model="modelKey" aria-label="AI 模型" :options="modelOptions" :disabled="aiBusy || !ready" />
            <label>演示主题<DsInput v-model="topic" maxlength="2000" :disabled="aiBusy" /></label>
            <DsButton :disabled="disabled || aiBusy || !modelKey || !topic.trim()" @click="generate('outline')">生成五页内容</DsButton>
            <label>改写要求<DsInput v-model="instruction" maxlength="2000" :disabled="aiBusy" /></label>
            <DsButton :disabled="disabled || aiBusy || !modelKey || !currentElement || !instruction.trim()" @click="generate('rewrite')">AI 改写选中文字</DsButton>
            <DsButton v-if="aiBusy" @click="abort?.abort()">停止生成</DsButton>
            </details>
            <div v-if="suggestion" class="suggestion"><strong>修改预览</strong><p v-for="c in suggestion.changes" :key="c.elementId">{{c.text}}</p><DsButton variant="primary" :disabled="disabled || aiBusy" @click="applySuggestion">应用 AI 修改</DsButton></div>
            <details v-else-if="aiOutput"><summary>{{aiBusy?'正在生成…':'模型返回内容'}}</summary><pre>{{aiOutput}}</pre></details>
          </section>
        </aside>
      </div>
      <p class="presentation-footnote">验证版支持文字、嵌入图片与基础形状，最多 30 页、工程不超过 8 MiB。{{props.managed ? "浏览器自动保存草稿；点击上方保存到云端，可在其他浏览器继续编辑。" : "草稿保存在当前浏览器，可下载工程备份。"}}编辑器基于 <a href="https://github.com/pipipi-pikachu/PPTist" target="_blank" rel="noopener noreferrer">PPTist</a> · <a href="/presentation-editor/LICENSE.txt" target="_blank" rel="noopener noreferrer">AGPL-3.0</a>。</p>
    </div>
  </PortalPagePanel>
</template>

<style scoped>
.presentation-tools input[type=file]{max-width:100%;font-size:12px}.presentation-tools details>*{margin-top:8px}
.presentation-workspace{padding:16px;display:grid;gap:12px}.presentation-actions{display:flex;align-items:center;gap:8px;flex-wrap:wrap}.save-status,.presentation-footnote{color:var(--ds-muted);font-size:12px}.presentation-layout{display:grid;grid-template-columns:minmax(0,1fr) 260px;gap:16px;min-width:0}.editor-container{position:relative;min-width:0;height:680px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-panel);overflow:hidden;background:var(--ds-panel)}iframe{width:100%;height:100%;border:0}.editor-loading{position:absolute;inset:0;display:grid;place-items:center;background:var(--ds-panel);color:var(--ds-muted)}.presentation-tools{height:680px;overflow:auto;display:flex;flex-direction:column;gap:16px}.presentation-tools section{display:grid;grid-template-columns:minmax(0,1fr);min-width:0;gap:10px;padding:14px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-panel);background:var(--ds-panel)}h2{display:flex;align-items:center;gap:6px;font-size:14px;margin:0}.presentation-tools p,.presentation-tools label{font-size:12px;line-height:1.7;margin:0}.presentation-tools p{color:var(--ds-muted)}.presentation-tools input[type=file]{width:100%;min-width:0;font-size:12px}.presentation-tools label{display:grid;gap:6px}textarea{width:100%;box-sizing:border-box;resize:vertical;padding:10px;font:inherit;font-size:13px;line-height:1.6;color:var(--ds-ink);background:var(--ds-panel);border:1px solid var(--ds-line);border-radius:var(--ds-radius-control)}.import-label{font-size:12px;display:flex;align-items:center;gap:8px}.import-label input{max-width:180px;font-size:12px}.feedback{padding:10px 12px;font-size:13px;margin:0;background:var(--ds-accent-soft);border-radius:var(--ds-radius-control)}.error{color:var(--ds-danger)!important}.style-preview{display:flex;gap:10px;align-items:center;padding:12px;background:var(--ds-accent-soft);font-size:13px;border-radius:var(--ds-radius-control)}.suggestion{display:grid;gap:10px}.suggestion p{white-space:pre-wrap;overflow-wrap:anywhere}.presentation-tools pre{white-space:pre-wrap;overflow-wrap:anywhere;font-size:11px}.presentation-footnote{line-height:1.8;margin:0}.presentation-footnote a{color:var(--ds-accent)}@media(max-width:1100px){.presentation-layout{grid-template-columns:minmax(0,1fr)}.presentation-tools{height:auto;display:grid;grid-template-columns:repeat(3,minmax(0,1fr))}}@media(max-width:700px){.presentation-tools{grid-template-columns:1fr}.editor-container{height:560px}.style-preview{flex-wrap:wrap}}
</style>
