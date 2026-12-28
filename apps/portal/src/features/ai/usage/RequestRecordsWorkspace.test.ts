import { flushPromises, mount } from "@vue/test-utils";
import { createMemoryHistory, createRouter } from "vue-router";
import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";
import RequestRecordsWorkspace from "./RequestRecordsWorkspace.vue";
import RecordRangeSelector from "@/components/workbench/RecordRangeSelector.vue";

const state = vi.hoisted(() => ({ role: 1, token: "token1", list: vi.fn(), summary: vi.fn() }));
vi.mock("./recordsApi", async original => ({ ...await original<typeof import("./recordsApi")>(), recordsApi: state }));
vi.mock("@/stores/auth", () => ({ useAuthStore: () => ({ get accessToken() { return state.token; }, userInfo: { userType: state.role } }) }));
const control = { props: ["modelValue"], emits: ["update:modelValue"], template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />' };
async function render(visit?: string) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/", component: RequestRecordsWorkspace }] });
  await router.push(visit !== undefined ? {
    path: "/",
    query:{ from:"2026-09-01T00:00:00.000Z", to:"2026-09-02T00:00:00.000Z", source:"web_chat" }
  } : "/");
  if (visit) Object.assign(router.options.history.state,{reportVisit:visit});
  return mount(RequestRecordsWorkspace, { global: { plugins: [router], stubs: {
    PortalPagePanel: { template: "<main><slot /></main>" }, PortalMetricGrid: true, DsTabs: true, DsTable: true, DsDrawer: true,
    DsFilterBar: { template: '<div><slot /><slot name="actions" /></div>' },
    "el-input": control, "el-select": control, "el-option": true, "el-date-picker": true,
    "el-button": { template: '<button><slot /></button>' }
  } } });
}
describe("record search", () => {
  beforeEach(() => {
    sessionStorage.clear();
    vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 8, 15, 14));
    state.role = 1; state.token = "token1"; state.list.mockReset().mockResolvedValue({ records: [], next_cursor: "next" });
    state.summary.mockReset().mockResolvedValue({ requests: 0 });
  });
  afterEach(() => vi.useRealTimers());
  it("shares only a pending summary across tab changes and fetches again after completion", async () => {
    let resolve!: (summary: { requests: number }) => void;
    state.summary.mockImplementationOnce(() => new Promise(done => { resolve = done; }));
    const wrapper = await render(); await flushPromises();
    const changeTab = async (tab: string) => {
      wrapper.getComponent({ name: "DsTabs" }).vm.$emit("update:modelValue", tab);
      await flushPromises();
    };
    await changeTab("errors");
    expect(state.list).toHaveBeenCalledTimes(2);
    expect(state.summary).toHaveBeenCalledTimes(1);
    expect(state.summary.mock.calls[0][1].aborted).toBe(false);
    resolve({ requests: 3 }); await flushPromises();
    await changeTab("requests");
    expect(state.summary).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });
  it("revalidates on explicit refresh and after an auth token change", async () => {
    state.summary.mockImplementation(() => new Promise(() => {}));
    const wrapper = await render(); await flushPromises();
    await wrapper.findAll("button").find(button => button.text() === "刷新")!.trigger("click"); await flushPromises();
    expect(state.summary).toHaveBeenCalledTimes(2);
    expect(state.summary.mock.calls[0][1].aborted).toBe(true);
    state.token = "token2";
    wrapper.getComponent({ name: "DsTabs" }).vm.$emit("update:modelValue", "errors"); await flushPromises();
    expect(state.summary).toHaveBeenCalledTimes(3);
    expect(state.summary.mock.calls[1][1].aborted).toBe(true);
    wrapper.unmount();
  });
  it("aborts a pending summary when its filters change or the component unmounts", async () => {
    state.summary.mockImplementation(() => new Promise(() => {}));
    const wrapper = await render(); await flushPromises();
    await wrapper.findAll("button").find(button => button.text() === "昨天")!.trigger("click"); await flushPromises();
    expect(state.summary).toHaveBeenCalledTimes(2);
    expect(state.summary.mock.calls[0][1].aborted).toBe(true);
    expect(state.summary.mock.calls[1][1].aborted).toBe(false);
    wrapper.unmount();
    expect(state.summary.mock.calls[1][1].aborted).toBe(true);
  });
  it.each([
    ["昨天", new Date(2026, 8, 14), new Date(2026, 8, 15)],
    ["本月", new Date(2026, 8, 1), new Date(2026, 8, 15, 14)],
    ["上月", new Date(2026, 7, 1), new Date(2026, 8, 1)],
    ["最近七天", new Date(2026, 8, 8, 14), new Date(2026, 8, 15, 14)],
    ["近30天", new Date(2026, 7, 16, 14), new Date(2026, 8, 15, 14)]
  ])("automatically queries %s and resets pagination", async (label, from, to) => {
    const wrapper = await render(); await flushPromises();
    expect(wrapper.findAll("button").some(button => button.text() === "近90天")).toBe(false);
    await wrapper.findAll("button").find(button => button.text() === "下一页")!.trigger("click"); await flushPromises();
    const calls = state.list.mock.calls.length;
    await wrapper.findAll("button").find(button => button.text() === label)!.trigger("click"); await flushPromises();
    expect(state.list).toHaveBeenCalledTimes(calls + 1);
    const window = { from: (from as Date).toISOString(), to: (to as Date).toISOString() };
    expect(state.list.mock.lastCall![1]).toMatchObject({ ...window, cursor: undefined });
    expect(state.summary.mock.lastCall![0]).toMatchObject(window);
    expect(wrapper.text()).toContain("第 1 页");
    wrapper.unmount();
  });
  it("waits for a valid custom window and automatically queries it", async () => {
    const wrapper = await render(); await flushPromises();
    const selector = wrapper.getComponent(RecordRangeSelector);
    await wrapper.findAll("button").find(button => button.text() === "自定义")!.trigger("click"); await flushPromises();
    expect(state.list).toHaveBeenCalledTimes(1);
    const from = new Date(2026, 8, 1, 10), to = new Date(2026, 8, 2, 11);
    selector.vm.$emit("update:customRange", [to, from]); await flushPromises();
    expect(state.list).toHaveBeenCalledTimes(1);
    selector.vm.$emit("update:customRange", [from, to]); await flushPromises();
    expect(state.list).toHaveBeenCalledTimes(2);
    expect(state.list.mock.lastCall![1]).toMatchObject({ from: from.toISOString(), to: to.toISOString() });
    expect(state.summary.mock.lastCall![0]).toMatchObject({ from: from.toISOString(), to: to.toISOString() });
    selector.vm.$emit("update:customRange", null); await flushPromises();
    expect(state.list).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });
  it("replaces a saved 90-day filter with 30 days", async () => {
    const wrapper = await render(); await flushPromises(); wrapper.unmount();
    const key = sessionStorage.key(0)!;
    const saved = JSON.parse(sessionStorage.getItem(key)!);
    sessionStorage.setItem(key, JSON.stringify({ ...saved, range: "90d", appliedRange: "90d", cursor: "old-page", history: [null] }));
    const restored = await render(); await flushPromises();
    expect(state.list.mock.lastCall![1]).toMatchObject({ from: new Date(2026, 7, 16, 14).toISOString(), cursor: undefined });
    expect(restored.findAll("button").find(button => button.text() === "近30天")!.attributes("aria-pressed")).toBe("true");
    restored.unmount();
  });
  it.each([
    ["review", {settlement_filter:"review"}],
    ["charged_interrupted", {settlement_filter:"charged_interrupted"}],
    ["refunded", {settlement_filter:"refunded"}],
    ["not_attempted", {upstream_attempt:"not_attempted"}]
  ] as const)("uses durable %s decisions for the table, summary, pagination and return navigation", async (key, query) => {
    const wrapper = await render(); await flushPromises();
    wrapper.getComponent({ name:"DsTabs" }).vm.$emit("update:modelValue",key);
    await flushPromises();
    expect(state.list.mock.lastCall![0]).toBe("settlements");
    expect(state.list.mock.lastCall![1]).toMatchObject(query);
    expect(state.summary.mock.lastCall![0]).toMatchObject(query);
    await wrapper.findAll("button").find(button => button.text() === "下一页")!.trigger("click");
    await flushPromises();
    expect(state.list.mock.lastCall![1]).toMatchObject({...query,cursor:"next"});
    wrapper.unmount();
    const restored=await render(); await flushPromises();
    expect(state.list.mock.lastCall![0]).toBe("settlements");
    expect(state.list.mock.lastCall![1]).toMatchObject({...query,cursor:"next"});
    restored.getComponent({ name:"DsTabs" }).vm.$emit("update:modelValue","requests");
    await flushPromises();
    expect(state.list.mock.lastCall![0]).toBe("requests");
    expect(state.list.mock.lastCall![1].settlement_filter).toBeUndefined();
    expect(state.list.mock.lastCall![1].upstream_attempt).toBeUndefined();
    expect(state.list.mock.lastCall![1].cursor).toBeUndefined();
    restored.unmount();
  });
  it.each([1,3])("scopes the refund ledger and drops stale figures for invalid windows for role %d", async role => {
    state.role = role;
    state.summary.mockResolvedValue({ requests: 12, tenant_refunded_micro: 123, user_refunded_micro: 453 });
    const wrapper = await render();
    await flushPromises();
    wrapper.getComponent({name: "DsTabs"}).vm.$emit("update:modelValue", "refunded");
    await flushPromises();
    const expected = { time_basis: "refunded_at", from: new Date(2026, 8, 15).toISOString() };
    expect(state.list.mock.lastCall![0]).toBe("settlements");
    expect(state.list.mock.lastCall![1]).toMatchObject(expected);
    expect(state.summary.mock.lastCall![0]).toMatchObject(expected);
    expect(state.list.mock.lastCall![1].settlement_filter).toBe(role === 1 ? "refunded" : undefined);
    expect(wrapper.text().includes("按原请求时间")).toBe(role === 1);
    expect(wrapper.text().includes("核对同期充值退款")).toBe(role === 1);
    expect(wrapper.text()).toContain("12 笔");
    const before = state.list.mock.calls.length;
    const selector = wrapper.getComponent(RecordRangeSelector);
    selector.vm.$emit("update:modelValue","custom");
    await flushPromises();
    expect(wrapper.text()).not.toContain("12 笔");
    expect(wrapper.text()).toContain("请选择有效");
    selector.vm.$emit("update:customRange",[new Date(2026,0,1), new Date(2026,8,1)]);
    await flushPromises();
    expect(wrapper.text()).toContain("93 天");
    expect(state.list.mock.calls.length).toBe(before);
    selector.vm.$emit("update:customRange",[new Date(2026,8,1),new Date(2026,8,2)]);
    await flushPromises();
    expect(wrapper.text()).toContain("12 笔");
    expect(state.list.mock.lastCall![1]).toMatchObject({cursor:undefined,time_basis:"refunded_at"});
    wrapper.unmount();
  });
  it("keeps the refund ledger out of customer records even after restoring saved views", async () => {
    state.role = 4;
    const wrapper = await render();
    await flushPromises();
    const tabs = wrapper.getComponent({name:"DsTabs"});
    expect(tabs.props("tabs")).not.toContainEqual(expect.objectContaining({key:"refunded"}));
    tabs.vm.$emit("update:modelValue","refunded");
    await flushPromises();
    expect(state.list.mock.lastCall![0]).toBe("requests");
    expect(state.list.mock.lastCall![1].time_basis).toBeUndefined();
    wrapper.unmount();
  });
  it.each([3,4])("does not expose admin views to role %d",async (role)=>{
    state.role = role;
    const wrapper=await render();await flushPromises();
    wrapper.getComponent({name:"DsTabs"}).vm.$emit("update:modelValue","review");
    await flushPromises();
    expect(state.list.mock.lastCall![0]).toBe("requests");
    expect(state.list.mock.lastCall![1].settlement_filter).toBeUndefined();
    expect(wrapper.text()).not.toContain("高级筛选");
    wrapper.unmount();
  });
  it.each([3,4])("distinguishes a new report visit from a detail return for role %d", async role=>{
    state.role = role;
    const first = await render("first");
    await flushPromises();
    await first.get('[aria-label="模型 ID"]').setValue("drilldown-model");
    await first.findAll("button").find(button => button.text() === "查询")!.trigger("click");
    await flushPromises();
    first.unmount();
    const back = await render("");
    await flushPromises();
    expect(state.list.mock.lastCall![1].model).toBe("drilldown-model");
    back.unmount();
    const next=await render("second");
    await flushPromises();
    expect(state.list.mock.lastCall![1].model).toBeUndefined();
    expect(state.list.mock.lastCall![1]).toMatchObject({source:"web_chat",from:"2026-09-01T00:00:00.000Z"});
    next.unmount();
  });

  it("applies all filters to list and summary and keeps pagination on the applied query", async () => {
    const wrapper = await render(); await flushPromises();
    await wrapper.get('[aria-label="模型 ID"]').setValue(" test-model ");
    await wrapper.get('[aria-label="租户名"]').setValue(" Acme ");
    await wrapper.get('[aria-label="用户名"]').setValue(" Alice ");
    await wrapper.get('[aria-label="分组"]').setValue(" premium ");
    await wrapper.get('[aria-label="API Key 名称"]').setValue(" production ");
    await wrapper.findAll("button").find(b => b.text() === "上月")!.trigger("click");
    await wrapper.findAll("button").find(b => b.text() === "查询")!.trigger("click"); await flushPromises();
    const query = state.list.mock.lastCall![1];
    expect(query).toMatchObject({ model: "test-model", tenant_name: "Acme", user_name: "Alice", group: "premium", api_key_name: "production", from: new Date(2026, 7, 1).toISOString(), to: new Date(2026, 8, 1).toISOString() });
    const { cursor: _cursor, limit: _limit, ...filters } = query;
    expect(state.summary.mock.lastCall![0]).toEqual(filters);
    await wrapper.get('[aria-label="模型 ID"]').setValue("unsubmitted");
    await wrapper.findAll("button").find(b => b.text() === "下一页")!.trigger("click"); await flushPromises();
    expect(state.list.mock.lastCall![1]).toMatchObject({ ...query, cursor: "next" });
    await wrapper.findAll("button").find(b => b.text() === "刷新")!.trigger("click"); await flushPromises();
    expect(state.list.mock.lastCall![1]).toMatchObject({ model: "test-model", cursor: undefined });
    await wrapper.findAll("button").find(b => b.text() === "重置")!.trigger("click"); await flushPromises();
    expect(state.list.mock.lastCall![1]).toMatchObject({ model: undefined, tenant_name: undefined, cursor: undefined, from: new Date(2026, 8, 15).toISOString() });
    wrapper.unmount();
  });
  it("restores the applied filters and cursor after returning from detail", async () => {
    const wrapper = await render(); await flushPromises();
    await wrapper.get('[aria-label="模型 ID"]').setValue("applied-model");
    await wrapper.findAll("button").find(b => b.text() === "查询")!.trigger("click"); await flushPromises();
    await wrapper.findAll("button").find(b => b.text() === "下一页")!.trigger("click"); await flushPromises();
    await wrapper.get('[aria-label="模型 ID"]').setValue("draft-model");
    wrapper.unmount();
    const restored = await render(); await flushPromises();
    expect(state.list.mock.lastCall![1]).toMatchObject({ model: "applied-model", cursor: "next" });
    expect((restored.get('[aria-label="模型 ID"]').element as HTMLInputElement).value).toBe("draft-model");
    expect(restored.text()).toContain("第 2 页");
    restored.unmount();
  });
  it.each([3, 4])("only offers applicable identity filters for role %i", async role => {
    state.role = role;
    const wrapper = await render(); await flushPromises();
    expect(wrapper.find('[aria-label="租户名"]').exists()).toBe(false);
    expect(wrapper.find('[aria-label="用户名"]').exists()).toBe(role === 3);
    expect(wrapper.find('[aria-label="分组"]').exists()).toBe(true);
    expect(wrapper.find('[aria-label="API Key 名称"]').exists()).toBe(true);
    wrapper.unmount();
  });
});
