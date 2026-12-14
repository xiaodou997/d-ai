<script setup lang="ts">
import { computed, reactive, shallowRef, useId, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { ChevronDown } from 'lucide-vue-next'

import { aiAdminApi } from '@/api/aiAdmin'
import type { AccountDTO, AccountWriteRequest, UpstreamAccountEndpointWriteRequest } from '@/api/types/ai'
import { DsNumberInput } from '@/shared/ui'
import type { PriceBookRecord } from '@/features/ai/price-books/pricingTypes'
import { firstActivePriceBookId } from '@/features/ai/price-books/priceBookSelection'
import { endpointAuthSchemeOptions, upstreamAPIFormatLabel, upstreamAPIFormatOptions } from '../constants'
import KeyValueEditor from './KeyValueEditor.vue'

const props = withDefaults(defineProps<{
  modelValue: boolean
  account?: AccountDTO | null
  priceBooks?: PriceBookRecord[]
}>(), {
  account: null,
  priceBooks: () => []
})

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: [account: AccountDTO]
}>()

type EndpointDraft = Omit<UpstreamAccountEndpointWriteRequest, 'extra_headers'> & {
  id?: string
  extra_headers?: Record<string, unknown>
}

interface AccountForm {
  name: string
  description: string
  tenant_display_name: string
  tenant_access_mode: 'public' | 'restricted'
  api_key: string
  endpoint: EndpointDraft
  concurrency_limit: number | null
  price_book_id: string
  tenant_multiplier: number | null
}

const submitting = shallowRef(false)
const concurrencyId = useId()
const multiplierId = useId()
const isEditing = computed(() => Boolean(props.account?.id))
const invalidEndpointCount = computed(() => isEditing.value && props.account?.endpoints?.length !== 1)
const activePriceBookId = computed(() => firstActivePriceBookId(props.priceBooks))

function blankEndpoint(): EndpointDraft {
  return {
    api_format: 'openai_responses',
    base_url: '',
    path_override: '',
    auth_scheme: 'format_default',
    auth_header: '',
    extra_headers: {},
    status: 'active'
  }
}

function blankAccount(): AccountForm {
  return {
    name: '', description: '', tenant_display_name: '', tenant_access_mode: 'public', api_key: '',
    endpoint: blankEndpoint(), concurrency_limit: null, price_book_id: activePriceBookId.value, tenant_multiplier: 1
  }
}

const form = reactive<AccountForm>(blankAccount())

function resetForm() {
  const account = props.account
  if (!account) {
    Object.assign(form, blankAccount())
    return
  }
  Object.assign(form, blankAccount(), {
    name: account.name,
    description: account.description || '',
    tenant_display_name: account.tenant_display_name || account.name,
    tenant_access_mode: account.tenant_access_mode || 'public',
    api_key: '',
    endpoint: account.endpoints?.length === 1 ? {
      ...account.endpoints[0],
      extra_headers: { ...account.endpoints[0]?.extra_headers as Record<string, unknown> }
    } : blankEndpoint(),
    concurrency_limit: account.concurrency_limit ?? null,
    price_book_id: account.price_book_id || '',
    tenant_multiplier: account.tenant_multiplier ?? null
  })
}

watch(() => props.modelValue, (open) => {
  if (!open) return
  resetForm()
}, { immediate: true })
watch(activePriceBookId, (id) => {
  if (props.modelValue && !isEditing.value && !form.price_book_id) form.price_book_id = id
})

function endpointPayload(endpoint: EndpointDraft): UpstreamAccountEndpointWriteRequest & { id?: string } {
  return {
    ...(endpoint.id ? { id: endpoint.id } : {}),
    api_format: endpoint.api_format,
    base_url: endpoint.base_url.trim(),
    path_override: endpoint.path_override?.trim() || undefined,
    auth_scheme: endpoint.auth_scheme || 'format_default',
    auth_header: endpoint.auth_scheme === 'custom_header' ? endpoint.auth_header?.trim() : undefined,
    extra_headers: endpoint.extra_headers && Object.keys(endpoint.extra_headers).length ? endpoint.extra_headers : undefined,
    status: endpoint.status || 'active'
  }
}

function validateEndpoint() {
  if (invalidEndpointCount.value) {
    ElMessage.warning('账号应对应一个端点，请刷新页面后重试')
    return false
  }
  const endpoint = form.endpoint
  if (!endpoint.base_url.trim()) {
    ElMessage.warning(`请填写 ${upstreamAPIFormatLabel(endpoint.api_format)} 的 Base URL`)
    return false
  }
  if (endpoint.auth_scheme === 'custom_header' && !endpoint.auth_header?.trim()) {
    ElMessage.warning('自定义认证方式必须填写请求头名称')
    return false
  }
  return true
}

function payload(): AccountWriteRequest {
  const value: AccountWriteRequest = {
    name: form.name.trim(),
    description: form.description.trim(),
    tenant_display_name: form.tenant_display_name.trim() || form.name.trim(),
    tenant_access_mode: form.tenant_access_mode,
    concurrency_limit: form.concurrency_limit ?? null,
    price_book_id: form.price_book_id || undefined,
    tenant_multiplier: form.tenant_multiplier ?? undefined
  }
  value.endpoints = [endpointPayload(form.endpoint)]
  if (form.api_key.trim()) value.api_key = form.api_key.trim()
  return value
}

async function submit() {
  if (submitting.value) return
  if (!form.name.trim()) { ElMessage.warning('请填写账号名称'); return }
  if (!isEditing.value && !form.api_key.trim()) { ElMessage.warning('请填写上游 API key'); return }
  if (!validateEndpoint()) return
  if (props.account?.status === 'active' && form.endpoint.status !== 'active') {
    ElMessage.warning('启用账号的请求端点必须启用')
    return
  }
  submitting.value = true
  try {
    const saved = isEditing.value
      ? await aiAdminApi.updateUpstreamAccount(props.account!.id, payload())
      : await aiAdminApi.createUpstreamAccount(payload())
    ElMessage.success(isEditing.value ? '账号已更新' : '账号已创建')
    emit('update:modelValue', false)
    emit('saved', saved)
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '保存失败')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <el-dialog
    class="upstream-connection-dialog"
    :model-value="modelValue"
    :title="isEditing ? '编辑上游连接' : '新增上游账号'"
    width="680px"
    align-center
    destroy-on-close
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-form class="connection-form" label-position="top" @submit.prevent>
      <el-alert v-if="invalidEndpointCount" title="账号应对应一个端点，请刷新页面后重试" type="warning" :closable="false" />
      <section class="connection-section">
        <h3>连接配置</h3>
        <div class="connection-grid">
          <el-form-item label="名称" required>
            <el-input v-model="form.name" placeholder="如 OpenAI 官方 / 某中转" />
          </el-form-item>
          <el-form-item label="API 格式" required>
            <el-select v-model="form.endpoint.api_format" class="w-full">
              <el-option v-for="option in upstreamAPIFormatOptions" :key="option.value" :label="option.label" :value="option.value" />
            </el-select>
          </el-form-item>
          <el-form-item class="connection-grid__wide" label="Base URL" required>
            <el-input v-model="form.endpoint.base_url" placeholder="https://api.example.com" />
            <p v-if="!isEditing" class="hint">填写上游基础地址，系统会按 API 格式拼接请求路径。</p>
          </el-form-item>
          <el-form-item class="connection-grid__wide" label="API Key" :required="!isEditing">
            <el-input
              v-model="form.api_key"
              type="password"
              show-password
              autocomplete="new-password"
              :placeholder="isEditing ? '留空不改；密文存储' : '输入上游 API Key（密文存储）'"
            />
          </el-form-item>
        </div>
        <details class="connection-advanced">
          <summary>
            高级连接设置
            <ChevronDown :size="16" aria-hidden="true" />
          </summary>
          <div class="connection-grid connection-advanced__fields">
            <el-form-item label="认证方式">
              <el-select v-model="form.endpoint.auth_scheme" class="w-full">
                <el-option v-for="option in endpointAuthSchemeOptions" :key="option.value" :label="option.label" :value="option.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="端点状态">
              <el-switch v-model="form.endpoint.status" aria-label="端点状态" active-value="active" inactive-value="disabled" active-text="启用" inactive-text="停用" />
            </el-form-item>
            <el-form-item v-if="form.endpoint.auth_scheme === 'custom_header'" class="connection-grid__wide" label="认证请求头" required>
              <el-input v-model="form.endpoint.auth_header" placeholder="如 X-API-Key" />
            </el-form-item>
            <el-form-item class="connection-grid__wide" label="路径覆盖">
              <el-input v-model="form.endpoint.path_override" placeholder="留空使用该 API 格式的默认路径" />
            </el-form-item>
            <el-form-item class="connection-grid__wide" label="附加请求头">
              <KeyValueEditor v-model="form.endpoint.extra_headers" />
              <p v-if="isEditing" class="hint">保留 ***REDACTED*** 可沿用原有敏感值。</p>
            </el-form-item>
          </div>
        </details>
      </section>

      <component :is="isEditing ? 'div' : 'details'" :class="{ 'connection-advanced': !isEditing }">
        <summary v-if="!isEditing">
          租户、计费与并发（可选）
          <ChevronDown :size="16" aria-hidden="true" />
        </summary>
        <div class="connection-options" :class="{ 'connection-advanced__fields': !isEditing }">
          <section class="connection-section">
            <h3>租户展示</h3>
            <div class="connection-grid">
              <el-form-item label="展示名称" :required="isEditing">
                <el-input v-model="form.tenant_display_name" :placeholder="isEditing ? '租户目录中显示的名称' : '默认使用账号名称'" />
              </el-form-item>
              <el-form-item label="租户专属">
                <el-switch v-model="form.tenant_access_mode" aria-label="租户专属" active-value="restricted" inactive-value="public" active-text="开启" inactive-text="关闭" />
              </el-form-item>
              <el-form-item class="connection-grid__wide" label="描述">
                <el-input v-model="form.description" type="textarea" :rows="2" maxlength="200" show-word-limit placeholder="给租户展示的一句话说明（可选）" />
              </el-form-item>
            </div>
          </section>

          <section class="connection-section">
            <h3>计费与并发</h3>
            <div class="connection-grid connection-grid--three">
              <el-form-item label="价格表">
                <el-select v-model="form.price_book_id" clearable class="w-full" :placeholder="activePriceBookId ? '该账号成本基准' : '暂无启用价格表'">
                  <el-option v-for="book in priceBooks" :key="book.id" :label="book.name" :value="book.id" />
                </el-select>
              </el-form-item>
              <el-form-item label="租户倍率" :for="multiplierId">
                <DsNumberInput :id="multiplierId" v-model="form.tenant_multiplier" :min="0" :step="0.1" :precision="4" :aria-describedby="`${multiplierId}-hint`" />
                <p :id="`${multiplierId}-hint`" class="hint">租户扣费 = 价格表金额 × 租户倍率，默认 1。</p>
              </el-form-item>
              <el-form-item label="最大并发数" :for="concurrencyId">
                <DsNumberInput :id="concurrencyId" v-model="form.concurrency_limit" :min="1" :step="1" allow-empty :aria-describedby="`${concurrencyId}-hint`" />
                <p :id="`${concurrencyId}-hint`" class="hint">留空表示不限制同时进行的上游请求数。</p>
              </el-form-item>
            </div>
          </section>
        </div>
      </component>
      <p v-if="!isEditing" class="hint">新账号默认停用，配置模型后可在账号详情启用。</p>
    </el-form>
    <template #footer>
      <div class="connection-actions">
        <el-button @click="emit('update:modelValue', false)">取消</el-button>
        <el-button type="primary" :loading="submitting" :disabled="invalidEndpointCount" @click="submit">
          {{ isEditing ? '保存' : '创建并配置模型' }}
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>

<style scoped>
:global(.el-dialog.upstream-connection-dialog) { align-self: center; }

.connection-form,
.connection-options {
  display: grid;
  gap: 16px;
  grid-template-columns: minmax(0, 1fr);
}

.connection-form { padding: 0 4px 4px; }

.connection-section {
  padding-top: 16px;
  border-top: 1px solid var(--ds-line);
}

.connection-section h3 {
  margin: 0 0 12px;
  color: var(--ds-ink);
  font-size: 14px;
  font-weight: 600;
}

.connection-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 16px;
}

.connection-grid--three { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.connection-grid__wide { grid-column: 1 / -1; }
.connection-form :deep(.el-form-item) { margin-bottom: 0; }
.connection-form :deep(.el-form-item__label) { margin-bottom: 6px; line-height: 1.4; }
.connection-form :deep(.el-form-item__content) { gap: 6px; }
.connection-form :deep(.el-select__wrapper) { min-height: var(--ds-control-height-md); }

.hint {
  width: 100%;
  margin: 0;
  color: var(--ds-muted);
  font-size: 12px;
  line-height: 1.5;
}

.connection-advanced {
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-control);
  background: var(--ds-panel-muted);
}

.connection-section > .connection-advanced { margin-top: 14px; }
.connection-advanced .connection-section:first-child { padding-top: 0; border-top: 0; }

.connection-advanced summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  list-style: none;
  padding: 10px 12px;
  color: var(--ds-ink);
  font-weight: 600;
  cursor: pointer;
}

.connection-advanced summary::-webkit-details-marker { display: none; }
.connection-advanced summary:focus-visible { outline: 2px solid var(--ds-accent); outline-offset: -2px; }
.connection-advanced[open] summary svg { transform: rotate(180deg); }

.connection-advanced__fields {
  padding: 12px;
  border-top: 1px solid var(--ds-line);
}

.connection-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  width: 100%;
  padding-top: 12px;
  border-top: 1px solid var(--ds-line);
}

.connection-actions :deep(.el-button + .el-button) { margin-left: 0; }

@media (max-width: 560px) {
  .connection-grid { grid-template-columns: minmax(0, 1fr); }
}
</style>
