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
    aria-label="客户使用记录"
    :frame="false"
    :columns="columns"
    :rows="items"
    row-key="id"
    :loading="busy"
    empty-title="没有找到匹配记录"
    empty-description="请检查用户名或扩大查询时间范围。"
  >
    <template #compact-row="{ row }">
      <div class="compact-case">
        <div>
          <strong>{{ row.record.profile?.user_name || row.record.user_id || "租户直接调用" }}</strong>
          <small v-if="role === 'admin'">{{ row.record.profile?.tenant_name || row.record.tenant_id }}</small>
        </div>
        <div>
          <strong>{{ row.outcome.fee.label }}</strong>
          <small>{{ row.outcome.userCall ? "用户账户" : "租户账户" }}</small>
        </div>
        <div class="compact-case__request">
          <span>{{ timestamp(row.record.created_at) }} · {{ row.record.profile?.requested_model || row.record.model || "模型未记录" }}</span>
          <small>请求编号 {{ row.id }}</small>
        </div>
        <DsTag :tone="row.outcome.delivery.tone">{{ row.outcome.delivery.label }}</DsTag>
        <DsButton size="sm" variant="link" @click="$emit('detail', row.record)">查看详情</DsButton>
      </div>
    </template>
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
.compact-case {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 8px 10px;
  align-items: center;
}
.compact-case > :nth-child(2),
.compact-case > :last-child {
  text-align: right;
  justify-self: end;
}
.compact-case > :nth-child(4) {
  justify-self: start;
}
.compact-case strong, .compact-case small {
  white-space: normal;
  overflow-wrap: anywhere;
}
.compact-case__request {
  grid-column: 1 / -1;
  color: var(--ds-ink-soft);
  font-size: 12px;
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
