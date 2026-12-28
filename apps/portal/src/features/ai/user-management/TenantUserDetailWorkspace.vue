<!--
  租户端终端用户详情工作区:按路由参数 userId 聚合基础资料、充值、AI 配置与风险信号。
  重构:迁移至 DsUI 一体面板(PortalPagePanel:图标徽章+面包屑,面包屑「终端用户」可点回列表),
       面板 body 承载四个 user-overview 区块。
-->
<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { UserRound } from "lucide-vue-next";

import UserAccessDrawer from "@/components/UserAccessDrawer.vue";
import UserEditDialog from "./UserEditDialog.vue";
import UserGroupPolicyDialog from "./UserGroupPolicyDialog.vue";
import { useTenantUserActions } from "./useTenantUserActions";
import { PortalPagePanel } from "@/platform";
import { DsSkeleton } from "@/shared/ui";

import UserOverviewActivityGrid from "./user-overview/components/UserOverviewActivityGrid.vue";
import UserOverviewControlGrid from "./user-overview/components/UserOverviewControlGrid.vue";
import UserOverviewHero from "./user-overview/components/UserOverviewHero.vue";
import UserOverviewMetrics from "./user-overview/components/UserOverviewMetrics.vue";
import { useTenantUserOverview } from "./user-overview/useTenantUserOverview";

const route = useRoute();
const router = useRouter();

const userId = computed(() => (typeof route.params.userId === "string" ? route.params.userId : ""));
const serviceAvailability = computed(() => ({
  ai: true,
}));

const overview = useTenantUserOverview(userId, serviceAvailability);
const { deleteUser, resetPassword } = useTenantUserActions();
const editDialogOpen = ref(false);
const groupPolicyDialogOpen = ref(false);
const activity = ref<HTMLElement | null>(null);
const groupsChanged = ref(false);
const checking = ref(false);

watch(userId, () => {
  checking.value = false;
  editDialogOpen.value = false;
  groupPolicyDialogOpen.value = false;
  groupsChanged.value = false;
});

function closeGroupPolicy() {
  groupPolicyDialogOpen.value = false;
  if (groupsChanged.value) {
    groupsChanged.value = false;
    void overview.refresh();
  }
}

function showActivity() {
  activity.value?.scrollIntoView({ block: "start" });
  activity.value?.focus({ preventScroll: true });
}

function goBack() {
  void router.push("/tenant/users/directory");
}

function openEditUser() {
  if (!overview.user.value) return;
  editDialogOpen.value = true;
}

function openGroupPolicy() {
  if (!overview.user.value || !serviceAvailability.value.ai) return;
  groupPolicyDialogOpen.value = true;
}

async function handleResetPassword() {
  const user = overview.user.value;
  if (user && await resetPassword(user) && userId.value === user.userId) await overview.refresh();
}

async function handleDelete() {
  const user = overview.user.value;
  if (!user || !(await deleteUser(user)) || userId.value !== user.userId) return;
  await router.push("/tenant/users/directory");
}
</script>

<template>
  <div class="page-container overview-page">
    <PortalPagePanel
      fill
      :icon="UserRound"
      :breadcrumbs="[
        { label: '用户与权限' },
        { label: '用户管理', to: '/tenant/users/directory' },
        { label: '用户详情' },
      ]"
      description="核对账号、充值和最近使用，检查客户遇到的问题。"
    >
      <div class="overview-page__body">
        <UserOverviewHero
          :user-id="userId"
          :user="overview.user.value"
          :loading="overview.loading.value"
          :last-activity-time="overview.lastActivityTime.value"
          :notice="overview.riskSignals.value[0]"
          :group-accessible-count="overview.checks.value.groups ? overview.groupSummary.value.accessible : null"
          :warnings="overview.warnings.value"
          :ai-available="overview.serviceAvailability.value.ai"
          @back="goBack"
          @show-activity="showActivity"
          @access-check="checking = true"
          @edit-user="openEditUser"
          @open-group-policy="openGroupPolicy"
          @reset-password="handleResetPassword"
          @delete-user="handleDelete"
          @refresh="overview.refresh"
        />

        <DsSkeleton v-if="overview.loading.value" :rows="6" />
        <template v-else-if="overview.user.value">
          <UserOverviewMetrics
            :checks="overview.checks.value"
            :user="overview.user.value"
            :recharge-total="overview.rechargeTotal.value"
            :latest-recharge-time="overview.rechargeRecords.value[0]?.createdTime ?? null"
            :ai-usage-stats="overview.aiUsageStats.value"
            :activity-window-label="overview.activityWindowLabel"
            :ai-available="overview.serviceAvailability.value.ai"
          />

          <section ref="activity" aria-label="充值和使用明细" tabindex="-1">
            <UserOverviewActivityGrid
              :checks="overview.checks.value"
              :user-id="overview.user.value.userId"
              :loading="overview.loading.value"
              :recharge-records="overview.rechargeRecords.value"
              :recharge-total="overview.rechargeTotal.value"
              :ai-usage-logs="overview.aiUsageLogs.value"
              :activity-window-label="overview.activityWindowLabel"
              :ai-available="overview.serviceAvailability.value.ai"
            />
          </section>

          <UserOverviewControlGrid
            :checks="overview.checks.value"
            :loading="overview.loading.value"
            :ai-policy="overview.aiPolicy.value"
            :accessible-groups="overview.accessibleGroups.value"
            :group-summary="overview.groupSummary.value"
            :risk-signals="overview.riskSignals.value"
            :ai-available="overview.serviceAvailability.value.ai"
            @open-group-policy="openGroupPolicy"
          />
        </template>
      </div>
    </PortalPagePanel>

    <UserAccessDrawer
      v-if="checking && overview.user.value && overview.user.value.userId === userId"
      role="tenant"
      :user="overview.user.value"
      @close="checking = false"
      @groups="checking = false; openGroupPolicy()"
      @account="checking = false; showActivity()"
    />
    <UserEditDialog
      :open="editDialogOpen"
      :user="overview.user.value"
      @close="editDialogOpen = false"
      @saved="overview.refresh"
    />

    <UserGroupPolicyDialog
      :open="groupPolicyDialogOpen"
      :user="overview.user.value"
      @changed="groupsChanged = true"
      @close="closeGroupPolicy"
    />
  </div>
</template>

<style scoped>
.overview-page {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

/* body 无内边距,24px 容器承载四个区块并负责纵向滚动 */
.overview-page__body {
  flex: 1;
  min-height: 0;
  padding: 24px;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 20px;
}
.overview-page__body > * {
  flex-shrink: 0;
  min-width: 0;
}
@media (max-width: 760px) {
  .overview-page__body {
    padding: 14px;
    gap: 14px;
  }
}
</style>
