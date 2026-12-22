import { flushPromises, mount } from "@vue/test-utils";
import ElementPlus from "element-plus";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import CustomerAccountWorkspace from "./CustomerAccountWorkspace.vue";

const getBalance = vi.hoisted(() => vi.fn());

vi.mock("@/api/platformCustomer", () => ({
  platformCustomerApi: { getBalance }
}));

const balance = {
  currency: "USD",
  totalUsd: 20,
  usedUsd: 7.5,
  remainingUsd: 12.5,
  availableUsd: 12.5,
  permanentUsd: 10,
  timedUsd: 2.5,
  outstandingDebtMicroUsd: 0,
  serviceState: "active",
  balanceLots: [{
    balanceLotId: "lot-1",
    totalUsd: 10,
    remainingUsd: 8,
    createdAt: "2026-08-01T00:00:00Z",
    expiresAt: "2099-08-01T00:00:00Z",
    source: "套餐充值"
  }]
};

describe("CustomerAccountWorkspace", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    getBalance.mockResolvedValue(balance);
  });

  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("loads the balance and renders effective credit lots", async () => {
    const wrapper = await mountWorkspace();

    expect(getBalance).toHaveBeenCalledWith(true);
    expect(wrapper.text()).toContain("$12.50");
    expect(wrapper.text()).toContain("套餐充值");
    expect(wrapper.text()).toContain("可用");
    wrapper.unmount();
  });

  it("refreshes the customer balance from the workspace action", async () => {
    const wrapper = await mountWorkspace();
    const refreshButton = wrapper.findAll("button").find((button) => button.text().includes("立即刷新"));
    expect(refreshButton).toBeDefined();

    await refreshButton!.trigger("click");
    await flushPromises();
    expect(getBalance).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });
});

async function mountWorkspace() {
  const wrapper = mount(CustomerAccountWorkspace, {
    attachTo: document.body,
    global: { plugins: [ElementPlus] }
  });
  await flushPromises();
  return wrapper;
}

it("keeps the newest balance when older requests finish last", async () => {
  getBalance.mockReset();
  let resolveOld!: (value: typeof balance) => void;
  let resolveNew!: (value: typeof balance) => void;
  getBalance.mockResolvedValueOnce(balance)
    .mockReturnValueOnce(new Promise<typeof balance>(resolve => { resolveOld = resolve; }))
    .mockReturnValueOnce(new Promise<typeof balance>(resolve => { resolveNew = resolve; }));
  const wrapper = await mountWorkspace();
  const refreshButton = wrapper.findAll("button").find(button => button.text().includes("立即刷新"))!;
  const click1 = refreshButton.trigger("click");
  const click2 = refreshButton.trigger("click");
  await Promise.all([click1, click2]);
  expect(getBalance).toHaveBeenCalledTimes(3);
  resolveNew({ ...balance, availableUsd: 21, remainingUsd: 21 });
  await flushPromises();
  expect(wrapper.text()).toContain("$21.00");
  resolveOld({ ...balance, availableUsd: 3, remainingUsd: 3 });
  await flushPromises();
  expect(wrapper.text()).toContain("$21.00");
  expect(wrapper.text()).not.toContain("$3.00");
  wrapper.unmount();
});
