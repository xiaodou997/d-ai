<script setup lang="ts">
import { computed, ref } from "vue";
import { DsButton, DsInput, DsTable, type DsTableColumn } from "@/shared/ui";
import type { UserGroupPolicyRow } from "../../model";
import { formatMultiplier } from "../presentation";
import { policyEffect } from "../policy";

const props = defineProps<{ loading: boolean; rows: UserGroupPolicyRow[] }>();
defineEmits<{ review: [row: UserGroupPolicyRow] }>();
const keyword = ref("");
const columns: DsTableColumn[] = [
  { key: "name", title: "模型分组", wrap: true },
  { key: "default", title: "分组默认", width: 140 },
  { key: "effective", title: "这名用户", width: 165 },
  { key: "actions", title: "操作", width: 94 },
];
const items = computed(() =>
  props.rows
    .filter((row) => row.name.toLowerCase().includes(keyword.value.trim().toLowerCase()))
    .map((row) => ({
      id: row.id,
      rule: row,
      effect: policyEffect(row),
      standard: row.user_default_visible
        ? "已开放 · " + formatMultiplier(row.default_user_multiplier)
        : "未开放",
    })),
);
</script>
<template>
  <section class="group-list">
    <p>查看用户能使用的分组和扣费倍率。调整只对这名用户生效。</p>
    <DsInput v-if="rows.length > 5" v-model="keyword" aria-label="搜索模型分组" placeholder="输入分组名查找" />
    <DsTable
      :frame="false"
      :columns="columns"
      :rows="items"
      row-key="id"
      :loading="loading"
      aria-label="用户分组设置"
      :empty-title="keyword ? '没有匹配的分组' : '暂无分组'"
      :empty-description="keyword ? '请换个分组名试试。' : '请先到模型分组添加分组。'"
    >
      <template #compact-row="{ row }">
        <div class="compact-group">
          <strong>{{ row.rule.name }}</strong>
          <DsButton size="sm" :aria-label="'调整' + row.rule.name" @click="$emit('review', row.rule)"
            >调整</DsButton
          >
          <span>分组默认 · {{ row.standard }}</span>
          <span>这名用户 · {{ row.effect.label }} · {{ row.rule.user_bound ? "单独设置" : "跟随默认" }}</span>
        </div>
      </template>
      <template #cell-name="{ row }"
        ><strong>{{ row.rule.name }}</strong></template
      >
      <template #cell-default="{ row }">{{ row.standard }}</template>
      <template #cell-effective="{ row }">
        <span>{{ row.effect.label }}</span
        ><small>{{ row.rule.user_bound ? "单独设置" : "跟随默认" }}</small>
      </template>
      <template #cell-actions="{ row }">
        <DsButton size="sm" :aria-label="'调整' + row.rule.name" @click="$emit('review', row.rule)"
          >调整</DsButton
        >
      </template>
    </DsTable>
  </section>
</template>
<style scoped>
.group-list {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
}
p,
small {
  color: var(--ds-ink-soft);
  font-size: 13px;
  line-height: 1.6;
  margin: 0;
}
small {
  display: block;
  font-size: 12px;
}
strong {
  color: var(--ds-ink);
}
.compact-group {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: 6px;
}
.compact-group span {
  grid-column: 1/-1;
}
</style>
