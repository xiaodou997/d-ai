import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import DiagnosticConsentPanel from "./DiagnosticConsentPanel.vue";
const api = vi.hoisted(() => ({ grants: vi.fn(), events: vi.fn(), targets: vi.fn(), create: vi.fn(), revoke: vi.fn(), content: vi.fn(), file: vi.fn() }));
vi.mock("@/api/workspaceDiagnostics", () => ({ diagnosticsApi: api }));
vi.mock("@/api/aiCustomer", () => ({ runtimeTaskApi: { listTasks: vi.fn() } }));
vi.mock("@/api/aiTenant", () => ({ runtimeTaskApi: { listTasks: vi.fn() } }));
const id = "54000000-0000-4000-8000-000000000001";
const grant = () => ({ id, target_kind: "thread", target_id: id, admin_id: "admin", purpose: "排查响应", minutes: 30, active: true, revision: 1, created_at: new Date().toISOString(), expires_at: new Date(Date.now() + 30_000).toISOString() });
const wrappers: ReturnType<typeof mount>[] = [];
function setup(role: "customer" | "tenant" | "admin" = "customer") {
  const w = mount(DiagnosticConsentPanel, { props: { role, identity: "t:owner" } }); wrappers.push(w); return w;
}
function button(w: ReturnType<typeof setup>, label: string) { return w.findAll("button").find(b => b.text().includes(label))!; }
async function fill(w: ReturnType<typeof setup>) {
  await flushPromises(); await w.findAll("select")[1].setValue(id);
  await w.findAll("input")[0].setValue("admin"); await w.findAll("input")[1].setValue("排查响应");
}
beforeEach(() => {
  vi.clearAllMocks(); api.grants.mockResolvedValue({ items: [], next_cursor: "" }); api.events.mockResolvedValue({ items: [] });
  api.targets.mockResolvedValue([{ id, label: "我的会话" }]); api.create.mockResolvedValue(grant()); api.revoke.mockResolvedValue({ ...grant(), active: false });
  api.content.mockResolvedValue({ grant_id: id, kind: "thread", content: { text: "private <script>sentinel</script>" }, expires_at: new Date(Date.now() + 30_000).toISOString() });
});
afterEach(() => { wrappers.splice(0).forEach(w => w.unmount()); vi.useRealTimers(); });
describe("diagnostic consent", () => {
  it("requires a fixed owner selection and review, invalidates changes, and retries with the same key", async () => {
    const w = setup(); await fill(w);
    expect(api.create).not.toHaveBeenCalled(); await button(w, "核对授权").trigger("click");
    expect(w.get('[aria-label="授权确认"]').text()).toContain("我的会话"); expect(w.text()).toContain("其他内容不会随之开放");
    await w.findAll("input")[0].setValue("another-admin"); expect(w.find('[aria-label="授权确认"]').exists()).toBe(false);
    await w.findAll("input")[0].setValue("admin"); await button(w, "核对授权").trigger("click");
    api.create.mockRejectedValueOnce(new Error("网络中断")); await button(w, "确认授权").trigger("click"); await flushPromises();
    expect(w.get('[role="alert"]').text()).toContain("网络中断"); await button(w, "确认授权").trigger("click"); await flushPromises();
    expect(api.create).toHaveBeenCalledTimes(2); expect(api.create.mock.calls[0]).toEqual(api.create.mock.calls[1]);
    expect(api.create.mock.calls[0]).toEqual(["customer", { target_kind: "thread", target_id: id, admin_id: "admin", purpose: "排查响应", minutes: 30 }, expect.any(String)]);
  });
  it("revokes with the displayed revision and clears stale content on identity changes", async () => {
    api.grants.mockResolvedValue({ items: [grant()] }); const w = setup(); await flushPromises();
    await button(w, "撤回授权").trigger("click"); await flushPromises(); expect(api.revoke).toHaveBeenCalledWith("customer", expect.objectContaining({ id, revision: 1 }), expect.any(String));
    let resolve!: (v: { grant_id: string; content: { text: string }; expires_at: string }) => void;
    api.content.mockImplementationOnce(() => new Promise(r => { resolve = r; })); await w.setProps({ role: "admin", identity: "admin" }); await flushPromises();
    expect(w.find("form").exists()).toBe(false); await button(w, "读取授权").trigger("click");
    api.grants.mockResolvedValue({ items: [] }); await w.setProps({ identity: "other-admin" });
    resolve({ grant_id: id, content: { text: "late private body" }, expires_at: grant().expires_at }); await flushPromises();
    expect(w.text()).not.toContain("late private body"); expect(w.find("pre").exists()).toBe(false);
  });
  it("renders content as text and removes it when the grant expires or is revoked", async () => {
    vi.useFakeTimers(); api.grants.mockResolvedValue({ items: [grant()] }); const w = setup("admin"); await flushPromises();
    await button(w, "读取授权").trigger("click"); await flushPromises(); expect(w.get("pre").text()).toContain("<script>"); expect(w.find("script").exists()).toBe(false);
    api.grants.mockResolvedValue({ items: [{ ...grant(), active: false }] }); await button(w, "刷新记录").trigger("click"); await flushPromises(); expect(w.find("pre").exists()).toBe(false);
    api.grants.mockResolvedValue({ items: [grant()] }); await button(w, "刷新记录").trigger("click"); await flushPromises(); await button(w, "读取授权").trigger("click"); await flushPromises();
    await vi.advanceTimersByTimeAsync(31_000); await flushPromises(); expect(w.find("pre").exists()).toBe(false);
  });
});
