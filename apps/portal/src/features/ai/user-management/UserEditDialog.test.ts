import { flushPromises, mount } from "@vue/test-utils";
import ElementPlus from "element-plus";
import { beforeEach, describe, expect, it, vi } from "vitest";

import UserEditDialog from "./UserEditDialog.vue";

const platformApi = vi.hoisted(() => ({
  updateEndUser: vi.fn(),
}));
const aiApi = vi.hoisted(() => ({
  listUserLimitPolicies: vi.fn(),
  upsertUserLimitPolicy: vi.fn(),
}));

vi.mock("@/api/platformTenant", () => ({
  platformTenantApi: platformApi,
}));

vi.mock("@/api/aiTenant", () => ({
  aiTenantApi: aiApi,
}));

const user = {
  userId: "user-1",
  tenantId: "tenant-1",
  username: "alice",
  email: "old@example.com",
  phone: "13800000000",
  internalNote: "旧备注",
  status: 1,
  credentialState: "active" as const,
  balanceUsd: 0,
  createdTime: 1_700_000_000_000,
};

describe("UserEditDialog", () => {
  beforeEach(() => {
    platformApi.updateEndUser.mockReset();
    platformApi.updateEndUser.mockResolvedValue({ message: "ok" });
    aiApi.listUserLimitPolicies.mockReset();
    aiApi.listUserLimitPolicies.mockResolvedValue({
      items: [{ scope_type: "user", scope_id: user.userId, concurrency_limit: 3, status: "active" }],
    });
    aiApi.upsertUserLimitPolicy.mockReset();
    aiApi.upsertUserLimitPolicy.mockResolvedValue({});
  });

  it("saves contact fields, tenant-only note, and concurrency", async () => {
    const wrapper = mount(UserEditDialog, {
      props: { open: true, user },
      global: {
        plugins: [ElementPlus],
        stubs: { teleport: true },
      },
    });
    await flushPromises();

    const contactInputs = wrapper.findAll('input[placeholder="未填写"]');
    expect(contactInputs).toHaveLength(2);
    await contactInputs[0].setValue("new@example.com");
    await contactInputs[1].setValue("13900000000");
    await wrapper.get("textarea").setValue("  新内部备注  ");
    const concurrencyInput = wrapper.get('input[placeholder="留空不单独设置上限"]');
    expect((concurrencyInput.element as HTMLInputElement).value).toBe("3");
    await concurrencyInput.setValue("5");

    const saveButtons = wrapper.findAll("button").filter((button) => button.text() === "保存");
    expect(saveButtons).toHaveLength(1);
    await saveButtons[0].trigger("click");
    await flushPromises();

    expect(platformApi.updateEndUser).toHaveBeenCalledWith("user-1", {
      email: "new@example.com",
      phone: "13900000000",
      internalNote: "新内部备注",
    });
    expect(aiApi.upsertUserLimitPolicy).toHaveBeenCalledWith("user-1", {
      concurrency_limit: 5,
      status: "active",
    });
    expect(wrapper.emitted("saved")).toHaveLength(1);
    expect(wrapper.emitted("close")).toHaveLength(1);
  });

  async function mountEdit() {
    const wrapper = mount(UserEditDialog, {
      props: { open: true, user },
      global: { plugins: [ElementPlus], stubs: { teleport: true } },
    });
    await flushPromises();
    return wrapper;
  }
  it("keeps an unknown limit intact when saving just a note", async () => {
    aiApi.listUserLimitPolicies.mockRejectedValueOnce(new Error("raw response"));
    const wrapper = await mountEdit();
    expect(wrapper.text()).toContain("原有上限会保留");
    expect(wrapper.text()).not.toContain("raw response");
    await wrapper.get("textarea").setValue("已核对");
    await wrapper.get("button.el-button--primary:not(.is-link)").trigger("click");
    await flushPromises();
    expect(platformApi.updateEndUser).toHaveBeenCalledWith(user.userId, { internalNote: "已核对" });
    expect(aiApi.upsertUserLimitPolicy).not.toHaveBeenCalled();
    wrapper.unmount();
  });
  it("does not turn an existing unlimited value of zero into a one-request limit", async () => {
    aiApi.listUserLimitPolicies.mockResolvedValueOnce({
      items: [
        {
          scope_type: "user",
          scope_id: user.userId,
          status: "active",
          concurrency_limit: 0,
        },
      ],
    });
    const wrapper = await mountEdit();
    expect(wrapper.get("button.el-button--primary").attributes("disabled")).toBeDefined();
    await wrapper.get("textarea").setValue("只改备注");
    await wrapper.get("button.el-button--primary").trigger("click");
    await flushPromises();
    expect(aiApi.upsertUserLimitPolicy).not.toHaveBeenCalled();
    expect(platformApi.updateEndUser).toHaveBeenCalledWith(user.userId, { internalNote: "只改备注" });
    wrapper.unmount();
  });

  it("does not reactivate a disabled limit when changing contact information", async () => {
    aiApi.listUserLimitPolicies.mockResolvedValueOnce({
      items: [{ scope_type: "user", scope_id: user.userId, status: "disabled", concurrency_limit: 3 }],
    });
    const wrapper = await mountEdit();
    await wrapper.get("textarea").setValue("");
    await wrapper.get("button.el-button--primary").trigger("click");
    await flushPromises();
    expect(platformApi.updateEndUser).toHaveBeenCalledWith(user.userId, { internalNote: "" });
    expect(aiApi.upsertUserLimitPolicy).not.toHaveBeenCalled();
    wrapper.unmount();
  });
  it("saves a limit change without rewriting contact fields", async () => {
    const wrapper = await mountEdit();
    await wrapper.get('input[placeholder="留空不单独设置上限"]').setValue("4");
    await wrapper.get("button.el-button--primary").trigger("click");
    await flushPromises();
    expect(platformApi.updateEndUser).not.toHaveBeenCalled();
    expect(aiApi.listUserLimitPolicies).toHaveBeenCalledTimes(2);
    expect(aiApi.upsertUserLimitPolicy).toHaveBeenCalledWith(user.userId, {
      concurrency_limit: 4,
      status: "active",
    });
    wrapper.unmount();
  });
  it("stops both writes if someone else changed the limit during review", async () => {
    const wrapper = await mountEdit();
    aiApi.listUserLimitPolicies.mockResolvedValueOnce({
      items: [{ scope_type: "user", scope_id: user.userId, status: "active", concurrency_limit: 7 }],
    });
    await wrapper.get("textarea").setValue("调整上限");
    await wrapper.get('input[placeholder="留空不单独设置上限"]').setValue("6");
    await wrapper.get("button.el-button--primary").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("上限已变化");
    expect(platformApi.updateEndUser).not.toHaveBeenCalled();
    expect(aiApi.upsertUserLimitPolicy).not.toHaveBeenCalled();
    wrapper.unmount();
  });
  it("ignores an earlier user's delayed limit", async () => {
    let finish!: (value: unknown) => void;
    aiApi.listUserLimitPolicies.mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    );
    const wrapper = await mountEdit();
    aiApi.listUserLimitPolicies.mockResolvedValueOnce({
      items: [{ scope_type: "user", scope_id: "other", status: "active", concurrency_limit: 7 }],
    });
    await wrapper.setProps({ user: { ...user, userId: "other" } });
    await flushPromises();
    finish({ items: [{ scope_type: "user", scope_id: user.userId, status: "active", concurrency_limit: 2 }] });
    await flushPromises();
    expect((wrapper.get('input[placeholder="留空不单独设置上限"]').element as HTMLInputElement).value).toBe(
      "7",
    );
    wrapper.unmount();
  });
});
