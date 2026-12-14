<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { DsButton, DsInput, DsSelect } from "@/shared/ui";
import { blockNames, clone, newBlock, newID, parseBlock, type Asset, type Block, type Section, type Source } from "./model";
const props = defineProps<{ section: Section; sources: Source[]; assets: Asset[] }>();
const emit = defineEmits<{ apply: [section: Section]; dirty: [dirty: boolean]; upload: [file: File] }>();
const draft = ref(clone(props.section)), error = ref(""), type = ref<Block["type"]>("text");
const dirty = computed(() => JSON.stringify(draft.value) !== JSON.stringify(props.section));
watch(() => props.section, s => { draft.value = clone(s); error.value = ""; }, { immediate: true });
watch(dirty, value => emit("dirty", value));
function cancel() { draft.value = clone(props.section); error.value = ""; }
function add() { const block = newBlock(type.value); if (block.type === "image" && props.assets[0]) block.assetId = props.assets[0].id; draft.value.blocks.push(block); }
function move(index: number, delta: number) { const next = index + delta; if (next < 0 || next >= draft.value.blocks.length) return; const block = draft.value.blocks.splice(index, 1)[0]; draft.value.blocks.splice(next, 0, block); }
function tableColumns(block: Block, value: string) { if (block.type === "table") block.columns = value.split("\t"); }
function tableRows(block: Block, value: string) { if (block.type === "table") block.rows = value.split("\n").map(row => row.split("\t")); }
function addItem(block: Block) { if ("items" in block && block.items.length < 24) block.items.push({ id: newID(), label: "", title: "新条目", text: "" }); }
function apply() {
  try { if (!draft.value.title.trim()) throw new Error("请填写章节标题。"); draft.value.blocks.forEach(parseBlock); emit("apply", clone(draft.value)); error.value = ""; }
  catch (e) { error.value = e instanceof Error ? e.message : "请检查内容。"; }
}
function upload(event: Event) { const input = event.target as HTMLInputElement; const file = input.files?.[0]; input.value = ""; if (file) emit("upload", file); }
function sourceToggle(id: string, checked: boolean) { draft.value.sourceIds = checked ? [...new Set([...draft.value.sourceIds, id])] : draft.value.sourceIds.filter(value => value !== id); }
</script>
<template>
  <aside class="cp-inspector" aria-label="章节编辑">
    <header><span>章节内容</span><strong>{{ section.title }}</strong></header>
    <div class="cp-fields">
      <label>章节引导<DsInput v-model="draft.eyebrow" aria-label="章节引导" maxlength="120" /></label>
      <label>章节标题<DsInput v-model="draft.title" aria-label="章节标题" maxlength="240" /></label>
      <label>引导说明<textarea v-model="draft.intro" aria-label="章节说明" rows="3" maxlength="6000" /></label>
      <label>章节布局<DsSelect v-model="draft.layout" aria-label="章节布局" :options="[{value:'stack',label:'纵向阅读'},{value:'split',label:'双栏对照'}]" /></label>
      <fieldset v-if="sources.length"><legend>引用来源</legend><label v-for="source in sources" :key="source.id" class="cp-checkbox"><input type="checkbox" :checked="draft.sourceIds.includes(source.id)" @change="sourceToggle(source.id, ($event.target as HTMLInputElement).checked)" />{{ source.label }}</label></fieldset>
    </div>
    <details v-for="(block,index) in draft.blocks" :key="block.id" class="cp-block-form" :open="index===0">
      <summary>{{ String(index+1).padStart(2,'0') }} · {{ blockNames[block.type] }}<span>{{ block.title || '未命名内容' }}</span></summary>
      <div class="cp-fields">
        <label>内容标题<DsInput v-model="block.title" :aria-label="'内容标题 '+(index+1)" maxlength="180" /></label>
        <label v-if="'text' in block">正文<textarea v-model="block.text" :aria-label="'正文 '+(index+1)" rows="7" maxlength="16000" /></label>
        <label v-if="block.type==='quote'">引用出处<DsInput v-model="block.attribution" :aria-label="'引用出处 '+(index+1)" maxlength="600" /></label>
        <template v-if="'items' in block">
          <div v-for="(item,itemIndex) in block.items" :key="item.id" class="cp-item-form">
            <label>阶段 / 标签<DsInput v-model="item.label" :aria-label="'条目标签 '+(index+1)+'-'+(itemIndex+1)" maxlength="120" /></label>
            <label>问题 / 标题<DsInput v-model="item.title" :aria-label="'条目标题 '+(index+1)+'-'+(itemIndex+1)" maxlength="180" /></label>
            <label>说明 / 答案<textarea v-model="item.text" :aria-label="'条目正文 '+(index+1)+'-'+(itemIndex+1)" rows="4" maxlength="6000" /></label>
            <DsButton size="sm" :disabled="block.items.length<=1" @click="block.items.splice(itemIndex,1)">移除此条目</DsButton>
          </div>
          <DsButton :disabled="block.items.length>=24" @click="addItem(block)">增加条目</DsButton>
        </template>
        <template v-if="block.type==='table'">
          <label>列标题<textarea :value="block.columns.join('\t')" :aria-label="'表格列标题 '+(index+1)" rows="2" @input="tableColumns(block, ($event.target as HTMLTextAreaElement).value)" /></label>
          <label>表格数据<textarea :value="block.rows.map(row=>row.join('\t')).join('\n')" :aria-label="'表格数据 '+(index+1)" rows="8" @input="tableRows(block, ($event.target as HTMLTextAreaElement).value)" /></label>
          <small>可从表格软件复制：列之间用制表符分隔，每行换行。每行列数需一致。</small>
        </template>
        <template v-if="block.type==='image'">
          <label>图片素材<DsSelect v-model="block.assetId" :aria-label="'图片素材 '+(index+1)" :options="assets.map(a=>({value:a.id,label:a.name}))" /></label>
          <label>图片说明<DsInput v-model="block.alt" :aria-label="'图片说明 '+(index+1)" maxlength="600" /></label>
          <label>题注与出处<textarea v-model="block.caption" :aria-label="'图片题注 '+(index+1)" rows="3" maxlength="1000" /></label>
        </template>
        <div class="cp-row"><DsButton size="sm" :disabled="index===0" @click="move(index,-1)">上移内容</DsButton><DsButton size="sm" :disabled="index===draft.blocks.length-1" @click="move(index,1)">下移内容</DsButton><DsButton size="sm" :disabled="draft.blocks.length<=1" @click="draft.blocks.splice(index,1)">移除内容</DsButton></div>
      </div>
    </details>
    <div class="cp-fields">
      <div class="cp-row"><DsSelect v-model="type" aria-label="新增内容类型" :options="Object.entries(blockNames).map(([value,label])=>({value,label}))" /><DsButton :disabled="draft.blocks.length>=30" @click="add">增加内容</DsButton></div>
      <label class="cp-file">上传图片<input type="file" accept="image/png,image/jpeg,image/webp" aria-label="上传内容图片" @change="upload" /></label>
      <p v-if="error" class="cp-error" role="alert">{{ error }}</p>
      <div class="cp-row"><DsButton variant="primary" :disabled="!dirty" @click="apply">应用内容修改</DsButton><DsButton :disabled="!dirty" @click="cancel">取消修改</DsButton></div>
      <small>{{ dirty ? '尚有未应用的修改。' : '内容已与预览一致。' }}</small>
    </div>
  </aside>
</template>
