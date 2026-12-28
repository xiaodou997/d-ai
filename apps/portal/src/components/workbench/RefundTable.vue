<script setup lang="ts">
import { DsTable, type DsTableColumn } from "@/shared/ui";

defineProps<{
  label: string;
  timeTitle: string;
  accountTitle: string;
  originalTitle: string;
  emptyTitle: string;
  rows: object[];
  rowKey: string;
  busy: boolean;
}>();
const columns = (time: string, account: string, original: string): DsTableColumn[] => [
  { key: "time", title: time, width: 188 },
  { key: "account", title: account, width: 166 },
  { key: "amount", title: "退回明细", width: 198 },
  { key: "original", title: original, width: 240 },
  { key: "actions", title: "核对", width: 114, align: "center" },
];
</script>
<template>
  <DsTable
    class="refund-table"
    :aria-label="label"
    :frame="false"
    :columns="columns(timeTitle, accountTitle, originalTitle)"
    :rows="rows"
    :row-key="rowKey"
    :loading="busy"
    :empty-title="emptyTitle"
    empty-description="请核对时间范围和筛选条件。"
  >
    <template #cell-time="{ row }"><slot name="time" :row="row" /></template>
    <template #cell-account="{ row }"><slot name="account" :row="row" /></template>
    <template #cell-amount="{ row }"><slot name="amount" :row="row" /></template>
    <template #cell-original="{ row }"><slot name="original" :row="row" /></template>
    <template #cell-actions="{ row }"><slot name="actions" :row="row" /></template>
    <template #compact-row="{ row }">
      <div class="refund-row">
        <div><slot name="account" :row="row" /></div>
        <div><slot name="amount" :row="row" /></div>
        <div><slot name="time" :row="row" /></div>
        <div><slot name="original" :row="row" /></div>
        <slot name="actions" :row="row" />
      </div>
    </template>
  </DsTable>
</template>
<style scoped>
.refund-table {
  min-width: 0;
  overflow: auto;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.refund-table :deep(table) { min-width: 906px; width: 100%; table-layout: fixed; }
.refund-table :deep(.ds-table__td) { font-size: 12px; }
.refund-table :deep(.ds-table__th:last-child),
.refund-table :deep(.ds-table__td:last-child) {
  position: sticky;
  right: 0;
  background: var(--ds-panel);
  border-inline-start: 1px solid var(--ds-line);
}
.refund-table :deep(.ds-table__th:last-child) { z-index: 2; }
.refund-table :deep(strong), .refund-table :deep(small) {
  display: block;
  white-space: normal;
  overflow-wrap: anywhere;
  line-height: 1.55;
}
.refund-table :deep(strong) { color: var(--ds-ink); font-weight: 550; }
.refund-table :deep(small) { margin-top: 3px; color: var(--ds-ink-soft); font-size: 12px; }
.refund-row {
  display: grid;
  grid-template-columns: minmax(0,1fr) minmax(0,1.25fr);
  align-items: start;
  gap: 8px 12px;
}
.refund-row > :nth-child(2) { text-align: right; }
.refund-row > :nth-child(n+3) { grid-column: 1 / -1; }
.refund-row > :last-child { justify-self: end; }
</style>
