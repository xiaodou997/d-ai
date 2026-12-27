<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, shallowRef, watch } from "vue";
import { ElMessage } from "element-plus";
import type { FormInstance, FormRules } from "element-plus";

import { aiTenantApi } from "@/api/aiTenant";
import { platformTenantApi } from "@/api/platformTenant";
import type { TenantAiLimitPolicy } from "@/api/types/aiTenant";
import type { EndUserItem } from "@/api/types/platformTenant";

const props = defineProps<{
  open: boolean;
  user: EndUserItem | null;
}>();

const emit = defineEmits<{
  close: [];
  saved: [];
}>();

const formRef = ref<FormInstance>();
const loading = ref(false);
const saving = ref(false);
const form = reactive<{
  email: string;
  phone: string;
  internalNote: string;
  concurrencyLimit: number | null;
}>({
  email: "",
  phone: "",
  internalNote: "",
  concurrencyLimit: null,
});

const rules: FormRules = {
  email: [{ type: "email", message: "请输入有效的邮箱地址", trigger: "blur" }],
  phone: [{ max: 32, message: "手机号不能超过 32 个字符", trigger: "blur" }],
  internalNote: [{ max: 500, message: "内部备注不能超过 500 个字符", trigger: "blur" }],
};

let generation = 0;
const limit = shallowRef<TenantAiLimitPolicy | null>(null);
const limitError = ref("");
const resumeLimit = ref(false);
const originalLimit = computed(() => limit.value?.concurrency_limit || null);
watch(resumeLimit, (enabled) => {
  if (!enabled && limit.value?.status === "disabled") form.concurrencyLimit = originalLimit.value;
});
const contactPatch = computed(() => {
  const fields: { email?: string; phone?: string; internalNote?: string } = {};
  for (const field of ["email", "phone", "internalNote"] as const) {
    const value = form[field].trim();
    if (value !== (props.user?.[field] ?? "").trim()) fields[field] = value;
  }
  return fields;
});
const contactChanged = computed(() => Object.keys(contactPatch.value).length > 0);
const limitChanged = computed(
  () =>
    !loading.value &&
    !limitError.value &&
    (limit.value?.status !== "disabled" || resumeLimit.value) &&
    ((form.concurrencyLimit ?? null) !== originalLimit.value || resumeLimit.value),
);
const hasChanges = computed(() => contactChanged.value || limitChanged.value);

function resetForm() {
  form.email = props.user?.email ?? "";
  form.phone = props.user?.phone ?? "";
  form.internalNote = props.user?.internalNote ?? "";
  form.concurrencyLimit = null;
  resumeLimit.value = false;
  limit.value = null;
  limitError.value = "";
  formRef.value?.clearValidate();
}

async function readLimit(userId: string) {
  const { items } = await aiTenantApi.listUserLimitPolicies(userId);
  const current = items[0];
  if (
    items.length > 1 ||
    (current &&
      (current.scope_type !== "user" ||
        current.scope_id !== userId ||
        (current.concurrency_limit != null &&
          (!Number.isSafeInteger(current.concurrency_limit) || current.concurrency_limit < 0))))
  ) {
    throw new Error("Unexpected policy");
  }
  return current ?? null;
}

function isCurrent(version: number, userId: string) {
  return props.open && props.user?.userId === userId && generation === version;
}

async function loadConcurrency() {
  const userId = props.user?.userId;
  if (!props.open || !userId || saving.value || loading.value) return;
  const version = generation;
  loading.value = true;
  limitError.value = "";
  resumeLimit.value = false;
  try {
    const policy = await readLimit(userId);
    if (!isCurrent(version, userId)) return;
    limit.value = policy;
    form.concurrencyLimit = originalLimit.value;
  } catch {
    if (isCurrent(version, userId)) limitError.value = "暂时查不到使用上限。仍可修改资料，原有上限会保留。";
  } finally {
    if (isCurrent(version, userId)) loading.value = false;
  }
}

async function submit() {
  const userId = props.user?.userId;
  if (!userId || !props.open || saving.value || !hasChanges.value) return;
  const version = generation;
  const patch = contactPatch.value;
  const writeContact = contactChanged.value;
  const writeLimit = limitChanged.value;
  const requested = form.concurrencyLimit ?? null;
  if (
    writeLimit &&
    requested !== null &&
    (!Number.isSafeInteger(requested) || requested < 1 || requested > 2147483647)
  ) {
    ElMessage.warning("使用上限应为大于零的整数。");
    return;
  }
  saving.value = true;
  let contactSaved = false;
  try {
    if (writeContact && !(await formRef.value?.validate().catch(() => false))) return;
    if (!isCurrent(version, userId)) return;
    if (writeLimit) {
      try {
        const current = await readLimit(userId);
        if (!isCurrent(version, userId)) return;
        if (
          current?.id !== limit.value?.id ||
          current?.status !== limit.value?.status ||
          current?.updated_at !== limit.value?.updated_at ||
          current?.concurrency_limit !== limit.value?.concurrency_limit
        ) {
          limitError.value = "使用上限已变化，本次没有保存。请重新读取并核对。";
          return;
        }
      } catch {
        if (isCurrent(version, userId)) limitError.value = "无法核对最新上限，本次没有保存。请重新读取。";
        return;
      }
    }
    if (writeContact) {
      await platformTenantApi.updateEndUser(userId, patch);
      if (!isCurrent(version, userId)) return;
      contactSaved = true;
    }
    if (writeLimit) {
      await aiTenantApi.upsertUserLimitPolicy(userId, { concurrency_limit: requested, status: "active" });
      if (!isCurrent(version, userId)) return;
    }
    ElMessage.success(
      writeContact ? (writeLimit ? "用户资料和使用上限已保存" : "用户资料已保存") : "使用上限已保存",
    );
    emit("saved");
    emit("close");
  } catch {
    if (!isCurrent(version, userId)) return;
    if (contactSaved) {
      ElMessage.warning("资料已保存，使用上限结果待核实。请查看最新资料后再处理。");
      emit("saved");
      emit("close");
    } else if (!writeContact && writeLimit) {
      limitError.value = "暂时无法确认上限是否保存，请重新读取后核对。";
    } else {
      ElMessage.error("暂时无法确认资料保存结果，请关闭后刷新核对。");
    }
  } finally {
    if (generation === version) saving.value = false;
  }
}

watch(
  () => [props.open, props.user?.userId] as const,
  ([open, userId]) => {
    generation += 1;
    loading.value = saving.value = false;
    if (!open || !userId) return;
    resetForm();
    void loadConcurrency();
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  generation += 1;
});
</script>

<template>
  <el-dialog
    v-if="open"
    :model-value="true"
    :title="user ? `编辑用户 · ${user.username}` : '编辑用户'"
    width="min(560px, calc(100vw - 32px))"
    append-to-body
    destroy-on-close
    :close-on-click-modal="false"
    :show-close="!saving"
    :close-on-press-escape="!saving"
    @close="!saving && emit('close')"
  >
    <el-form ref="formRef" :disabled="saving" :model="form" :rules="rules" label-position="top">
      <div class="user-edit-dialog__grid">
        <el-form-item label="邮箱" prop="email">
          <el-input v-model="form.email" placeholder="未填写" clearable />
        </el-form-item>
        <el-form-item label="手机号" prop="phone">
          <el-input v-model="form.phone" placeholder="未填写" clearable maxlength="32" />
        </el-form-item>
      </div>

      <el-form-item label="内部备注" prop="internalNote">
        <el-input
          v-model="form.internalNote"
          type="textarea"
          :rows="3"
          maxlength="500"
          show-word-limit
          placeholder="仅租户内部可见"
        />
      </el-form-item>

      <p v-if="loading" role="status" class="edit-hint">正在查询使用上限…</p>
      <div v-else-if="limitError" role="alert" class="edit-hint">
        {{ limitError }}
        <el-button link type="primary" @click="loadConcurrency">重新读取上限</el-button>
      </div>
      <template v-else>
        <el-checkbox v-if="limit?.status === 'disabled'" v-model="resumeLimit"
          >重新启用这名用户的使用上限</el-checkbox
        >
        <el-form-item label="同时可进行的请求数">
          <el-input-number
            v-model="form.concurrencyLimit"
            :disabled="limit?.status === 'disabled' && !resumeLimit"
            :min="1"
            :step="1"
            :controls="false"
            placeholder="留空不单独设置上限"
            class="user-edit-dialog__number"
          />
        </el-form-item>
        <p class="edit-hint">例如填 3，表示这名用户最多同时进行 3 次请求。其他服务限制仍然生效。</p>
        <p v-if="limitChanged" class="edit-hint" role="status">
          将从「{{ limit?.status === "disabled" ? "已停用" : (originalLimit ?? "未单独设置") }}」改为「{{
            form.concurrencyLimit ?? "未单独设置"
          }}」。
        </p>
      </template>
    </el-form>

    <template #footer>
      <el-button :disabled="saving" @click="emit('close')">取消</el-button>
      <el-button type="primary" :disabled="!hasChanges" :loading="saving" @click="submit">{{
        limitError ? "仅保存资料" : "保存"
      }}</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.edit-hint {
  margin: 4px 0 0;
  color: var(--ds-ink-soft);
  font-size: 13px;
  line-height: 1.6;
}
.edit-hint[role="alert"] {
  color: var(--ds-warning);
}
.user-edit-dialog__grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

.user-edit-dialog__number {
  width: 100%;
}

@media (max-width: 640px) {
  .user-edit-dialog__grid {
    grid-template-columns: 1fr;
  }
}
</style>
