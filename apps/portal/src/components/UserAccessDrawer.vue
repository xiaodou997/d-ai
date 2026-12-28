<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, useId, watch } from "vue";
import { ArrowUpRight, CircleCheck, CircleHelp, CircleAlert, RefreshCw } from "lucide-vue-next";
import { DsButton, DsDrawer, DsSkeleton, DsTabs, DsTag } from "@/shared/ui";
import { checkUserAccess, type AccessKind, type AccessReport, type AccessTarget } from "@/api/userAccessCheck";

const props = defineProps<{ role: "admin" | "tenant"; user: AccessTarget }>();
const emit = defineEmits<{ close: []; groups: []; account: [] }>();
const kind = ref<AccessKind>("chat");
const group = ref("");
const model = ref("");
const choices = ref<string[]>([]);
const groups = ref<NonNullable<AccessReport["groups"]>>([]);
const report = shallowRef<AccessReport>();
const busy = ref(false);
const failure = ref("");
const modelId = useId();
const typing = ref(false);
const manual = computed(() => typing.value || !choices.value.length || !choices.value.includes(model.value));
let reader: AbortController | undefined;
const titles: Record<string, string> = {
  tenant: "租户状态", account: "账号状态", activation: "账号激活", billing: "平台计费",
  tenant_balance: "租户余额", plan: "订阅额度", user_balance: "用户余额",
  groups: "分组权限", model: "模型与接入", price: "模型价格", line: "服务线路",
};
const labels = { ok: "已核对", action: "需要处理", unknown: "暂时查不到" } as const;
const checks = computed(() => report.value?.checks || []);
const problems = computed(() => checks.value.filter(item => item.state !== "ok"));
const passed = computed(() => checks.value.filter(item => item.state === "ok"));
const actionCount = computed(() => problems.value.filter(item => item.state === "action").length);
const summary = computed(() => {
  if (!problems.value.length) return "当前配置未发现异常";
  const unknown = problems.value.length - actionCount.value;
  return [actionCount.value && actionCount.value + " 项需要处理", unknown && unknown + " 项暂时查不到"].filter(Boolean).join(" · ");
});
const settings = computed((): Record<string, [string, string]> => {
  if (props.role === "admin") {
    const tenant = "/admin/organization/tenants/" + encodeURIComponent(props.user.tenantId);
    return {
      tenant: [tenant, "查看租户"], tenant_balance: [tenant, "核对租户账户"],
      billing: ["/admin/overview/operations", "查看运维监控"],
      price: ["/admin/ai/upstreams/pricing", "检查平台价格"],
      line: ["/admin/ai/upstreams/accounts", "查看服务账号"],
      model: [tenant, "核对租户配置"],
    };
  }
  return {
    account: ["/tenant/users/directory", "查看用户状态"],
    tenant_balance: ["/tenant/account", "核对租户账户"],
    model: ["/tenant/ai/models/groups/" + encodeURIComponent(group.value), "查看分组设置"],
    price: ["/tenant/ai/models/prices", "检查模型价格"],
    line: ["/tenant/ai/models/upstreams", "查看模型资源"],
    plan: ["/tenant/ai/plans", "查看套餐"],
  };
});

function clearResult() {
  reader?.abort();
  busy.value = false;
  report.value = undefined;
  failure.value = "";
}

async function run() {
  clearResult();
  if (typing.value && !model.value.trim()) {
    failure.value = "请先输入客户使用的模型名称，或从列表选择。";
    return;
  }
  const active = (reader = new AbortController());
  busy.value = true;
  const query = { kind: kind.value, group_id: group.value || undefined, model: model.value.trim() || undefined };
  try {
    const result = await checkUserAccess(props.role, props.user, query, active.signal);
    if (active.signal.aborted) return;
    if (
      result.user_id !== props.user.userId || result.tenant_id !== props.user.tenantId ||
      result.kind !== query.kind || (query.group_id && result.group_id !== query.group_id) ||
      (query.model && result.model !== query.model) || !result.checks?.length
    ) throw new Error("Unmatched check result");
    if (result.checks.every(item => item.state === "ok") && !result.checks.some(item => item.key === "line")) {
      throw new Error("Incomplete check result");
    }
    group.value = result.group_id;
    model.value = result.model;
    groups.value = result.groups || [];
    choices.value = result.models || [];
    report.value = result;
  } catch (error) {
    if (!active.signal.aborted) {
      failure.value = error instanceof Error && "status" in error && error.status === 404
        ? "当前租户内找不到这个账号，请回用户列表重新核对。"
        : "暂时无法核对这位用户，请稍后重试。";
    }
  } finally {
    if (!active.signal.aborted) busy.value = false;
  }
}

function toggleModelInput() {
  if (manual.value) {
    typing.value = false;
    model.value = choices.value[0];
    void run();
  } else {
    typing.value = true;
    model.value = "";
    clearResult();
  }
}
function selectGroup() {
  typing.value = false;
  model.value = "";
  choices.value = [];
  void run();
}
function changeKind(value: string) {
  kind.value = value === "image" ? "image" : "chat";
  group.value = "";
  selectGroup();
}
watch(() => [props.role, props.user.tenantId, props.user.userId], () => {
  groups.value = [];
  changeKind("chat");
}, { immediate: true });
onBeforeUnmount(() => reader?.abort());
</script>

<template>
  <DsDrawer :open="true" title="开通检查" :subtitle="user.username + ' · ' + (user.tenantName || user.tenantId)" width="620px" @close="emit('close')">
    <div class="access-check">
      <p class="check-id">用户编号 {{ user.userId }}</p>
      <DsTabs :model-value="kind" :tabs="[{key:'chat', label:'工作台对话'}, {key:'image', label:'工作台生图'}]" @update:model-value="changeKind" />
      <div class="scope">
        <label>用户分组
          <select v-model="group" aria-label="用户分组" @change="selectGroup">
            <option value="">自动选择</option>
            <option v-if="group && !groups.some(item => item.id === group)" :value="group" disabled>分组已不可用</option>
            <option v-for="item in groups" :key="item.id" :value="item.id">{{ item.name }}</option>
          </select>
        </label>
        <div class="model-choice">
          <div class="model-title">
            <label :for="modelId">检查模型</label>
            <button v-if="choices.length" type="button" @click="toggleModelInput">{{ manual ? "从列表选择" : "手动输入" }}</button>
          </div>
          <input v-if="manual" :id="modelId" v-model="model" maxlength="256" placeholder="输入完整模型名称" @input="clearResult" @keyup.enter="run" />
          <select v-else :id="modelId" v-model="model" @change="run">
            <option v-for="code in choices" :key="code" :value="code">{{ code }}</option>
          </select>
        </div>
      </div>
      <p class="scope-note">只核对当前分组和模型。如与客户使用的不同，请更换后再看结果。</p>
      <DsSkeleton v-if="busy" :rows="6" />
      <p v-else-if="failure" role="alert">{{ failure }}</p>
      <template v-else-if="report">
        <div class="headline" :class="{ 'has-issues': problems.length }" role="status">
          <CircleAlert v-if="actionCount" :size="18" /><CircleHelp v-else-if="problems.length" :size="18" /><CircleCheck v-else :size="18" />
          <strong>{{ summary }}</strong>
          <time>{{ new Date(report.checked_at).toLocaleTimeString("zh-CN", { hour12: false }) }}</time>
        </div>
        <ul v-if="problems.length" class="items">
          <li v-for="item in problems" :key="item.key">
            <div class="item-title">
              <strong>{{ titles[item.key] }}</strong>
              <DsTag :tone="item.state === 'action' ? 'warning' : 'neutral'">{{ labels[item.state] }}</DsTag>
            </div>
            <p>{{ item.message }}</p>
            <DsButton v-if="item.key === 'groups' && role === 'tenant'" variant="link" size="sm" @click="emit('groups')">核对分组权限</DsButton>
            <DsButton v-else-if="item.key === 'user_balance'" variant="link" size="sm" @click="emit('account')">核对个人账户</DsButton>
            <RouterLink v-else-if="settings[item.key]" :to="settings[item.key][0]" target="_blank" rel="noopener">
              {{ settings[item.key][1] }}<ArrowUpRight :size="13" />
            </RouterLink>
            <p v-else-if="item.key === 'groups'">请租户管理员在用户详情里核对分组策略。</p>
          </li>
        </ul>
        <div v-if="passed.length" class="checked">
          <h3>已核对 · {{ passed.length }}</h3>
          <div v-for="item in passed" :key="item.key" class="passed-row">
            <span><CircleCheck :size="15" />{{ titles[item.key] }}</span>
            <p>{{ item.message }}</p>
          </div>
        </div>
        <p v-if="!checks.some(item => item.key === 'line')" class="hint">还有未完成的检查。请先处理上面的问题，再核对模型价格和线路。</p>
      </template>
      <p v-else class="hint">模型已更改，请点击下方按钮重新检查。</p>
    </div>
    <template #footer>
      <div class="check-footer">
        <span>只读检查，不产生费用。未实际生成内容，也未检查个人 API 密钥。</span>
        <DsButton variant="primary" :disabled="busy" @click="run"><RefreshCw :size="15" />{{ busy ? "正在检查" : failure ? "重试" : "重新检查" }}</DsButton>
      </div>
    </template>
  </DsDrawer>
</template>

<style scoped>
.access-check { display: grid; gap: 14px; grid-template-columns: minmax(0, 1fr); color: var(--ds-ink); font-size: 13px; overflow-wrap: anywhere; }
.access-check p, .access-check h3 { margin: 0; line-height: 1.65; }
.check-id, .scope-note, .check-footer, .hint { color: var(--ds-muted); font-size: 12px; line-height: 1.6; }
.scope { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 3fr); gap: 12px; }
.model-title { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
.model-title button { background: transparent; border: 0; padding: 0; font-size: 12px; color: var(--ds-accent); cursor: pointer; }
.scope label, .model-choice { display: grid; gap: 6px; min-width: 0; font-weight: 550; }
.scope input, .scope select { width: 100%; min-width: 0; height: 36px; padding: 0 9px; font: inherit; font-weight: 400; color: var(--ds-ink); background: var(--ds-panel); border: 1px solid var(--ds-line); border-radius: var(--ds-radius-control); }
.scope input:focus-visible, .scope select:focus-visible { outline: 2px solid var(--ds-accent); }
.scope-note { margin-top: -7px; }
.headline, .item-title, .passed-row span, .check-footer, .items a { display: flex; align-items: center; gap: 8px; }
.headline { border-radius: var(--ds-radius-control); padding: 12px; background: var(--ds-panel-muted); }
.headline svg, .passed-row svg { color: var(--ds-positive); flex-shrink: 0; }
.headline.has-issues svg { color: var(--ds-warning); }
.headline time { margin-left: auto; font-size: 12px; color: var(--ds-muted); }
.items { padding: 0; margin: 0; list-style: none; display: grid; gap: 10px; }
.items li { padding: 12px 14px; border: 1px solid var(--ds-line); border-radius: var(--ds-radius-panel); }
.items li p { margin-top: 6px; }
.items a { color: var(--ds-accent); width: fit-content; font-weight: 550; font-size: 12px; margin-top: 6px; }
.checked h3 { font-size: 13px; margin-bottom: 4px; }
.passed-row { display: grid; grid-template-columns: 120px minmax(0, 1fr); align-items: baseline; padding: 9px 0; border-bottom: 1px solid var(--ds-line); }
.passed-row p { color: var(--ds-ink-soft); }
.check-footer { justify-content: space-between; gap: 12px; width: 100%; }
.check-footer > :last-child { flex-shrink: 0; }
[role="alert"] { color: var(--ds-danger); }
@media(max-width: 520px) {
  .scope { grid-template-columns: 1fr; }
  .passed-row { grid-template-columns: 1fr; gap: 3px; }
}
</style>
