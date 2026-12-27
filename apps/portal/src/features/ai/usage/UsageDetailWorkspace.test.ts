import { flushPromises, mount } from "@vue/test-utils";
import { createPinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { beforeEach, describe, expect, it, vi } from "vitest";
import UsageDetailWorkspace from "./UsageDetailWorkspace.vue";
const diagnostics = vi.hoisted(() => ({ grants: vi.fn() }));
vi.mock("@/api/workspaceDiagnostics", () => ({ diagnosticsApi: diagnostics }));
const projects = vi.hoisted(() => ({ requestOrigin: vi.fn() }));
vi.mock("@/api/workspaceProjects", () => ({ workspaceProjectsApi: projects }));
const api = vi.hoisted(() => ({ list: vi.fn(), summary: vi.fn(), detail: vi.fn(), refund: vi.fn(), debug: vi.fn() }));
vi.mock("./recordsApi", async importOriginal => ({ ...await importOriginal<typeof import("./recordsApi")>(), recordsApi: api }));
const viewer = vi.hoisted(() => ({ userInfo: { userType: 4 } }));
vi.mock("@/stores/auth", () => ({ useAuthStore: () => viewer }));
describe("request and fee details", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    diagnostics.grants.mockResolvedValue({ items: [] });
    viewer.userInfo.userType = 4;
 projects.requestOrigin.mockResolvedValue({ request_id: "r1", project_id: "project-1", project_title: "我的写作项目", run_id: "run-1" });
    api.list.mockResolvedValue({ records: [] });
    api.summary.mockResolvedValue({ requests: 1, errors: 0, interruptions: 1 });
    api.detail.mockResolvedValue({ request_id: "r1", model: "model", tokens: { input: 10, output: 2 }, charge: { state: "pending", reason: "reported_usage_before_disconnect", user_charged_micro: 0, subscription_used_micro: 0 }, delivery: "disconnected", execution_available: true });
  });
  it("explains interrupted delivery separately from pending fees", async () => {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/:requestId", component: UsageDetailWorkspace }] });
    await router.push("/r1"); await router.isReady();
    const wrapper = mount(UsageDetailWorkspace, { global: { plugins: [router, createPinia()], stubs: {
      PortalPagePanel: { template: "<main><slot /></main>" }, PortalMetricGrid: true, DsTabs: true, DsTable: true, DsFilterBar: true,
      DsDrawer: { template: "<aside><slot /></aside>" }, DsTag: { template: "<span><slot /></span>" }, "el-button": true
    } } });
    await flushPromises();
    expect(api.detail).toHaveBeenCalledWith("r1", expect.any(AbortSignal));
    expect(wrapper.text()).toContain("结算处理中");
    expect(wrapper.text()).toContain("尚未确认，请刷新记录核对");
    expect(wrapper.text()).not.toContain("$0.000000");
    expect(wrapper.text()).toContain("仅结算取消前已报告用量");
    expect(wrapper.text()).toContain("客户端连接中断");
    expect(wrapper.text()).not.toContain("失败阶段");
    expect(wrapper.text()).not.toContain("全额退款");
    expect(projects.requestOrigin).toHaveBeenCalledWith("r1", expect.any(AbortSignal));
    expect(wrapper.get('[aria-label="项目来源"]').text()).toContain("我的写作项目");
    expect(wrapper.text()).toContain("助手运行 ID：run-1");
    wrapper.unmount();
  });
  it.each([2, 3, 4])("keeps private origin out of management views and treats absent origin as normal (role %i)", async userType => {
    viewer.userInfo.userType = userType;
    projects.requestOrigin.mockRejectedValue(Object.assign(new Error("not found"), { status: 404 }));
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/:requestId", component: UsageDetailWorkspace }] });
    await router.push("/r1"); await router.isReady();
    const wrapper = mount(UsageDetailWorkspace, { global: { plugins: [router, createPinia()], stubs: { PortalPagePanel: { template: "<main><slot /></main>" }, DsTable: true, "el-button": true } } });
    await flushPromises();
    expect(wrapper.text()).toContain("结算处理中");
    expect(wrapper.find('[aria-label="项目来源"]').exists()).toBe(false);
    if (userType === 4) expect(projects.requestOrigin).toHaveBeenCalledOnce();
    else expect(projects.requestOrigin).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("sends the selected grant and discards previously read content after access fails", async () => {
    viewer.userInfo.userType = 2;
    const id = "54000000-0000-4000-8000-000000000001";
    diagnostics.grants.mockResolvedValue({ items: [{ id, target_kind: "thread", target_id: id, active: true, purpose: "排查", expires_at: new Date(Date.now() + 60_000).toISOString() }] });
    api.debug.mockResolvedValueOnce({ response: "consented private body" }).mockRejectedValueOnce(new Error("授权已撤回"));
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/:requestId", component: UsageDetailWorkspace }] });
    await router.push("/r1"); await router.isReady();
    const wrapper = mount(UsageDetailWorkspace, { global: { plugins: [router, createPinia()], stubs: {
      PortalPagePanel: { template: "<main><slot /></main>" }, DsTable: true,
      "el-button": { props: ["disabled"], template: '<button :disabled="disabled"><slot /></button>' },
      "el-select": { props: ["modelValue"], emits: ["update:modelValue"], template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>' },
      "el-option": { props: ["value", "label"], template: '<option :value="value">{{ label }}</option>' }
    } } });
    await flushPromises();
    expect(diagnostics.grants).not.toHaveBeenCalled();
    await wrapper.findAll("button").find(b=>b.text()==="查看授权诊断")!.trigger("click");
    await flushPromises();
    expect(diagnostics.grants).toHaveBeenCalledOnce();
    const read = () => wrapper.findAll("button").find(b => b.text() === "读取调试内容")!;
    expect(read().attributes("disabled")).toBeDefined();
    await wrapper.get("select").setValue(id); await read().trigger("click"); await flushPromises();
    expect(api.debug).toHaveBeenCalledWith("r1", id, expect.any(AbortSignal));
    expect(wrapper.text()).toContain("consented private body");
    await read().trigger("click"); await flushPromises();
    expect(wrapper.text()).not.toContain("consented private body"); expect(wrapper.text()).toContain("授权已撤回");
    api.debug.mockResolvedValueOnce({ response:"second read" });
    await read().trigger("click"); await flushPromises();
    expect(wrapper.text()).toContain("second read");
    await wrapper.findAll("button").find(b=>b.text()==="收起授权诊断")!.trigger("click");
    await flushPromises();
    expect(wrapper.text()).not.toContain("second read");
    expect((diagnostics.grants.mock.calls[0][2] as AbortSignal).aborted).toBe(true);
    wrapper.unmount();
  });

});
