<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { ElMessage } from "element-plus";
import { DsButton, DsModal } from "@/shared/ui";
import { recordsApi, type RequestRecord } from "../recordsApi";
import { displayAmount, hasMicroAmount } from "../requestOutcome";
import { timestamp } from "../recordPresentation";

const props = defineProps<{ record: RequestRecord }>();
const emit = defineEmits<{ refresh: []; busy: [value: boolean] }>();
const open = ref(false);
const reason = ref("");
const working = ref(false);
const issue = ref("");
let check: AbortController | undefined;
let disposed = false;
const charge = computed(() => props.record.charge);
const amountsOk = computed(
  () =>
    [
      charge.value.tenant_charged_micro,
      charge.value.user_charged_micro,
      charge.value.subscription_used_micro,
      charge.value.api_key_used_micro,
    ].every(hasMicroAmount) &&
    charge.value.user_due_micro === charge.value.user_charged_micro &&
    charge.value.tenant_due_micro === charge.value.tenant_charged_micro &&
    !!props.record.tenant_id &&
    (!!props.record.user_id || charge.value.user_charged_micro === 0),
);
const noDebit = computed(
  () =>
    amountsOk.value &&
    charge.value.tenant_charged_micro === 0 &&
    charge.value.user_charged_micro === 0 &&
    charge.value.subscription_used_micro === 0 &&
    charge.value.api_key_used_micro === 0,
);
const user = computed(() => props.record.profile?.user_name || props.record.user_id);
const tenant = computed(() => props.record.profile?.tenant_name || props.record.tenant_id);

function sameCharge(a: RequestRecord, b: RequestRecord) {
  const x = a.charge,
    y = b.charge;
  return (
    a.request_id === b.request_id &&
    a.tenant_id === b.tenant_id &&
    a.user_id === b.user_id &&
    a.created_at === b.created_at &&
    x.state === "posted" &&
    y.state === "posted" &&
    x.source === y.source &&
    x.tenant_due_micro === y.tenant_due_micro &&
    x.user_due_micro === y.user_due_micro &&
    x.tenant_charged_micro === y.tenant_charged_micro &&
    x.user_charged_micro === y.user_charged_micro &&
    x.api_key_used_micro === y.api_key_used_micro &&
    x.subscription_used_micro === y.subscription_used_micro
  );
}

function show() {
  if (working.value || noDebit.value || !amountsOk.value || props.record.charge.state !== "posted") return;
  reason.value = "";
  open.value = true;
}
function close() {
  if (working.value) return;
  reason.value = "";
  open.value = false;
}
function reload() {
  close();
  emit("refresh");
}

async function confirm() {
  const input = reason.value.trim();
  if (!input || input.length > 500 || !open.value || working.value || issue.value || !amountsOk.value) return;
  const original = props.record;
  const id = original.request_id;
  working.value = true;
  emit("busy", true);
  check = new AbortController();
  let initiated = false;
  try {
    const latest = await recordsApi.detail(id, check.signal);
    if (disposed || props.record !== original) return;
    if (!sameCharge(original, latest)) {
      issue.value =
        latest.request_id === id && latest.charge.state === "refunded"
          ? "这笔使用费已退回，无需重复操作。请刷新记录核对。"
          : "记录已变化，本次没有提交。请重新核对账户和金额。";
      return;
    }
    initiated = true;
    const result = await recordsApi.refund(id, input);
    if (disposed || props.record !== original) return;
    if (!result?.refunded) throw new Error("unconfirmed");
    open.value = false;
    reason.value = "";
    ElMessage.success("本次使用费已退回，请核对退款记录。");
    emit("refresh");
  } catch {
    if (disposed || props.record !== original) return;
    issue.value = initiated
      ? "暂时无法确认是否退回，请先刷新记录核对结果，避免重复操作。超过 365 天的请求请交给负责结算的同事核实。"
      : "暂时无法核对最新扣款。本次没有提交，请刷新记录后再试。";
  } finally {
    working.value = false;
    if (!disposed) emit("busy", false);
  }
}
onBeforeUnmount(() => {
  disposed = true;
  check?.abort();
});
</script>
<template>
  <section v-if="!noDebit" class="return-fee" aria-label="使用费退回">
    <div>
      <h2>退回本次 AI 使用费</h2>
      <p>仅退回本次使用的账户余额与相应额度，不会发起微信或银行卡退款。</p>
    </div>
    <DsButton v-if="!issue && amountsOk" size="sm" @click="show">核对退回金额</DsButton>
    <DsButton v-else size="sm" @click="reload">核对最新状态</DsButton>
    <p v-if="!amountsOk" role="alert">扣款信息缺失或金额不一致，请先刷新核对。</p>
    <p v-if="issue && !open" role="alert">{{ issue }}</p>
    <DsModal :open="open" title="核对本次使用费" @close="close">
      <div class="review-details">
        <div>
          <strong>{{ record.profile?.requested_model || record.model || "使用记录" }}</strong>
          <p>{{ timestamp(record.created_at) }} · {{ record.request_id }}</p>
        </div>
        <dl>
          <div v-if="user">
            <dt>用户 · {{ user }}</dt>
            <dd>退回余额 {{ displayAmount(charge.user_charged_micro) }}</dd>
          </div>
          <div>
            <dt>租户 · {{ tenant }}</dt>
            <dd>退回余额 {{ displayAmount(charge.tenant_charged_micro) }}</dd>
          </div>
          <div v-if="charge.subscription_used_micro > 0">
            <dt>订阅总额度</dt>
            <dd>退回 {{ displayAmount(charge.subscription_used_micro) }}</dd>
          </div>
          <div v-if="charge.api_key_used_micro > 0">
            <dt>密钥用量</dt>
            <dd>退回用量 {{ displayAmount(charge.api_key_used_micro) }}</dd>
          </div>
        </dl>
        <p>确认后整笔退回，分别记入对应账户。密钥和订阅额度不会额外折成余额，不会向支付渠道打款。</p>
        <p v-if="charge.subscription_used_micro > 0">已结束的订阅限额周期不会重开。</p>
        <p>退回原因会显示在退款记录里，请使用客户能看懂的说法，避免填写内部备注或隐私信息。</p>
        <label
          >退回原因
          <textarea
            v-model="reason"
            rows="2"
            maxlength="500"
            aria-label="退回原因"
            :disabled="working || !!issue"
            placeholder="说明核对结果，避免填写客户隐私或密钥"
          />
        </label>
        <p v-if="issue" role="alert">{{ issue }}</p>
      </div>
      <template #footer>
        <DsButton :disabled="working" @click="close">{{ issue ? "关闭" : "取消" }}</DsButton>
        <DsButton v-if="issue" variant="primary" @click="reload">核对最新状态</DsButton>
        <DsButton
          v-else
          variant="danger"
          :loading="working"
          :disabled="!reason.trim() || !amountsOk"
          @click="confirm"
        >
          {{ working ? "正在核对处理" : "确认整笔退回" }}
        </DsButton>
      </template>
    </DsModal>
  </section>
</template>
<style scoped>
.return-fee {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  padding: 16px 20px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel);
  min-width: 0;
}
h2 {
  font-size: 14px;
  margin: 0;
  color: var(--ds-ink);
}
p {
  color: var(--ds-ink-soft);
  font-size: 13px;
  line-height: 1.65;
  margin: 4px 0 0;
}
p[role="alert"] {
  color: var(--ds-danger);
}
.review-details {
  display: grid;
  gap: 10px;
  min-width: 0;
  overflow-wrap: anywhere;
}
dl {
  margin: 0;
  display: grid;
  gap: 10px;
  border-radius: var(--ds-radius-control);
  background: var(--ds-panel-muted);
  padding: 12px;
}
dl div {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  justify-content: space-between;
}
dt,
dd {
  margin: 0;
  font-size: 13px;
  min-width: 0;
}
dd {
  font-weight: 600;
  color: var(--ds-ink);
  font-variant-numeric: tabular-nums;
}
label {
  display: grid;
  gap: 6px;
  font-size: 13px;
}
textarea {
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-control);
  padding: 10px;
  min-width: 0;
  width: 100%;
  resize: vertical;
  background: var(--ds-panel);
  font: inherit;
  color: var(--ds-ink);
}
</style>
