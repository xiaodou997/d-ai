import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import UserAccessDrawer from "./UserAccessDrawer.vue";

const read = vi.hoisted(() => vi.fn());
vi.mock("@/api/userAccessCheck", () => ({ checkUserAccess: read }));

const user = { userId: "one", username: "小蓝", tenantId: "t" };
const ready = {
  tenant_id: "t", user_id: "one", kind: "chat", checked_at: "2026-12-28T10:01:00Z",
  group_id: "g", groups: [{ id: "g", name: "基础组" }], model: "m", models: ["m"],
  checks: [{key: "line", state: "ok", message: "已核对线路"}],
};

function render() {
  return mount(UserAccessDrawer, {
    props: { role: "tenant", user },
    global: { stubs: {
      DsDrawer: { template: "<section><slot/><slot name='footer'/></section>" },
      DsTabs: true, DsSkeleton: true, RouterLink: true,
    } },
  });
}
describe("operator access checks", () => {
  beforeEach(() => read.mockReset());
  it("ignores a late response after changing users even if cancellation is ignored", async () => {
    let first!: (value: typeof ready) => void;
    read.mockImplementationOnce(() => new Promise(resolve => { first = resolve; }));
    read.mockResolvedValueOnce({ ...ready, user_id: "two", checks: [{key:"account", state:"action", message:"此用户已停用"}] });
    const page = render();
    await page.setProps({ user: { ...user, userId: "two" } });
    await flushPromises();
    expect(read.mock.calls[0][3].aborted).toBe(true);
    first(ready);
    await flushPromises();
    expect(page.text()).toContain("此用户已停用");
    expect(page.text()).not.toContain("已核对线路");
    page.unmount();
  });
  it.each([{ tenant_id: "wrong" }, { user_id: "someone" }, { kind: "image" }, { checks: [] }, { checks: [{ key: "tenant", state: "ok" }] }])(
    "rejects an incomplete or mismatched response %j", async fields => {
      read.mockResolvedValueOnce({ ...ready, ...fields });
      const page = render();
      await flushPromises();
      expect(page.text()).toContain("暂时无法核对");
      expect(page.text()).not.toContain("未发现异常");
      page.unmount();
    },
  );
  it("invalidates a result on manual entry and checks the exact model", async () => {
    read.mockResolvedValue(ready);
    const page = render();
    await flushPromises();
    await page.get(".model-title button").trigger("click");
    await page.get("input").trigger("keyup.enter");
    expect(read).toHaveBeenCalledTimes(1);
    expect(page.text()).toContain("请先输入客户使用的模型名称");
    await page.get("input").setValue("文案助手");
    expect(page.text()).not.toContain("已核对线路");
    await page.get("input").trigger("keyup.enter");
    await flushPromises();
    expect(read.mock.lastCall?.[2]).toEqual({ kind:"chat", model:"文案助手", group_id:"g" });
    expect(page.text()).toContain("暂时无法核对");
    page.unmount();
  });
});
