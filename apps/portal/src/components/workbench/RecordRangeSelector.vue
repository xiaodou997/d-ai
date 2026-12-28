<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import { viewportPopperOptions } from "@/shared/ui";
import { WORKBENCH_RANGE_OPTIONS, type WorkbenchRangeId } from "@/components/workbench/workbenchRanges";
const props = defineProps<{ modelValue: WorkbenchRangeId; customRange: [Date, Date] | null }>();
const emit = defineEmits<{ "update:modelValue": [value: WorkbenchRangeId]; "update:customRange": [value: [Date, Date] | null] }>();

// Native date inputs keep the whole date visible and avoid a two-month
// popup wider than the screen. Values represent local wall-clock time.
const media = typeof window !== "undefined" ? window.matchMedia?.("(max-width: 760px)") : undefined;
const narrow = ref(media?.matches ?? false);
function resize() { narrow.value = media?.matches ?? false; }
media?.addEventListener("change", resize);
onBeforeUnmount(() => media?.removeEventListener("change", resize));
const draft = ref(["", ""]);
function localValue(value: Date) {
  if (!Number.isFinite(value.getTime())) return "";
  return new Date(value.getTime() - value.getTimezoneOffset() * 60000).toISOString().slice(0, 19);
}
watch(() => props.customRange, (range) => {
  if (range) draft.value = range.map(localValue);
  else if (props.modelValue !== "custom") draft.value = ["", ""];
}, { immediate: true });
function updateTime(index: number, event: Event) {
  draft.value[index] = (event.target as HTMLInputElement).value;
  const [start, end] = draft.value.map(value => new Date(value));
  emit("update:customRange", start < end ? [start, end] : null);
}
</script>
<template>
  <div class="record-range">
    <div class="record-range__options" role="group" aria-label="时间范围">
      <button v-for="option in WORKBENCH_RANGE_OPTIONS.filter(option => option.id !== '90d')" :key="option.id" type="button" :aria-pressed="modelValue === option.id" @click="emit('update:modelValue', option.id)">{{ option.label }}</button>
    </div>
    <div v-if="modelValue === 'custom' && narrow" class="record-range__dates">
      <label v-for="(name, index) in ['开始时间', '结束时间']" :key="name">
        {{ name }}
        <input type="datetime-local" step="1" :value="draft[index]" @change="updateTime(index, $event)" />
      </label>
    </div>
    <el-date-picker v-else-if="modelValue === 'custom'" :popper-options="viewportPopperOptions" :model-value="customRange" type="datetimerange" start-placeholder="开始时间" end-placeholder="结束时间" range-separator="至" @update:model-value="emit('update:customRange', $event)" />
  </div>
</template>
<style scoped>
.record-range { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; min-width: 0; }
.record-range__options { display: flex; flex-wrap: wrap; gap: 3px; padding: 3px; border-radius: var(--ds-radius-control); background: var(--ds-panel-muted); }
.record-range button { padding: 6px 10px; background: transparent; border: 0; border-radius: var(--ds-radius-control); color: var(--ds-muted); cursor: pointer; font-size: 12px; }
.record-range button[aria-pressed="true"] { background: var(--ds-panel); color: var(--ds-accent); box-shadow: var(--ds-shadow-sm); }
.record-range :deep(.el-date-editor) { max-width: 100%; }
.record-range__dates { display: grid; gap: 6px; width: 100%; min-width: 0; }
.record-range__dates label { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: 8px; font-size: 12px; color: var(--ds-muted); }
.record-range__dates input { min-width: 0; padding: 6px; color: var(--ds-ink); background: var(--ds-panel); border: 1px solid var(--ds-line); border-radius: var(--ds-radius-control); }
@media (max-width: 760px) {
  .record-range button { padding: 7px 6px; flex: 1 0 auto; }
}
</style>
