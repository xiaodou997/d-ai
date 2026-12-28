<!--
  用户详情 Hero 区块:标题/状态/快捷操作 + 基础资料卡。
  重构:el-tag → DsTag(tone 语义色),颜色全部走 --ds-* token;props/emits 不变。
-->
<script setup lang="ts">
import { computed } from "vue";

import { DsButton, DsTag } from "@/shared/ui";

import type { UserOverviewRiskSignal } from "../model";
import type { EndUserItem } from "@/api/types/platformTenant";
import { formatDateTime } from "../formatters";

const props = defineProps<{
  userId: string;
  user: EndUserItem | null;
  loading: boolean;
  lastActivityTime: number | null;
  groupAccessibleCount: number | null;
  notice?: UserOverviewRiskSignal;
  warnings: string[];
  aiAvailable: boolean;
}>();

const emit = defineEmits<{
  (e: "back"): void;
  (e: "show-activity"): void;
  (e: "access-check"): void;
  (e: "edit-user"): void;
  (e: "open-group-policy"): void;
  (e: "reset-password"): void;
  (e: "delete-user"): void;
  (e: "refresh"): void;
}>();

const statusText = computed(() => {
  if (!props.user) return props.loading ? "查询中" : "账号待核实";
  if (props.user.status === 1 && props.user.credentialState === "pending_activation") return "待激活";
  return props.user.status === 1 ? "正常" : "停用";
});

const statusTone = computed<"neutral" | "positive" | "danger">(() => {
  if (!props.user || statusText.value === "待激活") return "neutral";
  return props.user.status === 1 ? "positive" : "danger";
});

const detailItems = computed(() => [
  { label: "用户编号", value: props.user?.userId || props.userId },
  { label: "邮箱", value: props.user?.email || "—" },
  { label: "手机号", value: props.user?.phone || "—" },
  { label: "内部备注", value: props.user?.internalNote || "—" },
  { label: "注册时间", value: formatDateTime(props.user?.createdTime) },
  { label: "上次登录", value: formatDateTime(props.user?.lastLoginTime) },
  { label: "最近活跃", value: formatDateTime(props.lastActivityTime) },
  { label: "已开放分组", value: props.groupAccessibleCount?.toString() ?? "待核实" },
]);
</script>

<template>
  <section class="hero" aria-label="用户核对">
    <div class="hero-main">
      <div class="hero-copy">
        <div class="hero-title-row">
          <h1 class="hero-title">{{ user?.username || (loading ? "正在查找用户" : "用户详情") }}</h1>
          <DsTag :tone="statusTone">{{ statusText }}</DsTag>
        </div>
        <p class="hero-subtitle">用户编号 {{ userId }}</p>
      </div>
      <div class="hero-actions">
        <DsButton size="sm" @click="emit('back')">返回列表</DsButton>
        <DsButton size="sm" :disabled="loading" @click="emit('refresh')">刷新数据</DsButton>
        <DsButton v-if="user && aiAvailable" size="sm" variant="primary" :disabled="loading" @click="emit('access-check')">开通检查</DsButton>
        <DsButton v-if="user" size="sm" @click="emit('show-activity')">查充值和使用</DsButton>
      </div>
    </div>
    <div v-if="notice" class="hero-notice" :class="{ 'hero-notice--attention': notice.tone !== 'success' }">
      <strong>{{ notice.title }}</strong>
      <span>{{ notice.description }}</span>
    </div>
    <el-alert
      v-if="warnings.length"
      type="warning"
      :closable="false"
      class="hero-alert"
      title="有些信息还无法确认"
      :description="warnings.join(' ')"
    />
    <div v-if="user" class="hero-actions hero-actions--account">
      <span v-if="aiAvailable" class="group-count">{{
        groupAccessibleCount == null ? "分组待核实" : "已开放 " + groupAccessibleCount + " 个分组"
      }}</span>
      <DsButton v-if="aiAvailable" size="sm" variant="link" @click="emit('open-group-policy')"
        >分组策略</DsButton
      >
      <RouterLink v-if="aiAvailable" to="/tenant/ai/models/groups">查看模型分组</RouterLink>
    </div>
    <details v-if="user" :key="user.userId">
      <summary>账号资料与管理</summary>
      <div class="hero-details">
        <div v-for="item in detailItems" :key="item.label" class="detail-card">
          <span class="detail-label">{{ item.label }}</span>
          <span class="detail-value">{{ item.value }}</span>
        </div>
      </div>
      <div class="hero-actions hero-actions--manage">
        <el-button plain @click="emit('edit-user')">编辑用户</el-button>
        <el-button plain type="warning" @click="emit('reset-password')">重置密码</el-button>
        <el-button plain type="danger" @click="emit('delete-user')">删除用户</el-button>
      </div>
    </details>
  </section>
</template>

<style scoped>
.hero {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 18px 20px;
  border: 1px solid color-mix(in srgb, var(--ds-accent) 14%, var(--ds-line));
  border-radius: var(--ds-radius-panel);
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--ds-accent) 9%, var(--ds-panel)) 0%,
    color-mix(in srgb, var(--ds-accent) 3%, var(--ds-panel)) 42%,
    var(--ds-panel) 70%
  );
  box-shadow: var(--ds-shadow-sm);
}

.hero-main {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 20px;
}

.hero-copy {
  max-width: 760px;
  min-width: 0;
}
.hero-notice {
  display: grid;
  gap: 4px;
  padding: 12px 14px;
  font-size: 13px;
  line-height: 1.6;
  border-radius: var(--ds-radius-control);
  background: var(--ds-panel-muted);
  color: var(--ds-ink);
}
.hero-notice--attention {
  background: var(--ds-warning-soft);
}
.hero-actions.hero-actions--account {
  justify-content: flex-start;
  gap: 10px 16px;
}
.group-count {
  font-size: 13px;
  color: var(--ds-ink-soft);
}
.hero-actions--account a {
  color: var(--ds-accent);
  font-size: 13px;
}
.hero-actions--manage {
  margin-top: 12px;
}
summary {
  cursor: pointer;
  color: var(--ds-ink-soft);
  font-size: 13px;
}
details[open] summary {
  margin-bottom: 14px;
}

.hero-title-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.hero-title {
  margin: 0;
  font-size: 24px;
  overflow-wrap: anywhere;
  line-height: 1.05;
  font-weight: 680;
  letter-spacing: -0.03em;
  color: var(--ds-ink);
}

.hero-subtitle {
  margin: 6px 0 0;
  overflow-wrap: anywhere;
  max-width: 760px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--ds-muted);
}

.hero-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  flex-wrap: wrap;
}

.hero-details {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.detail-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-height: 90px;
  padding: 14px 16px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-control);
  background: var(--ds-panel);
}

.detail-label {
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--ds-muted);
}

.detail-value {
  font-size: 14px;
  line-height: 1.5;
  font-weight: 700;
  color: var(--ds-ink);
  word-break: break-word;
}

.hero-alert {
  border-radius: var(--ds-radius-panel);
}

@media (max-width: 1280px) {
  .hero-details {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}

@media (max-width: 960px) {
  .hero-main {
    flex-direction: column;
    gap: 12px;
  }

  .hero-actions {
    justify-content: flex-start;
  }

  .hero-details {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .hero {
    padding: 14px;
  }

  .hero-title {
    font-size: 21px;
  }

  .hero-details {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
