import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ArtifactShareDialog from "./ArtifactShareDialog.vue";
const api = vi.hoisted(() => ({ preview: vi.fn(), share: vi.fn(), previewImage: vi.fn() }));
vi.mock("@/api/workspaceProjects", () => ({ workspaceProjectsApi: api }));
const artifacts = [{ id: "53000000-0000-4000-8000-000000000001", label: "第一份成果" }, { id: "53000000-0000-4000-8000-000000000002", label: "第二份成果" }];
const response = (kind = "text") => ({ recipient_user_id: "peer", notice: "只读", artifact: { id: "", kind, text: "Only selected text <script>private</script>", expires_at: new Date(Date.now() + 60_000).toISOString(), attachments: [{ id: "53000000-0000-4000-8000-000000000003", content_type: "image/png", bytes: 10 }] } });
const wrappers: ReturnType<typeof mount>[] = [];
function setup() {
  const w = mount(ArtifactShareDialog, { props: { open: true, identity: "tenant:owner", artifacts }, global: { stubs: { teleport: true } } });
  wrappers.push(w); return w;
}
async function fill(w: ReturnType<typeof setup>) { await w.findAll("select")[0].setValue(artifacts[0].id); await w.get("input").setValue("peer"); }
function button(w: ReturnType<typeof setup>, text: string) { return w.findAll("button").find(b => b.text().includes(text))!; }
beforeEach(() => { vi.clearAllMocks(); api.preview.mockResolvedValue(response()); api.share.mockResolvedValue({ id: "grant" }); api.previewImage.mockResolvedValue(new Blob(["image"])); vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:private"); vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {}); });
afterEach(() => { wrappers.splice(0).forEach(w => w.unmount()); vi.restoreAllMocks(); vi.useRealTimers(); });
describe("artifact sharing confirmation", () => {
  it("requires preview, sends just the approved version, and explains download and expiry limits", async () => {
    const w = setup(); await fill(w);
    expect(button(w, "确认分享").attributes("disabled")).toBeDefined();
    await button(w, "预览接收者").trigger("click"); await flushPromises();
    expect(w.text()).toContain("原始对话、提示词和项目中的其他资料保持私密");
    expect(w.text()).toContain("已下载的副本无法远程收回");
    expect(w.text()).toContain("分享不会延长期限");
    expect(w.get("pre").text()).toContain("<script>"); expect(w.find("script").exists()).toBe(false);
    await button(w, "确认分享").trigger("click"); await flushPromises();
    expect(api.share).toHaveBeenCalledWith({ artifact_id: artifacts[0].id, recipient_user_id: "peer", expires_in_days: 7 }, expect.any(String));
    expect(w.emitted("shared")?.[0]).toEqual([{ id: "grant" }]);
  });
  it("invalidates the preview when a version or receiver changes and ignores stale responses", async () => {
    let resolve!: (value: ReturnType<typeof response>) => void;
    api.preview.mockImplementationOnce(() => new Promise(r => { resolve = r; }));
    const w = setup(); await fill(w); await button(w, "预览接收者").trigger("click");
    await w.findAll("select")[0].setValue(artifacts[1].id); resolve(response()); await flushPromises();
    expect(w.find("pre").exists()).toBe(false); expect(button(w, "确认分享").attributes("disabled")).toBeDefined();
    await button(w, "预览接收者").trigger("click"); await flushPromises();
    expect(w.find("pre").exists()).toBe(true);
    await w.get("input").setValue("someone-else"); expect(w.find("pre").exists()).toBe(false);
  });
  it("reuses the idempotency key after an uncertain response", async () => {
    api.share.mockRejectedValueOnce(new Error("网络中断"));
    const w = setup(); await fill(w); await button(w, "预览接收者").trigger("click"); await flushPromises();
    await button(w, "确认分享").trigger("click"); await flushPromises();
    expect(w.get('[role="alert"]').text()).toContain("网络中断");
    await button(w, "确认分享").trigger("click"); await flushPromises();
    expect(api.share.mock.calls[0]).toEqual(api.share.mock.calls[1]);
  });
  it("revokes local image previews when identity changes and blocks expired previews", async () => {
    api.preview.mockResolvedValue(response("image"));
    const w = setup(); await fill(w); await button(w, "预览接收者").trigger("click"); await flushPromises();
    expect(w.get("img").attributes("src")).toBe("blob:private");
    await w.setProps({ identity: "tenant:someone-else" });
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:private"); expect(w.find("img").exists()).toBe(false);
    api.preview.mockResolvedValue({ ...response(), artifact: { ...response().artifact, expires_at: "2000-01-01T00:00:00Z" } });
    await fill(w); await button(w, "预览接收者").trigger("click"); await flushPromises();
    expect(w.get('[role="alert"]').text()).toContain("已到期"); expect(button(w, "确认分享").attributes("disabled")).toBeDefined();
  });
});
