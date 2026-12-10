<script setup lang="ts">
import { computed, onMounted, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowLeft, Delete, Edit, MoreFilled, VideoPlay } from '@element-plus/icons-vue'
import { Database } from 'lucide-vue-next'

import { aiAdminApi } from '@/api/aiAdmin'
import type { AccountDTO } from '@/api/types/ai'
import { PortalContentCard, PortalPagePanel } from '@/platform'
import { DsEmpty, DsTabs, DsTag } from '@/shared/ui'
import { formatMultiplier } from '@/platform/ai/utils'
import type { PriceBookRecord } from '@/features/ai/price-books/pricingTypes'
import UpstreamModelBindingsPanel from '@/features/ai/upstream-model-bindings/UpstreamModelBindingsPanel.vue'
import UpstreamStabilityPanel from '@/features/ai/upstream-stability/UpstreamStabilityPanel.vue'
import type { Stability, StabilityWindow } from '@/features/ai/upstream-stability/api'
import UpstreamAccountEditorDialog from './components/UpstreamAccountEditorDialog.vue'
import UpstreamAccountTestDialog from './components/UpstreamAccountTestDialog.vue'
import UpstreamAccountStatusControl from './components/UpstreamAccountStatusControl.vue'
import { upstreamAccountStatusLabel, upstreamAccountStatusTagType } from './components/status'
import { endpointAuthSchemeOptions, upstreamAPIFormatLabel } from './constants'
import { availabilityLabels, availabilityTone, endpointSuccessRates, probeLabel, recentAttemptLabel, successRateLabel, successRateTitle } from './presentation'

const route = useRoute()
const router = useRouter()
const accountId = computed(() => String(route.params.accountId || ''))
const accounts = shallowRef<AccountDTO[]>([])
const priceBooks = shallowRef<PriceBookRecord[]>([])
const loading = shallowRef(true)
const loadError = shallowRef('')
const runtimeSnapshot = shallowRef<Stability | null>(null)
const runtimeError = shallowRef('')
const account = computed(() => accounts.value.find(item => item.id === accountId.value) || null)
const endpoint = computed(() => account.value?.endpoints?.[0])
const authSchemeLabel = computed(() => endpointAuthSchemeOptions.find(option => option.value === endpoint.value?.auth_scheme)?.label || '跟随 API 格式')
const priceBookName = computed(() => priceBooks.value.find(book => book.id === account.value?.price_book_id)?.name || '—')
const endpointRates = computed(() => runtimeError.value ? new Map<string, number>() : endpointSuccessRates(runtimeSnapshot.value))
const activeTab = shallowRef('overview')
const stabilityWindow = shallowRef<StabilityWindow>('24h')
const tabs = [
  { key: 'overview', label: '账号概览' },
  { key: 'models', label: '模型绑定' },
  { key: 'runtime', label: '运行诊断' }
]
const validTabs = new Set(tabs.map(tab => tab.key))
const validWindows: StabilityWindow[] = ['1h', '24h', '7d']

function stringQuery(value: unknown) { return typeof value === 'string' ? value : '' }
function applyRouteQuery() {
  const tab = stringQuery(route.query.tab)
  activeTab.value = validTabs.has(tab) ? tab : 'overview'
  const window = stringQuery(route.query.window) as StabilityWindow
  stabilityWindow.value = validWindows.includes(window) ? window : '24h'
}
function updateRouteQuery() {
  const query = {
    ...(stringQuery(route.query.from) ? { from: stringQuery(route.query.from) } : {}),
    ...(activeTab.value !== 'overview' ? { tab: activeTab.value } : {}),
    ...(stabilityWindow.value !== '24h' ? { window: stabilityWindow.value } : {})
  }
  if (JSON.stringify(query) !== JSON.stringify(route.query)) void router.replace({ query })
}
applyRouteQuery()
watch(() => route.query, applyRouteQuery)
watch([activeTab, stabilityWindow], updateRouteQuery)
watch(accountId, () => { runtimeSnapshot.value = null; runtimeError.value = ''; void fetchData() })

async function fetchData() {
  loading.value = true
  loadError.value = ''
  try {
    const [accountResponse, priceBookResponse] = await Promise.all([aiAdminApi.listUpstreamAccounts(), aiAdminApi.listPriceBooks()])
    accounts.value = accountResponse.items || []
    priceBooks.value = priceBookResponse.items || []
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : '加载上游账号失败'
  } finally {
    loading.value = false
  }
}

function listReturnPath() {
  const from = stringQuery(route.query.from)
  return from.startsWith('/admin/ai/upstreams/accounts') && !from.includes(`/${accountId.value}`) ? from : '/admin/ai/upstreams/accounts'
}
function backToList() { void router.push(listReturnPath()) }
function statusTone(status?: string): 'positive' | 'danger' | 'info' {
  const type = upstreamAccountStatusTagType(status || '')
  return type === 'success' ? 'positive' : type
}
function runtimeLabel() {
  if (runtimeError.value) return '读取失败'
  if (!runtimeSnapshot.value) return '状态未知'
  return availabilityLabels[runtimeSnapshot.value.availability] || '状态未知'
}

const updatingStatus = shallowRef(false)
async function changeStatus(status: 'active' | 'disabled') {
  if (!account.value) return
  updatingStatus.value = true
  try { await aiAdminApi.updateUpstreamAccountStatus(account.value.id, status); ElMessage.success(status === 'active' ? '账号已启用' : '账号已停用'); await fetchData() }
  catch (error) { ElMessage.error(error instanceof Error ? error.message : '操作失败') }
  finally { updatingStatus.value = false }
}

const editorDialog = shallowRef(false)
function openEditor() { editorDialog.value = true }
const testDialog = shallowRef(false)
async function editorSaved() { await fetchData() }
async function accountTested() { await fetchData() }
async function removeAccount() {
  if (!account.value) return
  try { await ElMessageBox.confirm(`删除上游账号「${account.value.name}」？分组对它的关联会一并解除。`, '确认删除', { type: 'warning' }) } catch { return }
  try { await aiAdminApi.deleteUpstreamAccount(account.value.id); ElMessage.success('已删除'); await router.replace(listReturnPath()) }
  catch (error) { ElMessage.error(error instanceof Error ? error.message : '删除失败') }
}
function handleMoreCommand(command: string | number | object) { if (command === 'delete') void removeAccount() }

onMounted(fetchData)
</script>

<template>
  <div class="page-container account-detail-view">
    <PortalPagePanel
      :icon="Database"
      :breadcrumbs="[{ label: '上游账号', to: '/admin/ai/upstreams/accounts' }, { label: account?.name || '账号详情' }]"
      :description="account ? '配置账号连接并查看真实上游尝试的聚合运行信息。' : '加载上游账号信息。'"
      fill
    >
      <template #actions>
        <el-button :icon="ArrowLeft" @click="backToList">返回列表</el-button>
        <template v-if="account">
          <el-button type="success" plain :icon="VideoPlay" @click="testDialog = true">测试连通</el-button>
          <el-button :icon="Edit" @click="openEditor()">编辑连接</el-button>
          <el-dropdown trigger="click" @command="handleMoreCommand">
            <el-button :icon="MoreFilled">更多</el-button>
            <template #dropdown><el-dropdown-menu><el-dropdown-item command="delete" :icon="Delete">删除账号</el-dropdown-item></el-dropdown-menu></template>
          </el-dropdown>
        </template>
      </template>

      <div v-if="loading" class="detail-loading">正在加载账号详情…</div>
      <el-alert v-else-if="loadError" title="账号详情加载失败" :description="loadError" type="warning" :closable="false" />
      <DsEmpty v-else-if="!account" title="上游账号不存在" description="账号可能已被删除，或当前地址中的账号 ID 无效。"><template #action><el-button type="primary" @click="backToList">返回账号列表</el-button></template></DsEmpty>
      <div v-else class="detail-content">
        <section class="detail-summary">
          <div class="detail-summary__identity">
            <div class="detail-summary__name"><strong>{{ account.name }}</strong><DsTag v-if="!runtimeError && runtimeSnapshot?.success_rate != null" tone="neutral" :title="successRateTitle(runtimeSnapshot, stabilityWindow)">成功率 {{ successRateLabel(runtimeSnapshot.success_rate) }}</DsTag><span v-if="!runtimeError && runtimeSnapshot && runtimeSnapshot.samples > 0 && runtimeSnapshot.samples < 20" class="sample-hint">样本较少</span></div>
            <span>{{ account.tenant_display_name || account.name }}</span>
          </div>
          <div class="detail-summary__states">
            <DsTag :tone="statusTone(account.status)">{{ upstreamAccountStatusLabel(account.status) }}</DsTag>
            <DsTag :tone="runtimeError ? 'warning' : availabilityTone(runtimeSnapshot?.availability)">{{ runtimeLabel() }}</DsTag>
            <UpstreamAccountStatusControl :status="account.status" :invalid-reason="account.invalid_reason" :loading="updatingStatus" @change="changeStatus" @verify="testDialog = true" />
          </div>
        </section>
        <DsTabs v-model="activeTab" :tabs="tabs" />

        <div v-show="activeTab === 'overview'" class="detail-pane">
          <PortalContentCard title="账号概览" description="一个账号对应一个端点；地址、协议与 API key 通过编辑连接统一维护。">
            <el-descriptions :column="2" size="small" border>
              <el-descriptions-item label="账号描述" :span="2"><span :class="{ muted: !account.description }">{{ account.description || '暂无描述' }}</span></el-descriptions-item>
              <el-descriptions-item label="展示名称">{{ account.tenant_display_name || account.name }}</el-descriptions-item>
              <el-descriptions-item label="租户可见性">{{ account.tenant_access_mode === 'restricted' ? '专属' : '公开' }}</el-descriptions-item>
              <el-descriptions-item label="价格表">{{ priceBookName }}</el-descriptions-item>
              <el-descriptions-item label="租户倍率">{{ formatMultiplier(account.tenant_multiplier) }}</el-descriptions-item>
              <el-descriptions-item label="最大并发">{{ account.concurrency_limit ? `${account.concurrency_limit} 并发` : '不限制' }}</el-descriptions-item>
              <el-descriptions-item label="API 格式">{{ upstreamAPIFormatLabel(endpoint?.api_format) }}</el-descriptions-item>
              <el-descriptions-item label="Base URL" :span="2"><span class="connection-address">{{ endpoint?.base_url || '—' }}</span></el-descriptions-item>
              <el-descriptions-item label="路径覆盖">{{ endpoint?.path_override || '使用格式默认路径' }}</el-descriptions-item>
              <el-descriptions-item label="认证方式">{{ authSchemeLabel }}{{ endpoint?.auth_header ? ` · ${endpoint.auth_header}` : '' }}</el-descriptions-item>
              <el-descriptions-item label="端点配置">{{ endpoint?.status === 'active' ? '启用' : '停用' }}</el-descriptions-item>
              <el-descriptions-item label="最近手动探测">{{ probeLabel(endpoint) }}</el-descriptions-item>
              <el-descriptions-item label="最近真实调用">
                {{ recentAttemptLabel(runtimeSnapshot) }}
                <RouterLink :to="{ path: '/admin/ai/usage', query: { upstream_account_id: account.id } }">查看请求</RouterLink>
              </el-descriptions-item>
              <el-descriptions-item v-if="runtimeSnapshot?.last_success_at" label="最近成功调用">{{ new Date(runtimeSnapshot.last_success_at).toLocaleString('zh-CN', { hour12: false }) }}</el-descriptions-item>
              <el-descriptions-item label="端点成功率"><span class="numeric">{{ successRateLabel(endpointRates.get(endpoint?.id || '')) }}</span></el-descriptions-item>
              <el-descriptions-item v-if="account.status === 'invalid'" label="失效原因" :span="2">{{ account.invalid_reason || '上游拒绝了账号凭据' }}</el-descriptions-item>
            </el-descriptions>
          </PortalContentCard>
        </div>

        <div v-show="activeTab === 'models'" class="detail-pane"><UpstreamModelBindingsPanel target-kind="account" :target-id="account.id" title="上游模型绑定" description="显式声明该账号可用的上游模型及能力。" import-dialog-title="发现上游模型" import-alert-title="从上游 /v1/models 拉取，勾选后创建该账号的显式上游模型绑定。" /></div>
        <div v-show="activeTab === 'runtime'" class="detail-pane"><UpstreamStabilityPanel kind="direct_upstream" :resource-id="account.id" :window="stabilityWindow" @update:window="stabilityWindow = $event" @update:error="runtimeError = $event" @snapshot="runtimeSnapshot = $event" /></div>
      </div>
    </PortalPagePanel>

    <UpstreamAccountEditorDialog v-model="editorDialog" :account="account" :price-books="priceBooks" @saved="editorSaved" />
    <UpstreamAccountTestDialog v-model="testDialog" :account="account" @tested="accountTested" />
  </div>
</template>

<style scoped>
.account-detail-view { display: flex; min-height: 0; flex: 1; flex-direction: column; }
.detail-loading { padding: 48px 20px; color: var(--ds-muted); text-align: center; }
.detail-content { display: flex; overflow-y: auto; min-height: 0; flex: 1; flex-direction: column; gap: 16px; padding: 20px 24px 24px; }
.detail-summary { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 14px 16px; border: 1px solid var(--ds-line); border-radius: var(--ds-radius-panel); background: var(--ds-panel-muted); }
.detail-summary__identity { display: flex; min-width: 0; flex-direction: column; gap: 5px; }
.detail-summary__identity > span { color: var(--ds-muted); font-size: 12px; }
.detail-summary__name { display: flex; min-width: 0; flex-wrap: wrap; align-items: center; gap: 8px; }
.detail-summary__name strong { max-width: 100%; color: var(--ds-ink); font-size: 16px; overflow-wrap: anywhere; }
.detail-summary__states { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 8px; }
.detail-pane { min-width: 0; }
.sample-hint { color: var(--ds-warning); font-size: 11px; }
.muted, .hint { color: var(--ds-faint); }
.hint { margin-left: 8px; font-size: 12px; }
.connection-address { overflow-wrap: anywhere; }
.numeric { font-variant-numeric: tabular-nums; }
@media (max-width: 768px) { .detail-content { padding: 16px; } .detail-summary { align-items: flex-start; flex-direction: column; } .detail-summary__states { justify-content: flex-start; } }
</style>
