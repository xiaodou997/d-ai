<!--
  Admin end-user management workspace.
  终端用户 — 1:1 搬运自 v1/platform/platform-admin/src/views/User/UserList.vue。
  保留搜索条件和账号启停，USD 余额包含未结透支。
  仅适配：axios api → v4 强类型 client（platformAdminApi，列表字段 items）；跳转租户详情走新路由。
  重构：迁移至新设计系统一体面板（PortalPagePanel:图标徽章+面包屑标题+描述同行,
       筛选/表格/分页同卡）;数据接入 useListPage,请求参数与筛选语义保持不变。
-->
<template>
  <div class="endusers-page">
    <PortalPagePanel
      :icon="Users"
      :breadcrumbs="[{ label: '用户中心' }, { label: '业务管理' }, { label: '终端用户' }]"
      description="查看与管理各租户下的终端用户。"
    >
      <template #filters>
        <DsFilterBar>
          <DsFilterField label="租户名称">
            <el-input
              v-model="query.tenantName"
              placeholder="租户名称"
              clearable
              class="endusers-input"
              @keyup.enter="search"
            />
          </DsFilterField>
          <DsFilterField label="用户名">
            <el-input
              v-model="query.username"
              placeholder="用户名"
              clearable
              class="endusers-input"
              @keyup.enter="search"
            />
          </DsFilterField>
          <DsFilterField label="状态">
            <el-select v-model="query.status" placeholder="全部状态" clearable class="endusers-status-select">
              <el-option label="全部" value="" />
              <el-option label="正常" :value="1" />
              <el-option label="禁用" :value="2" />
              <el-option label="锁定" :value="3" />
              <el-option label="级联停用" :value="4" />
            </el-select>
          </DsFilterField>

          <template #actions>
            <el-button type="primary" @click="search">
              <Search class="endusers-button-icon" />
              筛选
            </el-button>
            <el-button @click="resetQuery">
              <RefreshRight class="endusers-button-icon" />
              重置
            </el-button>
          </template>
        </DsFilterBar>
      </template>

      <DsTable
        :frame="false"
        :columns="columns"
        :rows="rows"
        row-key="userId"
        :loading="loading"
        empty-title="暂无用户"
      >
        <template #compact-row="{ row }">
          <div class="enduser-card">
            <strong>{{ row.username }}</strong>
            <span>{{ row.credentialState === 'pending_activation' ? '待激活' : row.statusDisplay }}</span>
            <button type="button" class="endusers-tenant-link" @click="goTenantDetail(row.tenantId)">{{ row.tenantName || row.tenantId }}</button>
            <span>{{ formatDisplayUSD(row.balanceUsd) }}</span>
            <small>编号 {{ row.userId }}</small>
            <div>
              <el-button link type="primary" @click="checkTarget = row">开通检查</el-button>
              <el-button link type="primary" @click="openAccount(row)">账户</el-button>
              <el-button v-if="isStatusControllable(row.status) && row.credentialState !== 'pending_activation'" link :loading="isStatusUpdating(row.userId)" @click="handleStatusChange(row, row.status !== 1)">{{ row.status === 1 ? "停用" : "启用" }}</el-button>
            </div>
          </div>
        </template>
        <template #cell-tenantName="{ row }">
          <button type="button" class="endusers-tenant-link" @click="goTenantDetail(row.tenantId)">
            {{ row.tenantName || row.tenantId }}
          </button>
        </template>
        <template #cell-status="{ row }">
          <div class="endusers-status-control">
            <DsTag v-if="row.credentialState === 'pending_activation'" tone="neutral">待激活</DsTag>
            <el-tooltip v-else :content="statusSwitchTip(row.status)" placement="top">
              <el-switch
                :model-value="row.status === 1"
                :loading="isStatusUpdating(row.userId)"
                :disabled="!isStatusControllable(row.status) || isStatusUpdating(row.userId)"
                :aria-label="`${row.username}状态`"
                inline-prompt
                active-text="启"
                inactive-text="停"
                @change="handleStatusChange(row, Boolean($event))"
              />
            </el-tooltip>
            <span v-if="row.credentialState !== 'pending_activation' && !isStatusControllable(row.status)" class="endusers-status-note">{{ row.statusDisplay }}</span>
          </div>
        </template>
        <template #cell-balance="{ row }">
          <span class="endusers-num endusers-credits" :class="{ 'endusers-credits--negative': Number(row.balanceUsd || 0) < 0 }">
            {{ formatDisplayUSD(row.balanceUsd) }}
          </span>
        </template>
        <template #cell-lastLoginTime="{ row }">
          <span class="endusers-time">{{ formatTime(row.lastLoginTime) }}</span>
        </template>
        <template #cell-createdTime="{ row }">
          <span class="endusers-time">{{ formatTime(row.createdTime) }}</span>
        </template>
        <template #cell-actions="{ row }">
          <el-button link type="primary" @click="checkTarget = row">开通检查</el-button>
          <el-button link type="primary" @click="openAccount(row)">账户</el-button>
        </template>
      </DsTable>

      <template #pagination>
        <DsPagination
          :page="page"
          :page-size="pageSize"
          :total="total"
          @update:page="handlePageChange"
          @update:page-size="handlePageSizeChange"
        />
      </template>
    </PortalPagePanel>

    <UserAccessDrawer
      v-if="checkTarget"
      role="admin"
      :user="checkTarget"
      @close="checkTarget = null"
      @account="showCheckedAccount"
    />
    <AccountOverviewDrawer
      :open="accountDrawerVisible"
      :account-type="2"
      :account-id="accountTarget?.userId || ''"
      :account-name="accountTarget?.username"
      @close="accountDrawerVisible = false"
    />
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { RefreshRight, Search } from '@element-plus/icons-vue'
import { Users } from 'lucide-vue-next'
import { PortalPagePanel, useListPage } from '@/platform'
import UserAccessDrawer from '@/components/UserAccessDrawer.vue'
import AccountOverviewDrawer from '@/components/AccountOverviewDrawer.vue'
import {
  DsFilterBar,
  DsFilterField,
  DsPagination,
  DsTable,
  DsTag,
  type DsTableColumn
} from '@/shared/ui'
import { platformAdminApi } from '@/api/platformAdmin'
import type { EndUserItem } from '@/api/types/admin'
import { formatDisplayUSD } from '@/shared/currency'

const router = useRouter()
type EndUserRow = EndUserItem & { statusDisplay: string }

const columns: DsTableColumn[] = [
  { key: 'userId', title: '用户 ID', width: 150, mono: true },
  { key: 'username', title: '用户名' },
  { key: 'tenantName', title: '归属租户' },
  { key: 'email', title: '邮箱' },
  { key: 'status', title: '状态', width: 130 },
  { key: 'balance', title: '余额', align: 'right' },
  { key: 'lastLoginTime', title: '最后登录' },
  { key: 'createdTime', title: '注册时间' },
  { key: 'actions', title: '操作', width: 158 }
]

const {
  rows,
  total,
  loading,
  page,
  pageSize,
  query,
  refresh,
  search,
  resetQuery,
  handlePageChange,
  handlePageSizeChange
} = useListPage<{ tenantName: string; username: string; status: number | '' }, EndUserRow>({
  initialQuery: { tenantName: '', username: '', status: '' },
  pageSize: 20,
  fetcher: async (params) => {
    try {
      const data = await platformAdminApi.listEndUsers({
        tenantName: params.tenantName || undefined,
        username: params.username || undefined,
        status: params.status === '' ? undefined : Number(params.status),
        page: params.page,
        size: params.pageSize
      })
      return {
        items: (data.items || []).map((r): EndUserRow => ({
          ...r,
          statusDisplay: getStatusDisplay(r.status)
        })),
        total: data.total
      }
    } catch (error) {
      ElMessage.error('查询用户列表失败')
      throw error
    }
  }
})

const statusUpdatingIds = ref<Set<string>>(new Set())
const accountDrawerVisible = ref(false)
const accountTarget = ref<EndUserItem | null>(null)
const checkTarget = ref<EndUserItem | null>(null)
function showCheckedAccount() {
  if (checkTarget.value) openAccount(checkTarget.value)
  checkTarget.value = null
}
const isStatusUpdating = (userId: string) => statusUpdatingIds.value.has(userId)
const isStatusControllable = (status: number) => status === 1 || status === 2
const statusSwitchTip = (status: number) => {
  if (status === 3) return '账号已锁定，不能手动切换状态'
  if (status === 4) return '账号随所属租户停用，不能单独启用'
  return status === 1 ? '点击禁用用户' : '点击启用用户'
}

const openAccount = (row: EndUserItem) => {
  accountTarget.value = row
  accountDrawerVisible.value = true
}

const setStatusUpdating = (userId: string, updating: boolean) => {
  const next = new Set(statusUpdatingIds.value)
  if (updating) next.add(userId)
  else next.delete(userId)
  statusUpdatingIds.value = next
}

const handleStatusChange = async (row: EndUserRow, enabled: boolean) => {
  if (!isStatusControllable(row.status) || isStatusUpdating(row.userId) || enabled === (row.status === 1)) return

  const actionText = enabled ? '启用' : '禁用'

  setStatusUpdating(row.userId, true)
  try {
    await ElMessageBox.confirm(`确定要${actionText}该用户吗？`, '状态变更确认', {
      confirmButtonText: `立即${actionText}`,
      cancelButtonText: '取消',
      type: 'warning',
      roundButton: true
    })

    await platformAdminApi.updateEndUserStatus(row.userId, enabled ? 'active' : 'disabled')

    row.status = enabled ? 1 : 2
    row.statusDisplay = enabled ? '正常' : '禁用'
    ElMessage.success(`${actionText}成功`)
    void refresh()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(`${actionText}失败`)
  } finally {
    setStatusUpdating(row.userId, false)
  }
}

const getStatusDisplay = (status: number) => {
  const map: Record<number, string> = { 1: '正常', 2: '禁用', 3: '锁定', 4: '级联停用' }
  return map[status] || '未知'
}

const formatTime = (ts?: number) => {
  if (!ts) return ''
  const date = new Date(ts)
  return date.toLocaleString()
}

const goTenantDetail = (tenantId: string) => {
  router.push(`/admin/organization/tenants/${tenantId}`)
}
</script>

<style scoped>
.enduser-card { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; font-size: 13px; overflow-wrap: anywhere; }
.enduser-card > :nth-child(even) { text-align: right; }
.enduser-card > :nth-child(n+5) { grid-column: 1 / -1; }
.enduser-card small { color: var(--ds-muted); }
.endusers-page :deep(.ds-table__td:last-child), .endusers-page :deep(.ds-table__th:last-child) {
  position: sticky;
  right: 0;
  background: var(--ds-panel);
  border-inline-start: 1px solid var(--ds-line);
}
.endusers-page {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.endusers-input {
  width: min(200px, 100%);
}

.endusers-status-select {
  width: 160px;
}

.endusers-button-icon {
  width: 16px;
  height: 16px;
  margin-right: 4px;
}

.endusers-tenant-link {
  padding: 0;
  border: none;
  background: transparent;
  font-size: inherit;
  font-weight: 700;
  color: var(--ds-accent);
  cursor: pointer;
}

.endusers-tenant-link:hover {
  color: var(--ds-accent-hover);
  text-decoration: underline;
}

.endusers-num {
  font-variant-numeric: tabular-nums;
}

.endusers-credits {
  font-weight: 700;
  color: var(--ds-ink-soft);
}

.endusers-credits--negative {
  color: var(--ds-danger);
}

.endusers-status-control {
  display: flex;
  align-items: center;
  gap: 8px;
}

.endusers-status-note {
  color: var(--ds-muted);
  font-size: 12px;
}

.endusers-time {
  font-size: 12px;
  color: var(--ds-faint);
}
</style>
