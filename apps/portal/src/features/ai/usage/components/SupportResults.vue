<script setup lang="ts">
import { computed } from "vue";
import { DsButton, DsTable, DsTag, type DsTableColumn } from "@/shared/ui";
import { requestOutcome } from "../requestOutcome";
import { timestamp, type RecordRole } from "../recordPresentation";
import type { RequestRecord } from "../recordsApi";

const props = defineProps<{ role: RecordRole; rows: RequestRecord[]; busy: boolean }>();
defineEmits<{ detail: [row: RequestRecord] }>();
const columns: DsTableColumn[] = [
  { key: "when", title: "使用时间", width: 175 },
  { key: "owner", title: "使用账户", width: 168 },
  { key: "model", title: "模型", width: 148 },
  { key: "delivery", title: "返回情况", width: 158 },
  { key: "balance", title: "账户扣款", width: 160 },
  { key: "detail", title: "操作", width: 100 },
];
const items = computed(() =>
  props.rows.map((record) => ({
    id: record.request_id,
    record,
    outcome: requestOutcome(record, props.role),
  })),
);
</script>

<template>
  <DsTable
    class="support-results record-table record-table--fill"
    :frame="false"
    :columns="columns"
    :rows="items"
    row-key="id"
    :loading="busy"
    empty-title="没有找到匹配记录"
    empty-description="请检查用户名或扩大查询时间范围。"
  >
    <template #cell-when="{ row }"
      >{{ timestamp(row.record.created_at) }}<small :title="row.id">{{ row.id }}</small></template
    >
    <template #cell-owner="{ row }">
      <strong>{{ row.record.profile?.user_name || row.record.user_id || "租户直接调用" }}</strong>
      <small v-if="role === 'admin'">{{ row.record.profile?.tenant_name || row.record.tenant_id }}</small>
    </template>
    <template #cell-model="{ row }"
      ><strong>{{ row.record.profile?.requested_model || row.record.model || "未记录" }}</strong></template
    >
    <template #cell-delivery="{ row }"
      ><DsTag :tone="row.outcome.delivery.tone">{{ row.outcome.delivery.label }}</DsTag></template
    >
    <template #cell-balance="{ row }">
      <strong>{{ row.outcome.fee.label }}</strong>
      <small>{{ row.outcome.userCall ? "用户账户" : "租户账户" }}</small>
    </template>
    <template #cell-detail="{ row }"
      ><DsButton size="sm" variant="link" @click="$emit('detail', row.record)">查看详情</DsButton></template
    >
  </DsTable>
</template>
<style scoped>
.support-results {
  min-width: 0;
  overflow: auto;
}
.support-results :deep(table) {
  min-width: 909px;
  table-layout: fixed;
}
.support-results :deep(.ds-table__td) {
  font-size: 12px;
}
.support-results :deep(.ds-table__th:last-child),
.support-results :deep(.ds-table__td:last-child) {
  position: sticky;
  right: 0;
  background: var(--ds-panel);
  border-inline-start: 1px solid var(--ds-line);
}
.support-results :deep(.ds-table__th:last-child) {
  z-index: 2;
}
strong,
small {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
strong {
  color: var(--ds-ink);
  font-weight: 550;
  font-variant-numeric: tabular-nums;
}
small {
  font-size: 11px;
  color: var(--ds-ink-soft);
  margin-top: 4px;
}
</style>
