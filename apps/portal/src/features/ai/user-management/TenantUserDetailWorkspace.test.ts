import { effectScope, ref } from "vue";
import { useTenantUserOverview } from "./user-overview/useTenantUserOverview";
import { flushPromises, shallowMount } from "@vue/test-utils";
import { ElMessageBox } from "element-plus";
import { createMemoryHistory, createRouter } from "vue-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import TenantUserDetailWorkspace from "./TenantUserDetailWorkspace.vue";

const platformApi = vi.hoisted(() => ({
  getUsers: vi.fn(),
  getUserRechargeRecords: vi.fn(),
  resetUserPassword: vi.fn(),
  deleteEndUser: vi.fn(),
}));
const aiApi = vi.hoisted(() => ({
  listMyGroups: vi.fn(),
  listUserGroups: vi.fn(),
  listUserLimitPolicies: vi.fn(),
}));
const usageApi = vi.hoisted(() => ({
  listTenantUsageRecords: vi.fn(),
}));

vi.mock("@/api/platformTenant", () => ({ platformTenantApi: platformApi }));
vi.mock("@/api/aiTenant", () => ({ aiTenantApi: aiApi }));
vi.mock("@/features/ai/usage", () => ({ listTenantUsageRecords: usageApi.listTenantUsageRecords }));
vi.mock("@/platform/auth/activation", () => ({ showActivationCredential: vi.fn() }));

const user = {
  userId: "user-1",
  tenantId: "tenant-1",
  username: "alice",
  email: "alice@example.com",
  status: 1,
  credentialState: "active" as const,
  balanceUsd: 12.5,
  createdTime: 1_700_000_000_000,
};

describe("TenantUserDetailWorkspace", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    platformApi.getUsers.mockResolvedValue({ items: [user], total: 1 });
    platformApi.getUserRechargeRecords.mockResolvedValue({ items: [], total: 0 });
    platformApi.resetUserPassword.mockResolvedValue({ activationToken: "token", activationExpiresIn: 3600 });
    platformApi.deleteEndUser.mockResolvedValue({ success: true });
    aiApi.listMyGroups.mockResolvedValue({ items: [] });
    aiApi.listUserGroups.mockResolvedValue({ items: [] });
    aiApi.listUserLimitPolicies.mockResolvedValue({ items: [] });
    usageApi.listTenantUsageRecords.mockResolvedValue({
      stats: { requests: 0, errors: 0, interruptions: 0, user_charged_micro: 0, user_refunded_micro: 0 },
      records: [],
    });
  });

  it("loads the route user and its cross-feature activity data", async () => {
    const { wrapper } = await mountWorkspace();

    expect(platformApi.getUsers).toHaveBeenCalledWith(
      { userId: "user-1", page: 1, size: 1 },
      expect.any(AbortSignal),
    );
    expect(usageApi.listTenantUsageRecords).toHaveBeenCalledWith(
      expect.objectContaining({ user_id: "user-1", limit: 8 }),
      expect.any(AbortSignal),
    );
    expect(aiApi.listUserGroups).toHaveBeenCalledWith("user-1");
    expect(aiApi.listUserLimitPolicies).toHaveBeenCalledWith("user-1");
    expect(platformApi.getUserRechargeRecords).toHaveBeenCalledWith(
      { page: 1, size: 8, userId: "user-1" },
      expect.any(AbortSignal),
    );
    expect(wrapper.find("[data-testid='overview-user']").attributes("data-user-id")).toBe("user-1");
    wrapper.unmount();
  });

  it("rejects a similar username and an unrelated usage row instead of exposing either result", async () => {
    platformApi.getUserRechargeRecords.mockResolvedValue({
      items: [{ userId: "user-10", username: "alice2", orderId: "wrong-order" }],
      total: 1,
    });
    usageApi.listTenantUsageRecords.mockResolvedValue({
      stats: { requests: 1, errors: 0, interruptions: 0, user_charged_micro: 10, user_refunded_micro: 0 },
      records: [{ user_id: "user-10", request_id: "not-for-this-user", charge: {} }],
    });
    const scope = effectScope();
    const overview = scope.run(() => useTenantUserOverview("user-1"))!;
    await flushPromises();
    expect(overview.rechargeRecords.value).toEqual([]);
    expect(overview.aiUsageLogs.value).toEqual([]);
    expect(overview.checks.value).toMatchObject({ usage: false, recharge: false });
    expect(overview.riskSignals.value.some((signal) => signal.id === "unknown")).toBe(true);
    scope.stop();
  });

  it("counts only enabled groups, preserving default access and user-specific overrides", async () => {
    aiApi.listMyGroups.mockResolvedValue({
      items: [
        { id: "default", status: "active", user_default_visible: true, default_user_multiplier: 1 },
        { id: "assigned", status: "active", user_default_visible: false, default_user_multiplier: 2 },
        { id: "disabled", status: "disabled", user_default_visible: true },
        { id: "other", status: "active", user_default_visible: false },
      ],
    });
    aiApi.listUserGroups.mockResolvedValue({
      items: [{ group_id: "assigned", multiplier_override: 1.2 }, { group_id: "disabled" }],
    });
    const scope = effectScope();
    const overview = scope.run(() => useTenantUserOverview("user-1"))!;
    await flushPromises();
    expect(overview.groupSummary.value).toEqual({
      totalAvailable: 3,
      accessible: 2,
      defaultVisible: 1,
      customBindings: 1,
    });
    expect(overview.accessibleGroups.value.map((row) => row.effectiveUserMultiplier)).toEqual([1, 1.2]);
    expect(overview.riskSignals.value.map((row) => row.id)).toEqual(["checked"]);
    scope.stop();
  });

  it("keeps a working recharge section when group or usage reads fail without claiming everything is normal", async () => {
    platformApi.getUserRechargeRecords.mockResolvedValue({
      items: [{ userId: "user-1", orderId: "right-order" }],
      total: 1,
    });
    aiApi.listMyGroups.mockRejectedValue(new Error("invalid response"));
    usageApi.listTenantUsageRecords.mockRejectedValue(new Error("diagnostic details"));
    const scope = effectScope();
    const overview = scope.run(() => useTenantUserOverview("user-1"))!;
    await flushPromises();
    expect(overview.checks.value).toEqual({ recharge: true, policy: true, groups: false, usage: false });
    expect(overview.rechargeRecords.value[0]?.orderId).toBe("right-order");
    expect(overview.riskSignals.value.map((item) => item.id)).toEqual(["unknown"]);
    expect(overview.warnings.value.join("")).not.toContain("diagnostic details");
    scope.stop();
  });

  it("aborts a previous account and clears any old information when the route changes", async () => {
    let finish!: (page: unknown) => void;
    platformApi.getUsers
      .mockReturnValueOnce(
        new Promise((resolve) => {
          finish = resolve;
        }),
      )
      .mockResolvedValueOnce({
        items: [{ ...user, userId: "user-2", credentialState: "pending_activation" }],
        total: 1,
      });
    const selected = ref("user-1");
    const scope = effectScope();
    const overview = scope.run(() => useTenantUserOverview(selected))!;
    const firstSignal = platformApi.getUsers.mock.calls[0][1];
    selected.value = "user-2";
    await flushPromises();
    expect(firstSignal.aborted).toBe(true);
    finish({ items: [user], total: 1 });
    await flushPromises();
    expect(overview.user.value?.userId).toBe("user-2");
    expect(overview.riskSignals.value[0].id).toBe("activation");
    selected.value = " ";
    await flushPromises();
    expect(overview.user.value).toBeNull();
    expect(overview.loading.value).toBe(false);
    expect(platformApi.getUsers).toHaveBeenCalledTimes(2);
    scope.stop();
  });

  it("does not fall back to the first available profile if the requested user is missing", async () => {
    platformApi.getUsers.mockResolvedValue({ items: [{ ...user, userId: "someone-else" }], total: 999 });
    const scope = effectScope();
    const overview = scope.run(() => useTenantUserOverview("user-1"))!;
    await flushPromises();
    expect(overview.user.value).toBeNull();
    expect(overview.checks.value.recharge).toBe(false);
    expect(platformApi.getUsers).toHaveBeenCalledTimes(1);
    scope.stop();
  });

  it("keeps refresh and back navigation inside the workspace boundary", async () => {
    const { router, wrapper } = await mountWorkspace();

    await wrapper.get("[data-testid='overview-refresh']").trigger("click");
    await flushPromises();
    expect(platformApi.getUsers).toHaveBeenCalledTimes(2);

    await wrapper.get("[data-testid='overview-back']").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/tenant/users/directory");
    wrapper.unmount();
  });

  it("handles password reset and deletion from the detail actions", async () => {
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    const { router, wrapper } = await mountWorkspace();

    await wrapper.get("[data-testid='overview-reset-password']").trigger("click");
    await flushPromises();
    expect(platformApi.resetUserPassword).toHaveBeenCalledWith("user-1");

    await wrapper.get("[data-testid='overview-delete-user']").trigger("click");
    await flushPromises();
    expect(platformApi.deleteEndUser).toHaveBeenCalledWith("user-1");
    expect(router.currentRoute.value.fullPath).toBe("/tenant/users/directory");
    wrapper.unmount();
  });
});

async function mountWorkspace() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/tenant/users/directory/:userId", component: TenantUserDetailWorkspace },
      { path: "/tenant/users/directory", component: { template: "<div />" } },
    ],
  });
  await router.push("/tenant/users/directory/user-1");
  await router.isReady();

  const wrapper = shallowMount(TenantUserDetailWorkspace, {
    global: {
      plugins: [router],
      stubs: {
        PortalPagePanel: { template: "<main><slot /></main>" },
        UserOverviewHero: {
          props: ["userId", "user"],
          emits: ["back", "refresh", "reset-password", "delete-user"],
          template:
            "<div data-testid='overview-user' :data-user-id='user?.userId || userId'><button data-testid='overview-refresh' @click='$emit(\"refresh\")'>刷新</button><button data-testid='overview-back' @click='$emit(\"back\")'>返回</button><button data-testid='overview-reset-password' @click='$emit(\"reset-password\")'>重置密码</button><button data-testid='overview-delete-user' @click='$emit(\"delete-user\")'>删除用户</button></div>",
        },
        UserOverviewMetrics: { template: "<div />" },
        UserOverviewActivityGrid: { template: "<div />" },
        UserOverviewControlGrid: { template: "<div />" },
        UserEditDialog: { template: "<div />" },
        UserGroupPolicyDialog: { template: "<div />" },
      },
    },
  });
  await flushPromises();
  return { router, wrapper };
}
