<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from "vue";
import { ElMessage } from "element-plus";
import { aiTenantApi } from "@/api/aiTenant";
import { DsButton, DsInput } from "@/shared/ui";
import { formatUnitPriceUSD } from "@/shared/currency";
import UserPricingGroupsPanel from "./user-pricing/components/UserPricingGroupsPanel.vue";
import { formatMultiplier } from "./user-pricing/presentation";
import { modeOf, parseRate, policyEffect, policyRows, samePolicy, type GroupMode } from "./user-pricing/policy";
import type { UserGroupPolicyRow, UserPolicyTarget } from "./model";

const props = defineProps<{ open: boolean; user: UserPolicyTarget | null }>();
const emit = defineEmits<{ close: []; changed: [] }>();
const loading = ref(false);
const saving = ref(false);
const issue = ref("");
const rows = shallowRef<UserGroupPolicyRow[]>([]);
const selected = shallowRef<UserGroupPolicyRow | null>(null);
const mode = ref<GroupMode>("inherit");
const rate = ref("");
let generation = 0;
const title = computed(() => "分组策略 · " + (props.user?.username || props.user?.userId || "用户"));
const draft = computed<UserGroupPolicyRow | null>(() => {
  if (!selected.value) return null;
  const multiplier = mode.value === "custom" ? parseRate(rate.value) : null;
  if (mode.value === "custom" && multiplier === null) return null;
  return { ...selected.value, user_bound: mode.value !== "inherit", user_multiplier_override: multiplier };
});
const result = computed(() => (draft.value ? policyEffect(draft.value) : null));
const changed = computed(() => !!selected.value && !!draft.value && !samePolicy(selected.value, draft.value));

async function readPolicy(userId: string) {
  const [groups, bindings] = await Promise.all([
    aiTenantApi.listMyGroups(),
    aiTenantApi.listUserGroups(userId),
  ]);
  return policyRows(groups.items, bindings.items);
}
function current(version: number, userId: string) {
  return generation === version && props.open && props.user?.userId === userId;
}
async function loadPolicy() {
  const userId = props.user?.userId;
  if (!props.open || !userId || saving.value) return;
  const version = ++generation;
  loading.value = true;
  selected.value = null;
  rows.value = [];
  issue.value = "";
  try {
    const data = await readPolicy(userId);
    if (current(version, userId)) rows.value = data;
  } catch {
    if (current(version, userId)) issue.value = "暂时无法核对分组和用户权限，请重新读取。";
  } finally {
    if (current(version, userId)) loading.value = false;
  }
}
function review(group: UserGroupPolicyRow) {
  if (loading.value || saving.value || issue.value || !rows.value.includes(group)) return;
  selected.value = group;
  mode.value = modeOf(group);
  rate.value = String(group.user_multiplier_override ?? group.default_user_multiplier);
}
async function save() {
  const userId = props.user?.userId;
  const original = selected.value;
  const target = draft.value;
  const version = generation;
  if (
    !userId ||
    !original ||
    !target ||
    !changed.value ||
    saving.value ||
    loading.value ||
    issue.value ||
    !props.open
  )
    return;
  saving.value = true;
  let started = false;
  try {
    const latest = (await readPolicy(userId)).find((item) => item.id === original.id);
    if (!current(version, userId)) return;
    if (!latest || !samePolicy(latest, original)) {
      issue.value = "分组或用户设置已经变化，本次没有提交。请重新读取后核对。";
      return;
    }
    started = true;
    if (target.user_bound) {
      await aiTenantApi.upsertUserGroup(userId, target.id, {
        multiplier_override: target.user_multiplier_override,
      });
    } else {
      await aiTenantApi.deleteUserGroup(userId, target.id);
    }
    if (!current(version, userId)) return;
    const saved = await readPolicy(userId);
    if (!current(version, userId)) return;
    const actual = saved.find((row) => row.id === target.id);
    if (!actual || !samePolicy(actual, target)) {
      issue.value = "最新记录与刚才的设置不一致，请核对分组，不要重复保存。";
      return;
    }
    rows.value = saved;
    selected.value = null;
    ElMessage.success("已核对「" + actual.name + "」的用户设置");
  } catch {
    if (!current(version, userId)) return;
    issue.value = started
      ? "暂时无法确认保存结果，请先重新读取，不要重复提交。"
      : "暂时无法核对最新设置，本次没有提交。请重新读取。";
  } finally {
    if (current(version, userId)) {
      saving.value = false;
      if (started) emit("changed");
    }
  }
}
watch(
  () => [props.open, props.user?.userId] as const,
  ([open, userId]) => {
    generation++;
    saving.value = false;
    loading.value = false;
    issue.value = "";
    selected.value = null;
    rows.value = [];
    if (open && userId) void loadPolicy();
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  generation++;
});
</script>

<template>
  <el-dialog
    v-if="open"
    :model-value="true"
    :title="title"
    width="min(740px, calc(100vw - 32px))"
    append-to-body
    :close-on-click-modal="false"
    :close-on-press-escape="!saving"
    :show-close="!saving"
    destroy-on-close
    @close="!saving && emit('close')"
  >
    <div v-if="issue" class="policy-error" role="alert">{{ issue }}</div>
    <div v-else-if="selected" class="policy-editor">
      <header>
        <h3>{{ selected.name }}</h3>
        <p>当前 · {{ policyEffect(selected).label }} · {{ selected.user_bound ? "单独设置" : "跟随默认" }}</p>
      </header>
      <fieldset :disabled="saving">
        <legend>对这名用户怎么设置</legend>
        <label :class="{ chosen: mode === 'inherit' }">
          <input type="radio" value="inherit" v-model="mode" name="groupMode" />
          <span
            >跟随分组默认设置<small
              >{{
                selected.user_default_visible
                  ? "默认开放 · " + formatMultiplier(selected.default_user_multiplier)
                  : "默认不开放"
              }}。清除该用户的单独设置。</small
            ></span
          >
        </label>
        <label :class="{ chosen: mode === 'bind' }">
          <input type="radio" value="bind" v-model="mode" name="groupMode" />
          <span
            >单独开放，跟随默认倍率<small
              >目前为 {{ formatMultiplier(selected.default_user_multiplier) }}，随分组默认倍率一起变化。</small
            ></span
          >
        </label>
        <label :class="{ chosen: mode === 'custom' }">
          <input type="radio" value="custom" v-model="mode" name="groupMode" />
          <span>单独开放，指定扣费倍率<small>仅这名用户使用指定的倍率。</small></span>
        </label>
      </fieldset>
      <div v-if="mode === 'custom'" class="policy-rate">
        <DsInput
          v-model="rate"
          inputmode="decimal"
          aria-label="用户扣费倍率"
          :disabled="saving"
          placeholder="例如 1.2"
          :error="draft ? '' : '请填写 0 至 999999.9999 之间的数，最多四位小数'"
        />
      </div>
      <div v-if="result" class="policy-result" aria-live="polite">
        <strong>保存后 · {{ result.label }}</strong>
        <p>{{ result.description }}</p>
        <p v-if="result.multiplier !== null">
          以分组原价 $1.00 为例，按此倍率计算为
          {{ formatUnitPriceUSD(result.multiplier) }}。实际费用还取决于用量、模型价格和订阅。
        </p>
        <p v-if="result.multiplier === 0" class="policy-error">
          已选零倍率。请确认确实要使用零倍率，租户仍可能承担费用。
        </p>
        <p v-if="mode === 'inherit' && selected.user_bound && selected.user_multiplier_override !== null">
          原来的专属倍率 {{ formatMultiplier(selected.user_multiplier_override) }} 会一并清除。
        </p>
      </div>
    </div>
    <UserPricingGroupsPanel v-else :loading="loading" :rows="rows" @review="review" />
    <template #footer>
      <div class="policy-actions">
        <DsButton v-if="selected && !issue" :disabled="saving" @click="selected = null">取消修改</DsButton>
        <DsButton v-else @click="emit('close')">关闭</DsButton>
        <DsButton v-if="issue" variant="primary" @click="loadPolicy">重新读取</DsButton>
        <DsButton
          v-else-if="selected"
          :disabled="!changed || saving"
          :loading="saving"
          variant="primary"
          @click="save"
          >{{ saving ? "正在核对" : "确认保存" }}</DsButton
        >
      </div>
    </template>
  </el-dialog>
</template>
<style scoped>
.policy-editor {
  display: grid;
  gap: 15px;
  font-size: 14px;
  line-height: 1.6;
  overflow-wrap: anywhere;
  color: var(--ds-ink);
}
.policy-editor h3,
.policy-editor p {
  margin: 0;
}
.policy-editor h3 {
  font-weight: 600;
  font-size: 16px;
}
.policy-editor small,
.policy-editor p {
  display: block;
  color: var(--ds-ink-soft);
  font-size: 13px;
}
.policy-editor fieldset {
  display: grid;
  gap: 8px;
  min-width: 0;
  border: 0;
  padding: 0;
  margin: 0;
}
.policy-editor legend {
  font-weight: 600;
  padding: 0 0 6px;
}
.policy-editor label {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 12px;
  cursor: pointer;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-control);
}
.policy-editor label.chosen {
  border-color: var(--ds-accent);
  background: var(--ds-accent-soft);
}
.policy-editor input[type="radio"] {
  flex: none;
  margin: 4px 0 0;
  width: 15px;
  height: 15px;
  accent-color: var(--ds-accent);
}
.policy-rate {
  min-width: 0;
}
.policy-result {
  display: grid;
  gap: 5px;
  padding: 12px 14px;
  border-radius: var(--ds-radius-control);
  background: var(--ds-panel-muted);
}
.policy-error,
.policy-editor p.policy-error {
  color: var(--ds-danger);
  line-height: 1.6;
}
.policy-actions {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  justify-content: flex-end;
}
</style>
