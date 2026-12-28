<script setup lang="ts">
import RefundTable from "@/components/workbench/RefundTable.vue";
import { DsButton } from "@/shared/ui";
import { microUSD, type RequestRecord } from "../recordsApi";
import { timestamp, type RecordRole } from "../recordPresentation";

defineProps<{ role: RecordRole; rows: RequestRecord[]; busy: boolean }>();
defineEmits<{ detail: [record: RequestRecord] }>();
</script>
<template>
  <RefundTable
    class="record-table record-table--fill"
    label="AI 使用费退回明细"
    time-title="退回与原扣款时间"
    account-title="使用账户"
    original-title="原请求"
    empty-title="当前范围没有使用费退回"
    :rows="rows"
    row-key="request_id"
    :busy="busy"
  >
    <template #time="{ row }">
      <strong>退回 {{ timestamp(row.charge.refunded_at) }}</strong>
      <small>扣款 {{ timestamp(row.charge.posted_at) }}</small>
    </template>
    <template #account="{ row }">
      <strong>{{ row.profile?.user_name || row.user_id || "租户直接调用" }}</strong>
      <small v-if="role === 'admin'">{{ row.profile?.tenant_name || row.tenant_id }}</small>
      <small>{{ row.profile?.requested_model || row.model || "未记录模型" }}</small>
    </template>
    <template #amount="{ row }">
      <strong v-if="row.user_id">用户余额 {{ microUSD(row.charge.user_charged_micro) }}</strong>
      <strong>租户余额 {{ microUSD(row.charge.tenant_charged_micro) }}</strong>
      <small v-if="row.charge.subscription_used_micro > 0">订阅额度 {{ microUSD(row.charge.subscription_used_micro) }}</small>
      <small v-if="row.charge.api_key_used_micro > 0">密钥额度 {{ microUSD(row.charge.api_key_used_micro) }}</small>
    </template>
    <template #original="{ row }">
      <strong>{{ row.request_id }}</strong>
      <small>请求 {{ timestamp(row.created_at) }}</small>
    </template>
    <template #actions="{ row }">
      <DsButton size="sm" variant="link" @click="$emit('detail', row)">查看原请求</DsButton>
    </template>
  </RefundTable>
</template>
