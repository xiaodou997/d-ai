import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ImageRetentionSection from "./ImageRetentionSection.vue";
const api = vi.hoisted(() => ({ getImageRetention: vi.fn(), updateImageRetention: vi.fn() }));
vi.mock("@/api/systemModules", () => ({ systemModulesApi: api }));
vi.mock("element-plus", () => ({ ElMessage: { success: vi.fn(), error: vi.fn(), warning: vi.fn() } }));
beforeEach(() => { vi.clearAllMocks(); api.getImageRetention.mockResolvedValue({ hours: 24 }); api.updateImageRetention.mockResolvedValue({ hours: 48 }); });
describe("generated image retention", () => {
 it("loads and saves the policy while explaining saved artifacts expire", async () => {
  const w=mount(ImageRetentionSection);await flushPromises();
  expect(w.text()).toContain("保存到项目不会延长期限");
  await w.get("input").setValue("48");await w.get("form").trigger("submit");await flushPromises();
  expect(api.updateImageRetention).toHaveBeenCalledWith({ hours: 48 });w.unmount();
 });
 it("does not allow unlimited retention or overwrite a policy that failed to load",async()=>{
  const w=mount(ImageRetentionSection);await flushPromises();
  await w.get("input").setValue("0");await w.get("form").trigger("submit");expect(api.updateImageRetention).not.toHaveBeenCalled();w.unmount();
  api.getImageRetention.mockRejectedValue(new Error("offline"));const failed=mount(ImageRetentionSection);await flushPromises();expect(failed.find("form").exists()).toBe(false);expect(failed.get('[role="alert"]').text()).toContain("offline");failed.unmount();
 });
});
