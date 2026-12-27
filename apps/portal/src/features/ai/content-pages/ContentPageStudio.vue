<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { BookOpen, Undo2, Redo2, FileDown, Pencil, Eye, Plus, History, LayoutTemplate } from "lucide-vue-next";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsInput, DsSelect, DsModal, DsTag } from "@/shared/ui";
import ContentInspector from "./ContentInspector.vue";
import { applyProposal, clone, kindNames, MAX_ASSET_BYTES, MAX_PORTABLE_BYTES, newBlock, newID, parseAsset, parseBundle, parsePage, referencedAssets, type Assets, type PageDocument, type PageKind, type Section } from "./model";
import { blobData, copyBundle, ensureSampleAsset, listPages, PageConflict, readActive, readAssets, readPage, savePage, setActive, storeAssets, type SavedVersion, type StoredPage } from "./storage";
import { blankDocument, sampleDocument, samples } from "./samples";
import { renderPage, type ReadingMode } from "./render";
import themes from "./themes.json";
import "./studio.css";

const props = defineProps<{ identity: string; demo?: boolean; initialDraft?: string }>();
const emit = defineEmits<{ openedDraft: [] }>();
const owner = props.identity;
const page = ref<PageDocument>(), assets = ref<Assets>({}), revision = ref(0), versions = ref<SavedVersion[]>([]);
const library = ref<StoredPage[]>([]), libraryVisible = ref(false), editing = ref(false), mobile = ref(false), selected = ref("");
const ready = ref(false), busy = ref(false), saving = ref(false), conflict = ref(false), error = ref(""), notice = ref(""), inspectorDirty = ref(false);
const modal = ref<"new" | "metadata" | "versions" | "ai">(), newTitle = ref(""), newKind = ref<PageKind>("lesson"), notes = ref(""), versionName = ref("");
const metadata = ref<PageDocument>(), proposalText = ref(""), candidate = ref<PageDocument>(), candidateSummary = ref("");
const frame = ref<HTMLIFrameElement>(), undoStack = ref<PageDocument[]>([]), redoStack = ref<PageDocument[]>([]);
const preview = ref<HTMLElement>(), readingMode = ref<ReadingMode>("scroll"), previewPage = ref("page-cover");
const currentSection = computed(() => page.value?.sections.find(s => s.id === selected.value));
const source = computed(() => page.value ? renderPage(page.value, assets.value, { embedded: true }) : "");
const changed = ref(false);
const status = computed(() => conflict.value ? "存在保存冲突" : saving.value ? "正在保存…" : changed.value ? "有未保存修改" : "已保存到当前浏览器");
let savedJSON = "", alive = true, timer: ReturnType<typeof setTimeout> | undefined, queue: Promise<void> = Promise.resolve();

function message(e: unknown) { return e instanceof Error ? e.message : "操作未完成，请重试。"; }
function canNavigate() { if (inspectorDirty.value) { error.value = "章节还有未应用的修改，请先应用或取消。"; return false; } return true; }
function configurePreview() {
  frame.value?.contentWindow?.postMessage({ type: "dai-content-init", mode: readingMode.value, id: previewPage.value }, "*");
}
async function changeReadingMode(mode: ReadingMode) {
  readingMode.value = mode;
  await nextTick();
  frame.value?.contentWindow?.postMessage({ type: "dai-content-mode", mode }, "*");
  if (mode === "slides") { preview.value?.scrollIntoView({ block: "start", behavior: "instant" }); frame.value?.focus(); }
}
function viewerState(event: MessageEvent) {
  if (event.source !== frame.value?.contentWindow || event.data?.type !== "dai-content-view-state" || !page.value) return;
  const { mode, id } = event.data;
  if ((mode !== "scroll" && mode !== "slides") || typeof id !== "string") return;
  if (id !== "page-cover" && id !== "sources" && !page.value.sections.some(s => "section-" + s.id === id)) return;
  readingMode.value = mode; previewPage.value = id;
}
async function run(action: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true; error.value = ""; notice.value = "";
  try { await action(); } catch (e) { if (alive) error.value = message(e); }
  finally { if (alive) busy.value = false; }
}
function commit(next: PageDocument) {
  const valid = parsePage(next);
  if (!page.value || JSON.stringify(valid) === JSON.stringify(page.value)) return;
  undoStack.value = [...undoStack.value.slice(-29), clone(page.value)]; redoStack.value = []; page.value = valid; candidate.value = undefined;
}
function applySection(section: Section) {
  try { const next = clone(page.value!); next.sections = next.sections.map(s => s.id === section.id ? section : s); commit(next); inspectorDirty.value = false; error.value = ""; }
  catch (e) { error.value = message(e); }
}
function history(direction: "undo" | "redo") {
  if (!canNavigate() || !page.value) return;
  const from = direction === "undo" ? undoStack : redoStack, to = direction === "undo" ? redoStack : undoStack;
  const previous = from.value.at(-1); if (!previous) return;
  to.value = [...to.value, clone(page.value)]; from.value = from.value.slice(0, -1); page.value = clone(previous); candidate.value = undefined;
  if (!page.value.sections.some(s => s.id === selected.value)) selected.value = page.value.sections[0].id;
}
async function flush(name?: string): Promise<void> {
  clearTimeout(timer);
  if (!page.value || !ready.value) return;
  const target = clone(page.value);
  queue = queue.catch(() => {}).then(async () => {
    if (conflict.value) throw new PageConflict();
    const json = JSON.stringify(target);
    if (!name && json === savedJSON) return;
    saving.value = true;
    try {
      const result = await savePage(owner, target, revision.value, name);
      if (!alive) return;
      revision.value = result.revision; versions.value = result.versions; savedJSON = json;
      changed.value = JSON.stringify(page.value) !== savedJSON;
    } catch (e) { if (alive) { if (e instanceof PageConflict) conflict.value = true; changed.value = true; error.value = message(e); } throw e; }
    finally { if (alive) saving.value = false; }
  });
  return queue;
}
watch(page, () => {
  if (!ready.value || !page.value) return;
  changed.value = JSON.stringify(page.value) !== savedJSON; clearTimeout(timer);
  if (changed.value && !conflict.value) timer = setTimeout(() => { void flush().catch(() => {}); }, 450);
}, { deep: true });
async function adopt(stored: StoredPage) {
  ready.value = false; clearTimeout(timer); page.value = undefined; assets.value = {}; inspectorDirty.value = false;
  const found = await readAssets(owner, stored.document, ...stored.versions.map(v => v.document));
  if (!props.initialDraft || referencedAssets(stored.document).includes("river-scroll")) {
    try { const sample = await ensureSampleAsset(owner); found[sample.id] = sample; } catch (e) { if (alive) notice.value = message(e); }
  }
  if (!alive) return;
  await setActive(owner, stored.document.id);
  if (!alive) return;
  assets.value = found; revision.value = stored.revision; versions.value = stored.versions; savedJSON = JSON.stringify(stored.document);
  previewPage.value = "page-cover"; page.value = clone(stored.document); selected.value = stored.document.sections[0].id; undoStack.value = []; redoStack.value = [];
  conflict.value = false; changed.value = false; candidate.value = undefined; libraryVisible.value = false;
  await nextTick(); ready.value = true;
}
async function open(id: string) { if (!canNavigate()) return; await run(async () => { await flush(); const stored = await readPage(owner, id); if (!stored) throw new Error("找不到这个本机草稿。"); await adopt(stored); }); }
async function create(kind: PageKind, title?: string) {
  if (!canNavigate()) return;
  await run(async () => {
    await flush();
    const next = title ? blankDocument(title, kind, notes.value) : sampleDocument(kind);
    const stored = await savePage(owner, next, 0); await adopt(stored); editing.value = !!title; modal.value = undefined; newTitle.value = ""; notes.value = "";
  });
}
async function showLibrary() { if (!canNavigate()) return; await run(async () => { await flush(); library.value = await listPages(owner); libraryVisible.value = true; }); }
function selectSection(id: string) {
  if (!canNavigate()) return;
  selected.value = id;
  frame.value?.contentWindow?.postMessage({ type: "dai-content-scroll", id: "section-" + id }, "*");
}
function modifyStructure(action: "up" | "down" | "copy" | "remove" | "add") {
  if (!page.value || !canNavigate()) return;
  const next = clone(page.value), index = next.sections.findIndex(s => s.id === selected.value);
  if (action === "add") { const section: Section = { id: newID(), eyebrow: "新章节", title: "新的章节", intro: "", layout: "stack", sourceIds: [], blocks: [newBlock("text")] }; next.sections.push(section); selected.value = section.id; }
  else if (action === "remove" && next.sections.length > 1) { next.sections.splice(index, 1); selected.value = next.sections[Math.max(0, index - 1)].id; }
  else if (action === "copy") { const section = clone(next.sections[index]); section.id = newID(); section.title += " · 副本"; section.blocks.forEach(b => { b.id = newID(); if ("items" in b) b.items.forEach(i => i.id = newID()); }); next.sections.splice(index + 1, 0, section); selected.value = section.id; }
  else if (action === "up" && index > 0) { const section = next.sections.splice(index, 1)[0]; next.sections.splice(index - 1, 0, section); }
  else if (action === "down" && index < next.sections.length - 1) { const section = next.sections.splice(index, 1)[0]; next.sections.splice(index + 1, 0, section); }
  try { commit(next); } catch (e) { error.value = message(e); }
}
function theme(value: string | number) { if (!page.value || !canNavigate()) return; try { commit({ ...clone(page.value), theme: String(value) as PageDocument["theme"] }); } catch (e) { error.value = message(e); } }
function download(value: string, name: string, type: string) {
  const url = URL.createObjectURL(new Blob([value], { type })), link = document.createElement("a");
  link.href = url; link.download = name; link.click(); setTimeout(() => URL.revokeObjectURL(url), 2000);
}
function bundle() {
  const d = parsePage(page.value), ids = referencedAssets(d);
  if (ids.some(id => !assets.value[id])) throw new Error("文稿缺少图片，请先上传替换后再导出。");
  return parseBundle({ format: "dai.content-page.bundle", version: 1, document: d, assets: ids.map(id => assets.value[id]) });
}
function exportPage(html = false) {
  if (!canNavigate()) return;
  try { const data = bundle(); download(html ? renderPage(data.document, assets.value, { mode: readingMode.value }) : JSON.stringify(data, null, 2), html ? "content-page.html" : "content-page.json", html ? "text/html;charset=utf-8" : "application/json"); error.value = ""; }
  catch (e) { error.value = message(e); }
}
async function importPage(event: Event) {
  const input = event.target as HTMLInputElement, file = input.files?.[0]; input.value = "";
  if (!file || !canNavigate()) return;
  await run(async () => {
    if (file.size > MAX_PORTABLE_BYTES) throw new Error("工程包超过 16 MiB。");
    const data = copyBundle(parseBundle(JSON.parse(await file.text()))); await flush();
    await storeAssets(owner, data.assets);
    await adopt(await savePage(owner, data.document, 0)); notice.value = "已导入为独立副本，原有文稿保持不变。";
  });
}
async function uploadImage(file: File) {
  await run(async () => {
    if (file.size > MAX_ASSET_BYTES) throw new Error("图片超过 4 MiB，请先缩小图片。");
    const asset = parseAsset({ id: newID(), name: file.name, data: await blobData(file) }); await storeAssets(owner, [asset]);
    assets.value = { ...assets.value, [asset.id]: asset }; notice.value = "图片已加入本机素材，可在图片内容块或首图中选择。";
  });
}
function editMetadata() { if (!canNavigate() || !page.value) return; metadata.value = clone(page.value); modal.value = "metadata"; }
function applyMetadata() {
  try { if (!metadata.value) return; commit(metadata.value); modal.value = undefined; error.value = ""; }
  catch (e) { error.value = message(e); }
}
function propose() {
  try { if (!canNavigate() || !page.value) return; const raw = JSON.parse(proposalText.value); const next = applyProposal(page.value, raw); if (referencedAssets(next).some(id => !assets.value[id])) throw new Error("建议引用了未载入的图片。"); candidate.value = next; candidateSummary.value = String(raw.summary); error.value = ""; }
  catch (e) { candidate.value = undefined; error.value = message(e); }
}
function applyCandidate() {
  try { if (!candidate.value || !page.value || !canNavigate()) return; const next = applyProposal(page.value, JSON.parse(proposalText.value)); commit(next); modal.value = undefined; notice.value = "修改建议已应用，可以一次撤销。"; }
  catch (e) { error.value = message(e); }
}
function exportContext() {
  if (!page.value || !canNavigate()) return;
  download(JSON.stringify({ instruction: "只修改指定内容块，保留全部事实和来源。返回 dai.content-page.proposal，包含 documentId、完整 baseDocument、summary，以及 changes 数组；每项填写 sectionId、blockId 和保持原 id 的完整 replacement。不要输出脚本或外部图片地址。", document: page.value }, null, 2), "content-page-ai-context.json", "application/json");
}
async function saveVersion() { if (!canNavigate() || !versionName.value.trim()) return; await run(async () => { await flush(versionName.value.trim()); versionName.value = ""; notice.value = "命名版本已保存在当前浏览器。"; }); }
function restoreVersion(version: SavedVersion) { if (!canNavigate()) return; commit(clone(version.document)); selected.value = page.value!.sections[0].id; modal.value = undefined; notice.value = "版本已恢复到草稿，原命名版本仍保留。"; }
async function resolveConflict(copy = false) {
  if (!page.value || !canNavigate()) return;
  await run(async () => {
    clearTimeout(timer); await queue.catch(() => {});
    if (copy) { const next = clone(page.value!); next.id = newID(); next.title += " · 副本"; await adopt(await savePage(owner, next, 0)); }
    else { const saved = await readPage(owner, page.value!.id); if (!saved) throw new Error("已保存版本不可用，请另存副本。"); await adopt(saved); }
  });
}
function beforeUnload(event: BeforeUnloadEvent) { if (changed.value || inspectorDirty.value) { event.preventDefault(); event.returnValue = ""; } }
onMounted(() => { window.addEventListener("beforeunload", beforeUnload); window.addEventListener("message", viewerState); void run(async () => {
  if (props.initialDraft) {
    const requested = await readPage(owner, props.initialDraft);
    if (!requested) {
      library.value = await listPages(owner);
      libraryVisible.value = true;
      throw new Error("此账号在当前浏览器中没有这份本机内容页。请从资料与成果重新导入。");
    }
    await adopt(requested);
    if (!alive) return;
    editing.value = true;
    emit("openedDraft");
    return;
  }
  const active = await readActive(owner), stored = active ? await readPage(owner, active) : undefined;
  if (stored) await adopt(stored); else await adopt(await savePage(owner, sampleDocument("lesson"), 0));
}); });
onBeforeUnmount(() => { clearTimeout(timer); void flush().catch(() => {}); alive = false; window.removeEventListener("beforeunload", beforeUnload); window.removeEventListener("message", viewerState); });
</script>

<template>
  <PortalPagePanel :icon="BookOpen" :breadcrumbs="[{label:'内容页'}]" description="整理资料，设计一份可阅读的网页">
    <template #actions><DsTag>本机创作预览</DsTag><DsButton v-if="!libraryVisible" :disabled="busy" @click="showLibrary"><LayoutTemplate :size="14" />我的内容页</DsButton><DsButton @click="modal='new'"><Plus :size="14" />新建</DsButton></template>
    <div class="cp-workspace" :class="{ 'cp-editing': editing && !libraryVisible }">
      <div class="cp-scope-note">内容保存在当前账号的此浏览器，可下载工程备份或 HTML 阅读文件。云端同步与网址发布将在后续接入。</div>
      <p v-if="error && !modal" class="cp-error" role="alert">{{ error }}</p>
      <p v-if="notice" class="cp-notice" role="status">{{ notice }}</p>
      <div v-if="conflict" class="cp-conflict"><strong>当前修改未覆盖另一个窗口的保存。</strong><div class="cp-row"><DsButton @click="exportPage()">导出当前修改</DsButton><DsButton @click="resolveConflict(true)">另存副本</DsButton><DsButton @click="resolveConflict()">载入已保存版本</DsButton></div></div>
      <div v-if="libraryVisible" class="cp-library">
        <div class="cp-library-heading"><div><span class="cp-eyebrow">YOUR CONTENT LIBRARY</span><h2>让资料有一个清楚的表达</h2><p>从真实内容出发，组合文字、图片、时间线和讨论。</p></div><DsButton v-if="page" @click="libraryVisible=false">继续当前内容</DsButton></div>
        <h3>从示例开始</h3>
        <div class="cp-sample-grid"><button v-for="sample in samples" :key="sample.kind" :disabled="busy" @click="create(sample.kind)"><span>{{ kindNames[sample.kind] }}</span><strong>{{ sample.title }}</strong><small>{{ sample.sections.length }} 个章节 · 可编辑示例</small></button></div>
        <h3>我的本机草稿</h3>
        <div class="cp-saved-list"><button v-for="saved in library" :key="saved.document.id" :disabled="busy" @click="open(saved.document.id)"><strong>{{ saved.document.title }}</strong><span>{{ kindNames[saved.document.kind] }} · {{ saved.document.sections.length }} 个章节</span><small>{{ new Date(saved.updatedAt).toLocaleString() }}</small></button></div>
        <label class="cp-file">导入内容工程<input type="file" accept=".json" aria-label="导入内容工程" @change="importPage" /></label>
        <p v-if="!demo"><RouterLink class="cp-legacy-link" to="/customer/workbench/presentations">打开历史演示文稿</RouterLink></p>
      </div>
      <template v-else-if="page">
        <div class="cp-document-bar"><div class="cp-document-title"><span>{{ kindNames[page.kind] }} / {{ page.sections.length }} 个章节</span><h2>{{ page.title }}</h2><small role="status">{{ status }}</small></div><div class="cp-row wrap"><DsButton :disabled="!undoStack.length || inspectorDirty" aria-label="撤销修改" @click="history('undo')"><Undo2 :size="15" /></DsButton><DsButton :disabled="!redoStack.length || inspectorDirty" aria-label="重做修改" @click="history('redo')"><Redo2 :size="15" /></DsButton><DsButton @click="editMetadata">标题与资料</DsButton><DsButton @click="modal='versions'"><History :size="14" />版本</DsButton><DsButton @click="exportPage(true)"><FileDown :size="14" />下载 HTML</DsButton><DsButton variant="primary" @click="canNavigate() && (editing=!editing)"><Pencil v-if="!editing" :size="14" /><Eye v-else :size="14" />{{ editing?'收起编辑':'编辑内容' }}</DsButton></div></div>
        <div class="cp-design-bar"><div class="cp-theme-picker"><span>视觉风格</span><button v-for="pack in themes" :key="pack.id" :aria-pressed="page.theme===pack.id" :title="pack.description" @click="theme(pack.id)">{{ pack.name }}</button></div><div class="cp-row"><DsButton size="sm" :aria-pressed="mobile" @click="mobile=!mobile">{{ mobile?'恢复宽屏':'手机预览' }}</DsButton><DsButton size="sm" @click="exportPage()">工程备份</DsButton><DsButton size="sm" @click="canNavigate() && (modal='ai')">对话修改</DsButton></div></div>
        <div class="cp-reading-bar"><div role="group" aria-label="展示方式"><button :aria-pressed="readingMode==='scroll'" @click="changeReadingMode('scroll')">滚动阅读</button><button :aria-pressed="readingMode==='slides'" @click="changeReadingMode('slides')">翻页演示</button></div><span>{{ readingMode==='slides'?'按章节翻页 · 支持方向键和全屏':'整篇连续阅读 · 随时切换为演示' }}</span></div>
        <div class="cp-stage">
          <nav v-if="editing" class="cp-outline" aria-label="章节列表"><p>页面结构</p><button v-for="(section,index) in page.sections" :key="section.id" :aria-current="selected===section.id?'true':undefined" @click="selectSection(section.id)"><span>{{ String(index+1).padStart(2,'0') }}</span><strong>{{ section.title }}</strong><small>{{ section.blocks.length }} 个内容块</small></button><DsButton :disabled="page.sections.length>=30" @click="modifyStructure('add')"><Plus :size="14" />增加章节</DsButton><div class="cp-section-actions"><DsButton size="sm" :disabled="selected===page.sections[0].id" @click="modifyStructure('up')">上移章节</DsButton><DsButton size="sm" :disabled="selected===page.sections.at(-1)?.id" @click="modifyStructure('down')">下移章节</DsButton><DsButton size="sm" :disabled="page.sections.length>=30" @click="modifyStructure('copy')">复制章节</DsButton><DsButton size="sm" :disabled="page.sections.length<=1" @click="modifyStructure('remove')">移除章节</DsButton></div></nav>
          <div ref="preview" class="cp-preview" :class="{mobile,presenting:readingMode==='slides'}"><iframe ref="frame" title="内容页实时预览" sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox" allow="fullscreen" referrerpolicy="no-referrer" :srcdoc="source" @load="configurePreview" /><div class="cp-preview-caption"><span>阅读与导出使用同一份内容</span><span>{{ readingMode==='slides'?'章节演示':mobile?'手机宽度':'自适应页面' }}</span></div></div>
          <ContentInspector v-if="editing && currentSection" :key="currentSection.id" :section="currentSection" :sources="page.sources" :assets="Object.values(assets)" @dirty="inspectorDirty=$event" @apply="applySection" @upload="uploadImage" />
        </div>
      </template>
      <p v-else class="cp-loading" role="status">{{ busy?'正在载入内容页…':'本机内容暂不可用，可新建或从工程备份恢复。' }}</p>
    </div>
    <DsModal :open="modal==='new'" title="新建内容页" @close="modal=undefined"><div class="cp-fields"><label>文稿标题<DsInput v-model="newTitle" aria-label="新文稿标题" maxlength="240" /></label><label>用途<DsSelect v-model="newKind" aria-label="内容页用途" :options="Object.entries(kindNames).map(([value,label])=>({value,label}))" /></label><label>已有文字资料<textarea v-model="notes" aria-label="已有文字资料" rows="8" maxlength="16000" placeholder="粘贴需要整理的内容，先建立可编辑草稿。" /></label><p>这里建立手动草稿，不会调用模型或产生模型费用。</p><p v-if="error" class="cp-error" role="alert">{{ error }}</p></div><template #footer><DsButton @click="modal=undefined">取消</DsButton><DsButton :disabled="busy || !newTitle.trim()" variant="primary" @click="create(newKind,newTitle)">建立草稿</DsButton></template></DsModal>
    <DsModal :open="modal==='metadata'" title="标题与资料" @close="modal=undefined"><div v-if="metadata" class="cp-fields"><label>标题<DsInput v-model="metadata.title" aria-label="文稿标题" maxlength="240" /></label><label>副标题<textarea v-model="metadata.subtitle" aria-label="文稿副标题" maxlength="2000" rows="3" /></label><div class="cp-two"><label>栏目<DsInput v-model="metadata.eyebrow" aria-label="文稿栏目" maxlength="120" /></label><label>目标读者<DsInput v-model="metadata.audience" aria-label="目标读者" maxlength="300" /></label></div><label>首图<select v-model="metadata.hero.assetId" aria-label="文稿首图"><option value="">不使用首图</option><option v-for="asset in Object.values(assets)" :key="asset.id" :value="asset.id">{{asset.name}}</option></select></label><label>首图题注<textarea v-model="metadata.hero.caption" aria-label="首图题注" maxlength="1000" rows="3" /></label><h3>资料来源</h3><div v-for="(item,index) in metadata.sources" :key="item.id" class="cp-item-form"><label>来源名称<DsInput v-model="item.label" :aria-label="'来源名称 '+(index+1)" maxlength="240" /></label><label>说明<textarea v-model="item.detail" :aria-label="'来源说明 '+(index+1)" maxlength="2000" rows="3" /></label><label>链接（可选）<DsInput v-model="item.url" :aria-label="'来源链接 '+(index+1)" maxlength="2000" /></label></div><DsButton :disabled="metadata.sources.length>=60" @click="metadata.sources.push({id:newID(),label:'新增资料',detail:''})">添加来源</DsButton><p v-if="error" class="cp-error" role="alert">{{ error }}</p></div><template #footer><DsButton @click="modal=undefined">取消</DsButton><DsButton variant="primary" @click="applyMetadata">应用文稿设置</DsButton></template></DsModal>
    <DsModal :open="modal==='versions'" title="本机版本与备份" @close="modal=undefined"><div class="cp-fields"><label>保存命名版本<DsInput v-model="versionName" aria-label="版本名称" placeholder="例如：课堂讲解初版" maxlength="60" /></label><DsButton :disabled="busy || !versionName.trim() || versions.length>=12" @click="saveVersion">保存版本</DsButton><p>命名版本保留当时的正文、风格和图片引用，最多 12 个。恢复会形成新的草稿。</p><div v-for="version in versions.slice().reverse()" :key="version.id" class="cp-version"><strong>{{ version.name }}</strong><small>{{ new Date(version.createdAt).toLocaleString() }}</small><DsButton size="sm" @click="restoreVersion(version)">恢复此版本</DsButton></div><DsButton @click="exportPage()">下载工程备份</DsButton><label class="cp-file">导入工程为副本<input type="file" accept=".json" aria-label="导入工程备份" @change="importPage" /></label><p v-if="error" class="cp-error" role="alert">{{ error }}</p></div><template #footer><DsButton @click="modal=undefined">关闭</DsButton></template></DsModal>
    <DsModal :open="modal==='ai'" title="通过对话修改内容" @close="modal=undefined"><div class="cp-fields"><p>先导出当前内容交给 AI 对话，说明要修改哪个章节，再将结构化修改建议粘贴回来。这里不会调用项目模型。</p><DsButton @click="exportContext">导出对话上下文</DsButton><label>修改建议 JSON<textarea v-model="proposalText" aria-label="对话修改建议" rows="8" @input="candidate=undefined" /></label><DsButton @click="propose">检查并预览建议</DsButton><p v-if="candidate">{{ candidateSummary }}</p><iframe v-if="candidate" class="cp-candidate" title="修改建议预览" sandbox="allow-scripts" :srcdoc="renderPage(candidate,assets)" /><p v-if="error" class="cp-error" role="alert">{{ error }}</p></div><template #footer><DsButton @click="modal=undefined">取消</DsButton><DsButton variant="primary" :disabled="!candidate" @click="applyCandidate">应用修改建议</DsButton></template></DsModal>
  </PortalPagePanel>
</template>
