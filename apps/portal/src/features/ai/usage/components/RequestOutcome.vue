<script setup lang="ts">
import { computed, ref } from "vue";
import { Copy, CircleCheck, Lightbulb } from "lucide-vue-next";
import { DsButton, DsTag } from "@/shared/ui";
import { requestOutcome } from "../requestOutcome";
import { timestamp, sourceLabel, type RecordRole } from "../recordPresentation";
import type { RequestRecord } from "../recordsApi";

const props = defineProps<{ record: RequestRecord; role: RecordRole }>();
const outcome = computed(() => requestOutcome(props.record, props.role));
const copied = ref(false);
const manual = ref(false);
const customer = computed(() => props.role === "customer");
const userLabel = computed(() => props.record.profile?.user_name || props.record.user_id || "租户直接调用");
const tenantLabel = computed(() => props.record.profile?.tenant_name || props.record.tenant_id || "名称不可用");
async function copyReply() {
  const reply = outcome.value.reply;
  if (!reply) return;
  try {
    await navigator.clipboard.writeText(reply);
    copied.value = true;
    manual.value = false;
  } catch {
    copied.value = false;
    manual.value = true;
  }
}
</script>
<template>
  <section class="outcome" aria-label="本次使用结论">
    <header>
      <div class="usage-summary">
        <h2>{{ record.profile?.requested_model || record.model || "AI 使用记录" }}</h2>
        <p>{{ timestamp(record.created_at) }} · {{ sourceLabel(record.source) }}</p>
      </div>
      <div v-if="!customer" class="account">
        <span v-if="role === 'admin'">租户 · {{ tenantLabel }}</span>
        <strong>{{ outcome.userCall ? "用户 · " : "" }}{{ userLabel }}</strong>
      </div>
    </header>
    <dl>
      <div>
        <dt>结果是否送达</dt>
        <dd>
          <DsTag :tone="outcome.delivery.tone">{{ outcome.delivery.label }}</DsTag>
        </dd>
      </div>
      <div>
        <dt>{{ customer ? "我的账户" : outcome.userCall ? "用户账户" : "租户账户" }}</dt>
        <dd>
          <strong>{{ outcome.fee.label }}</strong>
        </dd>
      </div>
      <div v-if="outcome.tenantFee">
        <dt>租户账户</dt>
        <dd>{{ outcome.tenantFee.label }}</dd>
      </div>
    </dl>
    <p v-if="customer || !outcome.userCall" class="account-note">{{ outcome.fee.note }}</p>
    <div class="next-step">
      <Lightbulb :size="17" aria-hidden="true" />
      <p>
        <strong>{{ customer ? "下一步" : "处理建议" }}</strong> {{ outcome.action }}
      </p>
    </div>
    <div v-if="outcome.reply" class="reply">
      <div class="reply-heading">
        <h3>给客户的回复</h3>
        <DsButton size="sm" @click="copyReply">
          <component :is="copied ? CircleCheck : Copy" :size="14" aria-hidden="true" />
          {{ copied ? "已复制回复" : "复制回复" }}
        </DsButton>
      </div>
      <p class="reply-text">{{ outcome.reply }}</p>
      <small role="status">{{
        manual
          ? "复制未成功，请选中上方文字手动复制。"
          : copied
            ? "已复制到剪贴板，尚未发送给客户。"
            : "核对客户身份后再发送。回复不含租户成本和内部备注。"
      }}</small>
    </div>
  </section>
</template>
<style scoped>
.outcome {
  background: var(--ds-panel);
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  padding: 20px;
  display: grid;
  gap: 16px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.outcome header,
.reply-heading {
  display: flex;
  align-items: center;
  gap: 12px;
  justify-content: space-between;
  flex-wrap: wrap;
}
.account {
  display: grid;
  gap: 4px;
  text-align: right;
}
h2,
h3,
p,
dl,
dd {
  margin: 0;
}
h2 {
  font-size: 18px;
  color: var(--ds-ink);
  line-height: 1.4;
}
h3 {
  font-size: 14px;
}
.account span,
.usage-summary p,
dt,
small {
  font-size: 12px;
  color: var(--ds-ink-soft);
  line-height: 1.6;
}
.usage-summary p {
  margin-top: 4px;
}
dl {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(172px, 100%), 1fr));
  gap: 10px;
}
dl div {
  padding: 12px 16px;
  border-radius: var(--ds-radius-control);
  background: var(--ds-panel-muted);
  min-width: 0;
}
dd {
  display: flex;
  align-items: center;
  min-height: 26px;
  margin-top: 5px;
  font-size: 15px;
  color: var(--ds-ink);
  font-variant-numeric: tabular-nums;
}
.next-step {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  color: var(--ds-ink-soft);
}
.next-step svg {
  color: var(--ds-accent);
  flex: none;
  margin-top: 3px;
}
.next-step strong {
  color: var(--ds-ink);
  margin-right: 4px;
}
p {
  font-size: 13px;
  line-height: 1.75;
}
.account-note {
  color: var(--ds-ink-soft);
}
.reply {
  border-top: 1px solid var(--ds-line);
  padding-top: 12px;
  display: grid;
  gap: 6px;
}
.reply-text {
  user-select: text;
  white-space: pre-wrap;
  font-size: 14px;
}
@media (max-width: 640px) {
  .outcome {
    padding: 14px;
    gap: 12px;
  }
  .account {
    text-align: left;
  }
  dl {
    grid-template-columns: minmax(0, 1fr);
    gap: 4px;
  }
  dl div {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 10px;
  }
  dt {
    flex: none;
  }
  dd {
    font-size: 14px;
    margin: 0;
  }
}
</style>
