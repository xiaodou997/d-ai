import { defineComponent } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { usePortalChatExperience } from "./usePortalChatExperience";
import type { PortalChatApi, PortalChatSessionRecord, PortalChatStreamInput } from "./types";

const route = vi.hoisted(() => ({ path: "/customer/workbench/chat", query: {} as { session?: string } }));
const replace = vi.hoisted(() => vi.fn());
vi.mock("vue-router", () => ({ useRoute: () => route, useRouter: () => ({ replace }) }));

function session(id: string): PortalChatSessionRecord {
  return {
    id,
    title: id,
    model_code: "model",
    group_id: "group",
    created_at: 0,
    updated_at: 0,
    status: "active",
    provider_api_format: "",
    selected_route_id: "",
  };
}

function harness(initialPrompt?: string) {
  const api = {
    listModels: vi.fn(async () => [
      {
        model_code: "model",
        group_id: "group",
        capability_type: "chat",
        status: "active",
        supports_stream: true,
        default_api_format: "",
        available_api_formats: [],
      },
    ]),
    listSessions: vi.fn(async () => [session("old")]),
    getSession: vi.fn(async (id: string) => ({ session: session(id), messages: [] })),
    createSession: vi.fn(async () => session("new")),
    streamMessage: vi.fn(async (options: PortalChatStreamInput) => {
      options.onDelta("完成");
    }),
    deleteSession: vi.fn(async () => undefined),
  } satisfies PortalChatApi;
  let chat!: ReturnType<typeof usePortalChatExperience>;
  const notifyError = vi.fn();
  const wrapper = mount(
    defineComponent({
      setup() {
        chat = usePortalChatExperience({ api, initialPrompt, notifyError });
        return () => null;
      },
    }),
  );
  return { chat, api, notifyError, wrapper };
}
afterEach(() => {
  route.query = {};
  vi.clearAllMocks();
});

describe("chat handoff and session isolation", () => {
  it.each(["", "私密草稿"])("starts separately for an explicit draft of %s", async (text) => {
    const { chat, api, wrapper } = harness(text);
    await flushPromises();
    expect(chat.input.value).toBe(text);
    expect(chat.selectedSessionId.value).toBe("");
    expect(api.getSession).not.toHaveBeenCalled();
    expect(api.streamMessage).not.toHaveBeenCalled();
    expect(api.createSession).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("restores the latest ordinary conversation on a normal visit", async () => {
    const { chat, wrapper } = harness();
    await flushPromises();
    expect(chat.selectedSessionId.value).toBe("old");
    wrapper.unmount();
  });

  it("does not mix drafts between a new conversation and a selected session", async () => {
    const { chat, wrapper } = harness("工作台草稿");
    await flushPromises();
    await chat.loadSession("B");
    expect(chat.input.value).toBe("");
    chat.input.value = "B 草稿";
    chat.newConversation();
    expect(chat.input.value).toBe("工作台草稿");
    await chat.loadSession("B");
    expect(chat.input.value).toBe("B 草稿");
    wrapper.unmount();
  });

  it("reserves the first send before awaiting the new session", async () => {
    const { chat, api, wrapper } = harness("first");
    await flushPromises();
    await Promise.all([chat.sendMessage(), chat.sendMessage()]);
    expect(api.createSession).toHaveBeenCalledOnce();
    expect(api.streamMessage).toHaveBeenCalledOnce();
    expect(api.streamMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        sessionId: "new",
        messages: [{ role: "user", content: "first" }],
      }),
    );
    expect(chat.messages.value.at(-1)?.content).toBe("完成");
    chat.input.value = "second";
    expect(chat.canSend.value).toBe(true);
    wrapper.unmount();
  });

  it("preserves input on a failed session creation and cancels a pending send on navigation", async () => {
    const { chat, api, notifyError, wrapper } = harness("first");
    await flushPromises();
    api.createSession.mockRejectedValueOnce(new Error("model offline"));
    await chat.sendMessage();
    expect(notifyError).toHaveBeenCalled();
    expect(chat.input.value).toBe("first");
    const request = chat.sendMessage();
    wrapper.unmount();
    await request;
    expect(api.streamMessage).not.toHaveBeenCalled();
  });

  it("keeps the last selected conversation when the previous read finishes late", async () => {
    const { chat, api, wrapper } = harness("");
    await flushPromises();
    let finish!: () => void;
    api.getSession.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = () => resolve({ session: session("A"), messages: [] });
        }),
    );
    const first = chat.loadSession("A");
    await chat.loadSession("B");
    finish();
    await first;
    expect(chat.selectedSessionId.value).toBe("B");
    expect(replace).toHaveBeenCalledOnce();
    wrapper.unmount();
  });

  it("keeps failure notices out of the next model request", async () => {
    const { chat, api, wrapper } = harness("first");
    await flushPromises();
    api.streamMessage.mockRejectedValueOnce(new Error("internal transport error"));
    await chat.sendMessage();
    expect(chat.messages.value.at(-1)?.note).toContain("请求失败");
    expect(chat.messages.value.at(-1)?.content).toBe("");
    chat.input.value = "second";
    await chat.sendMessage();
    const next = api.streamMessage.mock.calls[1][0].messages;
    expect(next.map(item => item.content)).toEqual(["first", "second"]);
    wrapper.unmount();
  });

  it("blocks sending to an unconfirmed session until recovery", async () => {
    const { chat, api, wrapper } = harness("personal draft");
    await flushPromises();
    api.getSession.mockRejectedValueOnce(new Error("offline"));
    await chat.loadSession("missing");
    expect(chat.failedSession.value).toBe("missing");
    await chat.sendMessage();
    expect(api.createSession).not.toHaveBeenCalled();
    expect(api.streamMessage).not.toHaveBeenCalled();
    await chat.loadSession("missing");
    expect(chat.failedSession.value).toBe("");
    expect(chat.selectedSessionId.value).toBe("missing");
    wrapper.unmount();
  });
});
