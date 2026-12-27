import { defineComponent } from "vue";
import { flushPromises, shallowMount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";

import TenantDashboardWorkspace from "./TenantDashboardWorkspace.vue";

const aiApi = vi.hoisted(() => ({
  getDashboardSummary: vi.fn(),
  getDashboardTopModels: vi.fn(),
  listApiKeys: vi.fn(),
  listDashboardRecentErrors: vi.fn(),
  listAvailableModels: vi.fn(),
  listMyGroups: vi.fn(),
}));
const tenantApi = vi.hoisted(() => ({ listEndUsers: vi.fn() }));
const usageApi = vi.hoisted(() => ({ getUsageOverview: vi.fn() }));
const router = vi.hoisted(() => ({ push: vi.fn() }));

vi.mock("@/api/aiTenant", () => ({ aiTenantApi: aiApi, formatUSD: (value: number) => `$${value.toFixed(2)}` }));
vi.mock("@/api/tenant", () => ({ tenantApi }));
vi.mock("@/features/ai/usage", () => ({ getUsageOverview: usageApi.getUsageOverview }));
vi.mock("vue-router", () => ({ useRouter: () => router }));

const PanelStub = defineComponent({ template: '<div><slot name="actions" /><slot /></div>' });
const RangeStub = defineComponent({
  emits: ["update:modelValue"],
  template: "<button data-range @click=\"$emit('update:modelValue', '7d')\">切换范围</button>",
});
const ButtonStub = defineComponent({
  emits: ["click"],
  template: "<button @click=\"$emit('click')\"><slot /></button>",
});

const global = {
  stubs: {
    PortalPagePanel: PanelStub,
    TenantWorkbenchRangeTabs: RangeStub,
    AiWorkbenchMetricsSection: true,
    AiWorkbenchChartsSection: true,
    AiWorkbenchQualitySection: true,
    DsButton: ButtonStub,
    ElDatePicker: defineComponent({ name: "ElDatePicker", emits: ["update:modelValue", "change"], template: "<div />" }),
    ElButton: ButtonStub,
  },
};

describe("TenantDashboardWorkspace", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    aiApi.listMyGroups.mockResolvedValue({ items: [], total: 2 });
    aiApi.listAvailableModels.mockResolvedValue({ items: [{ model_code: "gpt-5" }], total: 1 });
    aiApi.listApiKeys.mockResolvedValue({ items: [{ id: "key-1" }], total: 1 });
    aiApi.getDashboardSummary.mockResolvedValue({
      total_requests: 10,
      successful_requests: 9,
      total_tokens: 100,
      avg_latency_ms: 120,
    });
    aiApi.getDashboardTopModels.mockResolvedValue({ items: [], total: 0 });
    aiApi.listDashboardRecentErrors.mockResolvedValue({ items: [], total: 0 });
    tenantApi.listEndUsers.mockResolvedValue({ items: [], total: 0, page: 1, size: 200 });
    usageApi.getUsageOverview.mockResolvedValue({
      total: { requests: 1200, errors: 120, total_tokens: 12000, token_samples: 1100, avg_total_ms: 50 },
      models: [],
      sources: [
        { key: "web_chat", requests: 1200, errors: 120, user_charged_micro: 100, user_refunded_micro: 100 },
      ],
      users: [
        {
          key: "u1",
          user_name: "小蓝",
          requests: 1200,
          errors: 120,
          user_charged_micro: 100,
          user_refunded_micro: 50,
        },
      ],
    });
  });

  it("loads tenant access, usage and quality data for the default range", async () => {
    const wrapper = shallowMount(TenantDashboardWorkspace, { global });
    await flushPromises();

    expect(aiApi.listMyGroups).toHaveBeenCalledOnce();
    expect(aiApi.listAvailableModels).toHaveBeenCalledOnce();
    expect(aiApi.listApiKeys).toHaveBeenCalledOnce();
    expect(aiApi.getDashboardSummary).not.toHaveBeenCalled();
    expect(tenantApi.listEndUsers).not.toHaveBeenCalled();
    expect(usageApi.getUsageOverview).toHaveBeenCalledWith(
      { from: expect.any(String), to: expect.any(String) },
      expect.any(AbortSignal),
    );
    expect(wrapper.getComponent({ name: "AiWorkbenchChartsSection" }).props("sourceItems")[0]).toMatchObject({
      requestCount: 1200,
      shareText: "100%",
      errorRateText: "10%",
      amountText: "$0.00",
    });
    expect(wrapper.getComponent({ name: "AiWorkbenchQualitySection" }).props("userInsights")[0]).toMatchObject({
      userLabel: "小蓝",
      amountText: "$0.00005",
    });

    wrapper.unmount();
  });

  it("refreshes only range-bound data when the analysis range changes", async () => {
    const wrapper = shallowMount(TenantDashboardWorkspace, { global });
    await flushPromises();

    await wrapper.get("[data-range]").trigger("click");
    await flushPromises();

    expect(aiApi.getDashboardSummary).not.toHaveBeenCalled();
    expect(aiApi.getDashboardTopModels).not.toHaveBeenCalled();
    expect(aiApi.listDashboardRecentErrors).not.toHaveBeenCalled();
    expect(usageApi.getUsageOverview).toHaveBeenCalledTimes(2);
    expect(aiApi.listMyGroups).toHaveBeenCalledOnce();
    expect(tenantApi.listEndUsers).not.toHaveBeenCalled();
    const [range, signal] = usageApi.getUsageOverview.mock.calls[1];
    expect(Date.parse(range.to) - Date.parse(range.from)).toBe(7 * 86_400_000);
    expect(usageApi.getUsageOverview.mock.calls[0][1].aborted).toBe(true);
    expect(signal.aborted).toBe(false);

    wrapper.unmount();
  });

  it("applies only a valid custom interval and drills into the exact successful window", async () => {
    const wrapper = shallowMount(TenantDashboardWorkspace, { global });
    await flushPromises();
    wrapper.getComponent(RangeStub).vm.$emit("update:modelValue", "custom");
    await flushPromises();
    expect(usageApi.getUsageOverview).toHaveBeenCalledOnce();
    const picker = wrapper.getComponent({ name: "ElDatePicker" });
    const start = new Date("2026-08-01T12:00:00+08:00");
    const end = new Date("2026-08-02T14:00:00+08:00");
    picker.vm.$emit("change", [start, new Date("2027-08-01")]);
    await flushPromises();
    expect(wrapper.get('[role="alert"]').text()).toContain("93 天");
    expect(usageApi.getUsageOverview).toHaveBeenCalledOnce();
    picker.vm.$emit("update:modelValue", [start, end]);
    await flushPromises();
    expect(usageApi.getUsageOverview).toHaveBeenCalledOnce();
    picker.vm.$emit("change", [start, end]);
    await flushPromises();
    const query = { from: start.toISOString(), to: end.toISOString() };
    expect(usageApi.getUsageOverview).toHaveBeenLastCalledWith(query, expect.any(AbortSignal));
    usageApi.getUsageOverview.mockRejectedValueOnce(new Error("unavailable"));
    await wrapper
      .findAll("button")
      .find((b) => b.text() === "刷新")!
      .trigger("click");
    await flushPromises();
    expect(wrapper.get('[role="alert"]').text()).toContain("保留上次成功结果");
    await wrapper
      .findAll("button")
      .find((b) => b.text() === "查看本期记录")!
      .trigger("click");
    expect(router.push).toHaveBeenCalledWith({ path: "/tenant/ai/usage", query, state: { reportVisit: expect.any(String) } });
    wrapper.getComponent(RangeStub).vm.$emit("update:modelValue", "7d");
    await flushPromises();
    wrapper.getComponent(RangeStub).vm.$emit("update:modelValue", "custom");
    await flushPromises();
    expect(usageApi.getUsageOverview).toHaveBeenLastCalledWith(query, expect.any(AbortSignal));
    wrapper.unmount();
  });

  it("does not report failed reads as zero activity", async () => {
    usageApi.getUsageOverview.mockRejectedValueOnce(new Error("offline"));
    const wrapper = shallowMount(TenantDashboardWorkspace, { global });
    await flushPromises();
    expect(wrapper.get('[role="alert"]').text()).toContain("用量数据暂时无法加载");
    expect(wrapper.getComponent({ name: "AiWorkbenchMetricsSection" }).props("signalMetrics")[0].value).toBe(
      "—",
    );
    await wrapper.get('[role="alert"] button').trigger("click");
    await flushPromises();
    expect(wrapper.find('[role="alert"]').exists()).toBe(false);
    wrapper.unmount();
  });
});
