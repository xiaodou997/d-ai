import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import RequestRecordingSection from "./RequestRecordingSection.vue";
describe("owner-consented diagnostic recording", () => {
  it("replaces broad filters with the owner consent workflow", () => {
    const wrapper = mount(RequestRecordingSection);
    expect(wrapper.find("input").exists()).toBe(false);
    expect(wrapper.find("button").exists()).toBe(false);
    expect(wrapper.text()).toContain("内容所有者");
    expect(wrapper.text()).toContain("默认 30 分钟，最长 1 小时");
    expect(wrapper.text()).toContain("旧入口已停用");
    expect(wrapper.text()).toContain("访问记录不保存正文");
    wrapper.unmount();
  });
});
