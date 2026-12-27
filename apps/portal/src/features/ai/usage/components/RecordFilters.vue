<script setup lang="ts">
import { computed, ref, useId } from "vue";
import { ChevronDown, ChevronUp } from "lucide-vue-next";
import { DsButton, DsFilterBar } from "@/shared/ui";
import type { RecordRole } from "../recordPresentation";
export interface RecordFilterValues {
  model: string;
  tenant_name: string;
  user_name: string;
  group: string;
  api_key_name: string;
  request_id: string;
  source: string;
  error_code: string;
  error_stage: string;
  upstream_attempt: "" | "attempted" | "not_attempted" | "unknown";
  upstream_account_id: string;
}
const filters = defineModel<RecordFilterValues>({ required: true });
const props = defineProps<{
  role: RecordRole;
  simple?: boolean;
  fixedUser?: boolean;
  fixedAttempt?: boolean;
  busy: boolean;
}>();
const emit = defineEmits<{ search: []; reset: []; refresh: [] }>();
const advanced = ref(false);
const panelID = useId();
const extraCount = computed(() => {
  const f = filters.value;
  return [
    f.model,
    f.user_name,
    f.group,
    f.api_key_name,
    f.source,
    f.error_code,
    f.error_stage,
    props.fixedAttempt ? "" : f.upstream_attempt,
    f.upstream_account_id,
  ].filter((value) => value?.trim()).length;
});
function searchOnEnter(event: KeyboardEvent) {
  if (!event.isComposing && event.target instanceof HTMLInputElement && !event.target.closest(".el-select"))
    emit("search");
}
</script>
<template>
  <div class="record-filter-panel" @keyup.enter="searchOnEnter">
    <DsFilterBar class="record-filters">
      <template v-if="simple">
        <el-input
          v-if="!fixedUser"
          v-model="filters.user_name"
          clearable
          placeholder="用户名或昵称"
          aria-label="用户名"
        />
        <el-input v-model="filters.model" clearable placeholder="模型全名（可选）" aria-label="模型 ID" />
      </template>
      <el-input
        v-else
        v-model="filters.request_id"
        clearable
        placeholder="请求 ID（精确）"
        aria-label="请求 ID"
      />
      <el-input
        v-if="role === 'admin'"
        v-model="filters.tenant_name"
        clearable
        placeholder="租户名"
        aria-label="租户名"
      />
      <DsButton
        v-if="!simple && role === 'admin'"
        variant="ghost"
        :aria-expanded="advanced"
        :aria-controls="panelID"
        @click="advanced = !advanced"
      >
        高级筛选{{ extraCount ? " (" + extraCount + ")" : "" }}
        <component :is="advanced ? ChevronUp : ChevronDown" :size="14" />
      </DsButton>
      <div
        v-if="!simple"
        v-show="role !== 'admin' || advanced"
        :id="panelID"
        class="more-filters"
        :class="{ 'is-admin': role === 'admin' }"
      >
        <el-input v-model="filters.model" clearable placeholder="模型 ID（完整编码）" aria-label="模型 ID" />
        <el-input
          v-if="role !== 'customer' && !fixedUser"
          v-model="filters.user_name"
          clearable
          placeholder="用户名 / 昵称"
          aria-label="用户名"
        />
        <el-input v-model="filters.group" clearable placeholder="分组名称 / ID" aria-label="分组" />
        <el-input
          v-model="filters.api_key_name"
          clearable
          placeholder="API Key 名称"
          aria-label="API Key 名称"
        />
        <el-select v-model="filters.source" clearable placeholder="全部来源" aria-label="请求来源">
          <el-option label="API Key" value="api_key" />
          <el-option label="网页对话" value="web_chat" />
          <el-option label="网页生图" value="web_image" />
          <el-option label="网页视频" value="web_video" />
        </el-select>
        <template v-if="role === 'admin'">
          <el-input v-model="filters.error_code" clearable placeholder="错误码" aria-label="错误码" />
          <el-input
            v-model="filters.error_stage"
            clearable
            placeholder="失败阶段，如 balance_gate"
            aria-label="失败阶段"
          />
          <el-select
            v-if="!fixedAttempt"
            v-model="filters.upstream_attempt"
            clearable
            placeholder="上游调用状态"
            aria-label="上游调用状态"
          >
            <el-option label="已尝试调用" value="attempted" />
            <el-option label="未发往上游" value="not_attempted" />
            <el-option label="无法确认" value="unknown" />
          </el-select>
          <el-input
            v-model="filters.upstream_account_id"
            clearable
            placeholder="上游账号 ID"
            aria-label="上游账号 ID"
          />
        </template>
      </div>
      <template #actions>
        <el-button @click="emit('reset')">重置</el-button>
        <el-button :loading="busy" @click="emit('refresh')">刷新</el-button>
        <el-button type="primary" :loading="busy" @click="emit('search')">查询</el-button>
      </template>
    </DsFilterBar>
  </div>
</template>
<style scoped>
.record-filter-panel {
  min-width: 0;
}
.record-filters :deep(.el-input),
.record-filters :deep(.el-select) {
  flex: 1 1 160px;
  width: auto;
  min-width: 145px;
  max-width: 230px;
}
.more-filters {
  display: contents;
}
.more-filters.is-admin {
  display: grid;
  flex: 1 0 100%;
  order: 2;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr));
  gap: 12px;
  min-width: 0;
  padding: 12px;
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel-muted);
  box-sizing: border-box;
}
.more-filters.is-admin :deep(.el-input),
.more-filters.is-admin :deep(.el-select) {
  min-width: 0;
  max-width: none;
  width: 100%;
}
@media (max-width: 640px) {
  .record-filters :deep(.el-input),
  .record-filters :deep(.el-select) {
    max-width: none;
  }
}
</style>
