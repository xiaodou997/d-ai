import { defineComponent } from "vue";
import { flushPromises, shallowMount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";

import CustomerWorkspace from "./CustomerWorkspace.vue";

const api = vi.hoisted(() => ({
  listMyGroups: vi.fn(),
  listWorkspaceChatSessions: vi.fn(),
  listWorkspaceImageJobs: vi.fn()
}));
const balanceApi = vi.hoisted(() => ({ getBalance: vi.fn() }));
const usageApi = vi.hoisted(() => ({
  getUsageOverview: vi.fn(),
  listCustomerUsageRecords: vi.fn()
}));
const router = vi.hoisted(() => ({ push: vi.fn() }));

vi.mock("@/api/aiCustomer", () => ({ aiCustomerApi: api }));
vi.mock("@/api/platformCustomer", () => ({ platformCustomerApi: balanceApi }));
vi.mock("@/features/ai/usage", () => usageApi);
vi.mock("vue-router", () => ({ useRouter: () => router }));
vi.mock("echarts/core", () => ({
  init: vi.fn(() => ({ dispose: vi.fn(), resize: vi.fn(), setOption: vi.fn() })),
  use: vi.fn()
}));
vi.mock("echarts/charts", () => ({ LineChart: {}, PieChart: {} }));
vi.mock("echarts/components", () => ({ GridComponent: {}, LegendComponent: {}, TooltipComponent: {} }));
vi.mock("echarts/renderers", () => ({ CanvasRenderer: {} }));

const PanelStub = defineComponent({
  template: "<div><slot name=\"actions\" /><slot /></div>"
});
const CardStub = defineComponent({
  template: "<section><slot name=\"header\" /><slot name=\"actions\" /><slot /></section>"
});
const ButtonStub = defineComponent({
  emits: ["click"],
  template: "<button @click=\"$emit('click')\"><slot /></button>"
});

describe("CustomerWorkspace", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.listMyGroups.mockResolvedValue({ items: [{ id: "group-1", name: "默认分组", status: "active", effective_user_multiplier: 1.25 }] });
    api.listWorkspaceChatSessions.mockResolvedValue({ items: [{ id: "session-1", title: "最近对话", model_code: "gpt-5" }] });
    api.listWorkspaceImageJobs.mockResolvedValue({ items: [] });
    balanceApi.getBalance.mockResolvedValue({ remainingUsd: 12.5, availableUsd: 10, outstandingDebtMicroUsd: 2500000 });
    usageApi.listCustomerUsageRecords.mockResolvedValue({ items: [] });
    usageApi.getUsageOverview.mockResolvedValue({
      total: { user_charged_micro: 1200000, user_refunded_micro: 200000, input_tokens: 10, output_tokens: 20,
        token_samples: 2, total_tokens: 30, requests: 2, errors: 0 },
      days: [], models: []
    });
  });

  it("loads the customer overview and routes through workspace actions", async () => {
    const wrapper = shallowMount(CustomerWorkspace, {
      global: {
        stubs: {
          PortalPagePanel: PanelStub,
          PortalContentCard: CardStub,
          PortalMetricGrid: true,
          DsTable: true,
          DsTag: true,
          PortalImageJobTable: true,
          UsageCostCell: true,
          UsageTag: true,
          UsageTokenCell: true,
          ElButton: ButtonStub,
          DsButton: ButtonStub,
          DsSelect: true,
          CustomerUsageCharts: true,
          ElSelect: true,
          ElOption: true,
          ElAlert: true
        }
      }
    });
    await flushPromises();

    expect(api.listMyGroups).toHaveBeenCalledOnce();
    expect(api.listWorkspaceChatSessions).toHaveBeenCalledWith({ limit: 6 }, expect.any(AbortSignal));
    expect(api.listWorkspaceImageJobs).toHaveBeenCalledWith({ limit: 6 }, expect.any(AbortSignal));
    expect(balanceApi.getBalance).toHaveBeenCalledWith(false);
    expect(usageApi.listCustomerUsageRecords).toHaveBeenCalledWith(
      { limit: 10, request_source: undefined, date_from: expect.any(String), date_to: expect.any(String) },
      expect.any(AbortSignal)
    );

    const [{ from, to, time_zone }] = usageApi.getUsageOverview.mock.calls[0];
    expect(time_zone).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone);
    expect(usageApi.listCustomerUsageRecords.mock.calls[0][0]).toMatchObject({ date_from: from, date_to: to });
    await wrapper.findAll("button").find((button) => button.text() === "使用记录")!.trigger("click");
    expect(router.push).toHaveBeenCalledWith({
      path: "/customer/usage",
      query: { from, to, source: undefined },
      state: { reportVisit: expect.any(String) }
    });

    await wrapper.findAll("button").find((button) => button.text() === "进入对话")!.trigger("click");
    expect(router.push).toHaveBeenCalledWith("/customer/workbench/chat");

    await wrapper.findAll("button").find((button) => button.text() === "进入生图")!.trigger("click");
    expect(router.push).toHaveBeenCalledWith("/customer/workbench/images");

    wrapper.unmount();
  });
});
