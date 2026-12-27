import { computed, onScopeDispose, shallowRef, watch, type MaybeRefOrGetter, toValue } from "vue";

import { aiTenantApi } from "@/api/aiTenant";
import { listTenantUsageRecords, type TenantUsageLog, type TenantUsageStats } from "@/features/ai/usage";
import { platformTenantApi } from "@/api/platformTenant";
import type { TenantAiLimitPolicy, TenantAiUserGroup, TenantAiVisibleGroup } from "@/api/types/aiTenant";
import type { EndUserItem, RechargeRecordItem } from "@/api/types/platformTenant";
import { parseTimestamp } from "./formatters";
import type {
  UserOverviewAccessibleGroup,
  UserOverviewChecks,
  UserOverviewGroupSummary,
  UserOverviewRiskSignal,
} from "./model";

const RECENT_RECHARGE_LIMIT = 8;
const ACTIVITY_WINDOW_DAYS = 30;

export interface UserOverviewServiceAvailability {
  ai: boolean;
}

const EMPTY_AI_USAGE_STATS: TenantUsageStats = {
  avg_first_token_ms: null,
  avg_total_ms: null,
  cache_read_tokens: 0,
  cache_write_tokens: 0,
  total_tokens: 0,
  token_samples: 0,
  timing_samples: 0,
  first_token_samples: 0,
  requests: 0,
  errors: 0,
  interruptions: 0,
  input_tokens: 0,
  output_tokens: 0,
  user_charged_micro: 0,
  user_refunded_micro: 0,
};

function buildActivityWindow(days: number) {
  const end = new Date();
  const start = new Date();
  start.setDate(start.getDate() - (days - 1));
  start.setHours(0, 0, 0, 0);
  end.setHours(23, 59, 59, 999);
  return {
    startIso: start.toISOString(),
    endIso: end.toISOString(),
  };
}

export function useTenantUserOverview(
  userIdSource: MaybeRefOrGetter<string>,
  serviceAvailabilitySource: MaybeRefOrGetter<UserOverviewServiceAvailability> = { ai: true },
) {
  const loading = shallowRef(false);
  const warnings = shallowRef<string[]>([]);

  const user = shallowRef<EndUserItem | null>(null);
  const rechargeRecords = shallowRef<RechargeRecordItem[]>([]);
  const rechargeTotal = shallowRef(0);
  const aiUsageStats = shallowRef<TenantUsageStats>(EMPTY_AI_USAGE_STATS);
  const aiUsageLogs = shallowRef<TenantUsageLog[]>([]);
  const aiPolicy = shallowRef<TenantAiLimitPolicy | null>(null);
  const visibleGroups = shallowRef<TenantAiVisibleGroup[]>([]);
  const userGroups = shallowRef<TenantAiUserGroup[]>([]);
  const serviceAvailability = computed(() => toValue(serviceAvailabilitySource));

  const unavailable = { recharge: false, usage: false, groups: false, policy: false };
  const checks = shallowRef<UserOverviewChecks>(unavailable);
  const activityWindowLabel = `近 ${ACTIVITY_WINDOW_DAYS} 天`;

  const accessibleGroups = computed<UserOverviewAccessibleGroup[]>(() => {
    const bindingMap = new Map(userGroups.value.map((item) => [item.group_id, item]));
    return visibleGroups.value
      .filter((group) => group.status === "active" && (group.user_default_visible || bindingMap.has(group.id)))
      .map((group) => {
        const binding = bindingMap.get(group.id);
        return {
          id: group.id,
          name: group.name,
          source: binding ? "custom" : "default",
          effectiveUserMultiplier: binding?.multiplier_override ?? group.default_user_multiplier,
          defaultMultiplier: group.default_user_multiplier,
          overrideMultiplier: binding?.multiplier_override ?? null,
          defaultVisible: group.user_default_visible,
        };
      });
  });

  const groupSummary = computed<UserOverviewGroupSummary>(() => ({
    totalAvailable: visibleGroups.value.filter((group) => group.status === "active").length,
    accessible: accessibleGroups.value.length,
    defaultVisible: accessibleGroups.value.filter((group) => group.defaultVisible).length,
    customBindings: accessibleGroups.value.filter((group) => group.source === "custom").length,
  }));

  const lastActivityTime = computed<number | null>(() => {
    const candidates = [
      user.value?.lastLoginTime ?? null,
      parseTimestamp(aiUsageLogs.value[0]?.created_at),
      rechargeRecords.value[0]?.createdTime ?? null,
    ].filter((item): item is number => item != null);
    if (!candidates.length) return null;
    return Math.max(...candidates);
  });

  const riskSignals = computed<UserOverviewRiskSignal[]>(() => {
    const signals: UserOverviewRiskSignal[] = [];

    const account = user.value;
    if (loading.value || !account) return signals;
    if (account.status === 2) {
      signals.push({
        id: "disabled",
        tone: "danger",
        title: "账号已停用",
        value: "无法登录",
        description: "核对停用原因。如需恢复，请回到用户列表核对后再启用。",
      });
    } else if (account.credentialState === "pending_activation") {
      signals.push({
        id: "activation",
        tone: "warning",
        title: "账号待激活",
        value: "需完成激活",
        description: "请先确认客户是否已完成首次激活。激活凭证失效时，请按账号恢复流程处理。",
      });
    }
    if (account.balanceUsd < 0) {
      signals.push({
        id: "debt",
        tone: "warning",
        title: "账户有欠费",
        value: "核对余额",
        description: "先核对近期扣款和退回记录，再决定如何结清欠费。",
      });
    }
    if (serviceAvailability.value.ai && checks.value.groups && !groupSummary.value.accessible) {
      signals.push({
        id: "no-group",
        tone: "warning",
        title: "没有已开放的分组",
        value: "检查使用权限",
        description:
          groupSummary.value.totalAvailable > 0
            ? "核对用户应使用的模型，再到「分组策略」查看授权。"
            : "当前没有启用的分组，请先到「模型分组」检查分组是否启用。",
      });
    }
    if (checks.value.usage && aiUsageStats.value.errors > 0) {
      signals.push({
        id: "ai-failed",
        tone: "warning",
        title: activityWindowLabel + "有 " + aiUsageStats.value.errors.toLocaleString("zh-CN") + " 次使用失败",
        value: "查使用记录",
        description: "请核对客户反馈的时间，打开对应记录查看失败原因和扣款。",
      });
    }
    if (checks.value.usage && aiUsageStats.value.interruptions > 0) {
      signals.push({
        id: "interrupted",
        tone: "warning",
        title:
          activityWindowLabel +
          "有 " +
          aiUsageStats.value.interruptions.toLocaleString("zh-CN") +
          " 次传输中断",
        value: "查交付情况",
        description: "客户可能只收到部分结果，请核对这笔使用费后再决定是否重新生成。",
      });
    }
    if (warnings.value.length) {
      signals.push({
        id: "unknown",
        tone: "info",
        title: "部分信息待核实",
        value: "可刷新",
        description: "暂时无法确认全部情况，请刷新重查。不要仅凭空白记录判断没有扣款或没有权限。",
      });
    }
    if (!signals.length) {
      signals.push({
        id: "checked",
        tone: "success",
        title: "已检查的项目未见异常",
        value: "已核对",
        description: "若客户仍无法使用，请查最近一次使用记录。这里没有实际发送生成请求。",
      });
    }
    return signals;
  });

  let reader: AbortController | undefined;
  onScopeDispose(() => reader?.abort());

  async function loadOverview(userId: string) {
    reader?.abort();
    const active = new AbortController();
    reader = active;
    const { signal } = active;
    loading.value = true;
    warnings.value = [];
    checks.value = unavailable;
    user.value = null;
    rechargeRecords.value = [];
    rechargeTotal.value = 0;
    aiUsageStats.value = { ...EMPTY_AI_USAGE_STATS };
    aiUsageLogs.value = [];
    aiPolicy.value = null;
    visibleGroups.value = [];
    userGroups.value = [];
    if (!userId) {
      warnings.value = ["缺少用户编号，请返回列表重新选择。"];
      loading.value = false;
      return;
    }

    const services = serviceAvailability.value;
    const activityWindow = buildActivityWindow(ACTIVITY_WINDOW_DAYS);
    const [profile, recharges, usage, groups, bindings, policies] = await Promise.allSettled([
      platformTenantApi.getUsers({ userId, page: 1, size: 1 }, signal),
      platformTenantApi.getUserRechargeRecords({ userId, page: 1, size: RECENT_RECHARGE_LIMIT }, signal),
      services.ai
        ? listTenantUsageRecords(
            {
              user_id: userId,
              limit: 8,
              offset: 0,
              date_from: activityWindow.startIso,
              date_to: activityWindow.endIso,
            },
            signal,
          )
        : null,
      services.ai ? aiTenantApi.listMyGroups() : null,
      services.ai ? aiTenantApi.listUserGroups(userId) : null,
      services.ai ? aiTenantApi.listUserLimitPolicies(userId) : null,
    ]);
    if (signal.aborted) return;
    const exact =
      profile.status === "fulfilled" ? profile.value.items?.find((row) => row.userId === userId) : null;
    if (!exact) {
      warnings.value = [
        profile.status === "rejected"
          ? "账号资料暂时查不到，请刷新重试。"
          : "当前租户下没有找到这个账号。请返回列表核对用户名。",
      ];
      loading.value = false;
      return;
    }
    user.value = exact;
    const issues: string[] = [];
    if (!Number.isFinite(exact.balanceUsd)) issues.push("余额暂时无法核实。");
    const ready = { ...unavailable };
    // The recharge list also accepts fuzzy names. A detail view can only show
    // the aggregate when every returned record belongs to this exact account.
    if (
      recharges.status === "fulfilled" &&
      Array.isArray(recharges.value?.items) &&
      recharges.value.items.every((row) => row.userId === userId) &&
      Number.isSafeInteger(recharges.value.total) &&
      recharges.value.total >= recharges.value.items.length
    ) {
      rechargeRecords.value = recharges.value.items;
      rechargeTotal.value = recharges.value.total;
      ready.recharge = true;
    } else issues.push("充值记录暂时无法核实。");
    if (services.ai) {
      if (
        usage.status === "fulfilled" &&
        usage.value?.stats &&
        usage.value.stats.user_refunded_micro <= usage.value.stats.user_charged_micro &&
        Array.isArray(usage.value.records) &&
        usage.value.records.every((row) => row.user_id === userId && !!row.charge && !!row.request_id) &&
        [
          usage.value.stats.requests,
          usage.value.stats.errors,
          usage.value.stats.interruptions,
          usage.value.stats.user_charged_micro,
          usage.value.stats.user_refunded_micro,
        ].every((n) => Number.isSafeInteger(n) && n >= 0)
      ) {
        aiUsageStats.value = usage.value.stats;
        aiUsageLogs.value = usage.value.records;
        ready.usage = true;
      } else issues.push("AI 使用记录暂时无法核实。");
      if (
        groups.status === "fulfilled" &&
        groups.value &&
        bindings.status === "fulfilled" &&
        bindings.value &&
        Array.isArray(groups.value.items) &&
        Array.isArray(bindings.value.items) &&
        groups.value.items.every((group) => group.status === "active" || group.status === "disabled")
      ) {
        visibleGroups.value = groups.value.items;
        userGroups.value = bindings.value.items;
        ready.groups = true;
      } else issues.push("用户可用分组暂时查不到。");
      if (
        policies.status === "fulfilled" &&
        Array.isArray(policies.value?.items) &&
        policies.value.items.length <= 1 &&
        policies.value.items.every((policy) => policy.scope_id === userId && policy.scope_type === "user")
      ) {
        aiPolicy.value = policies.value.items[0] ?? null;
        ready.policy = true;
      } else issues.push("同时使用数量限制暂时查不到。");
    }
    checks.value = ready;
    warnings.value = issues;
    loading.value = false;
  }

  watch(() => toValue(userIdSource).trim(), loadOverview, { immediate: true });

  return {
    loading,
    checks,
    warnings,
    activityWindowLabel,
    user,
    rechargeRecords,
    rechargeTotal,
    aiUsageStats,
    aiUsageLogs,
    aiPolicy,
    accessibleGroups,
    groupSummary,
    riskSignals,
    serviceAvailability,
    lastActivityTime,
    refresh: async () => loadOverview(toValue(userIdSource).trim()),
  };
}
