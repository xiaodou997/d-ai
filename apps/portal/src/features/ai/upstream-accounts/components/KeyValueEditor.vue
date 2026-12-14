<script setup lang="ts">
import { ref, watch } from 'vue'
import { Delete, Plus } from '@element-plus/icons-vue'

const props = defineProps<{ modelValue?: Record<string, any> }>()
const emit = defineEmits<{ (e: 'update:modelValue', value: Record<string, any>): void }>()

// Feature-local rows state. Empty-key rows are preserved while the user is typing;
// they only get filtered out on emit so they don't pollute the parent object.
const rows = ref<any[]>(rowsFromObject(props.modelValue))

watch(
  () => props.modelValue,
  (next) => {
    const incoming = rowsFromObject(next)
    if (sameRows(incoming, rows.value.filter((r) => r.key))) return
    rows.value = incoming
  }
)

function rowsFromObject(src: any): any[] {
  if (!src || typeof src !== 'object') return []
  return Object.entries(src).map(([key, value]) => ({
    key,
    value: stringifyValue(value)
  }))
}

function sameRows(a: any[], b: any[]) {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i += 1) {
    if (a[i].key !== b[i].key || a[i].value !== b[i].value) return false
  }
  return true
}

function stringifyValue(v: any) {
  if (v == null) return ''
  if (typeof v === 'boolean' || typeof v === 'number') return String(v)
  if (typeof v === 'string') return v
  try {
    return JSON.stringify(v)
  } catch {
    return String(v)
  }
}

function inferValue(raw: string): any {
  if (raw === '') return ''
  if (raw === 'true') return true
  if (raw === 'false') return false
  if (raw === 'null') return null
  if (/^-?\d+(\.\d+)?$/.test(raw)) {
    const n = Number(raw)
    if (Number.isFinite(n)) return n
  }
  return raw
}

function emitObject() {
  const obj: Record<string, any> = {}
  for (const { key, value } of rows.value) {
    if (!key) continue
    obj[key] = inferValue(value)
  }
  emit('update:modelValue', obj)
}

function updateRow(index: number, patch: any) {
  rows.value[index] = { ...rows.value[index], ...patch }
  emitObject()
}

function addRow() {
  rows.value.push({ key: '', value: '' })
}

function removeRow(index: number) {
  rows.value.splice(index, 1)
  emitObject()
}
</script>

<template>
  <div class="kv">
    <div v-if="rows.length" class="rows">
      <div class="row head">
        <span>请求头名称</span>
        <span>值</span>
      </div>
      <div v-for="(row, idx) in rows" :key="idx" class="row">
        <el-input
          :model-value="row.key"
          aria-label="请求头名称"
          placeholder="如 X-Trace-Id"
          @update:model-value="(v: string) => updateRow(idx, { key: v })"
        />
        <el-input
          :model-value="row.value"
          aria-label="请求头值"
          placeholder="输入请求头值"
          @update:model-value="(v: string) => updateRow(idx, { value: v })"
        />
        <el-button link type="danger" :icon="Delete" aria-label="移除请求头" @click="removeRow(idx)" />
      </div>
    </div>
    <el-button :icon="Plus" plain size="small" class="add-header" @click="addRow">添加请求头</el-button>
  </div>
</template>

<style scoped>
.kv {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
}

.rows {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr) 28px;
  gap: 8px;
  align-items: center;
}

.row.head {
  color: var(--ds-muted);
  font-size: 12px;
  font-weight: 700;
  padding: 0 4px;
}

.add-header {
  align-self: flex-start;
}
</style>
