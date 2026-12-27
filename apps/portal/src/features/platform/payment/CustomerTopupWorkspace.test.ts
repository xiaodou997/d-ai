import { flushPromises, shallowMount } from "@vue/test-utils";
import ElementPlus from "element-plus";
import { beforeEach, describe, expect, it, vi } from "vitest";

import CustomerTopupWorkspace from "./CustomerTopupWorkspace.vue";

const api = vi.hoisted(() => ({
  getTopupConfig: vi.fn(),
  listTopupOrders: vi.fn(),
  createTopupOrder: vi.fn(),
  getTopupOrder: vi.fn()
}));

vi.mock("@/api/platformCustomer", () => ({ platformCustomerApi: api }));

const config = {
  enabled: true,
  currency: "USD",
  feeRateBp: 160,
  minMicroUsd: 10_000_000,
  maxMicroUsd: 10_000_000_000,
  packages: [{
    id: "pkg-10",
    name: "基础额度包",
    paymentAmountMicroUsd: 10_000_000,
    feeEnabled: true,
    enabled: true,
    sortOrder: 1
  }]
};

describe("CustomerTopupWorkspace", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.getTopupConfig.mockResolvedValue(config);
    api.listTopupOrders.mockResolvedValue({ items: [], total: 0, page: 1, size: 20 });
    api.createTopupOrder.mockResolvedValue({
      orderId: "order-1",
      codeUrl: "https://pay.example/qr",
      paymentCurrency: "CNY",
      paymentAmountMinor: 7200,
      grossAmountMicroUsd: 10_000_000,
      feeAmountMicroUsd: 160_000,
      giftAmountMicroUsd: 0,
      creditedAmountMicroUsd: 10_840_000,
      topupMode: "package",
      status: "created",
      expiresAt: Date.now() + 300_000
    });
  });

  it("loads top-up configuration and paged orders", async () => {
    const wrapper = await mountWorkspace();

    expect(api.getTopupConfig).toHaveBeenCalledOnce();
    expect(api.listTopupOrders).toHaveBeenCalledWith({ page: 1, size: 20 }, expect.any(AbortSignal));
    expect(wrapper.text()).toContain("基础额度包");
    expect(wrapper.text()).toContain("选择充值金额");
    wrapper.unmount();
  });

  it("shows independent load failures and retries reads without creating a payment", async () => {
    api.getTopupConfig.mockRejectedValueOnce(new Error("offline"));
    api.listTopupOrders.mockRejectedValueOnce(new Error("offline"));
    const wrapper = await mountWorkspace();
    expect(wrapper.findAll('[role="alert"]')).toHaveLength(2);
    expect(wrapper.text()).not.toContain("在线充值暂未开放");
    await wrapper.findAll("button").find(b=>b.text()==="重新加载配置")!.trigger("click");
    await flushPromises();
    expect(wrapper.findAll('[role="alert"]')).toHaveLength(1);
    expect(wrapper.find("button.package-card").exists()).toBe(true);
    await wrapper.findAll("button").find(b=>b.text()==="重新加载订单")!.trigger("click");
    await flushPromises();
    expect(wrapper.findAll('[role="alert"]')).toHaveLength(0);
    expect(api.createTopupOrder).not.toHaveBeenCalled();
    wrapper.unmount();
    expect(api.getTopupConfig.mock.lastCall![0].aborted).toBe(true);
    expect(api.listTopupOrders.mock.lastCall![1].aborted).toBe(true);
  });

  it("keeps one creation in flight across fast package selections", async () => {
    api.createTopupOrder.mockReturnValueOnce(new Promise(()=>{}));
    const wrapper=await mountWorkspace();
    const card=wrapper.get("button.package-card");
    await Promise.all([card.trigger("click"),card.trigger("click")]);
    expect(api.createTopupOrder).toHaveBeenCalledOnce();
    expect(card.attributes("disabled")).toBeDefined();
    wrapper.unmount();
  });

  it("creates a package order inside the payment workspace", async () => {
    const wrapper = await mountWorkspace();

    await wrapper.get("button.package-card").trigger("click");
    await flushPromises();

    expect(api.createTopupOrder).toHaveBeenCalledWith({ packageId: "pkg-10" });
    expect(wrapper.findComponent({ name: "PortalQrPayDialog" }).exists()).toBe(true);
    wrapper.unmount();
  });
});

async function mountWorkspace() {
  const wrapper = shallowMount(CustomerTopupWorkspace, {
    global: {
      plugins: [ElementPlus],
      stubs: {
        PortalPagePanel: { template: "<main><slot /><slot name='pagination' /></main>" },
        PortalQrPayDialog: { name: "PortalQrPayDialog", template: "<div data-testid='qr-dialog' />" },
        DsButton: { template: "<button><slot /></button>" },
        DsTable: { template: "<div><slot /></div>" },
        DsPagination: { template: "<div />" }
      }
    }
  });
  await flushPromises();
  return wrapper;
}
