import { afterEach, describe, expect, it, vi } from "vitest";

import { createPortalRuntimeTransport } from "./runtime";

afterEach(() => vi.unstubAllGlobals());

describe("AI runtime transport", () => {
  it("preserves the balance reason from image task admission", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ code: 400, message: "recharge", reason: "user_debt" }), { status: 402 })));
    const transport = createPortalRuntimeTransport({ baseUrl: () => "/", getAccessToken: () => "portal-token" });
    await expect(transport.request("POST", "/runtime/v1/images/tasks", {})).rejects.toMatchObject({ status: 402, reason: "user_debt" });
  });
  it("keeps JSON runtime requests on the current origin when the API base is root", async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ code: 0, data: { items: [] } }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const transport = createPortalRuntimeTransport({
      baseUrl: () => "/",
      getAccessToken: () => "portal-token"
    });

    await transport.request("GET", "/runtime/v1/tasks", undefined, { limit: 20 });

    expect(fetchMock).toHaveBeenCalledWith(
      "/runtime/v1/tasks?limit=20",
      expect.objectContaining({ method: "GET" })
    );
  });

  it("keeps form runtime requests on the current origin when the API base is root", async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ code: 0, data: { id: "task-1" } }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const transport = createPortalRuntimeTransport({
      baseUrl: () => "/",
      getAccessToken: () => "portal-token"
    });

    await transport.formRequest("POST", "/runtime/v1/images/tasks", new FormData());

    expect(fetchMock).toHaveBeenCalledWith(
      "/runtime/v1/images/tasks",
      expect.objectContaining({ method: "POST" })
    );
  });

  it("keeps streaming runtime requests on the current origin when the API base is root", async () => {
    const fetchMock = vi.fn(async () => new Response("data: [DONE]\n\n", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const transport = createPortalRuntimeTransport({
      baseUrl: () => "/",
      getAccessToken: () => "portal-token"
    });

    await transport.streamChatMessage({
      sessionId: "session-1",
      messages: [],
      onDelta: vi.fn()
    });

    expect(fetchMock).toHaveBeenCalledWith(
      "/runtime/v1/chat/sessions/session-1/messages:stream",
      expect.objectContaining({ method: "POST" })
    );
  });

  it("surfaces business errors without a service-access recovery layer", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ error: { message: "Model not authorized" } }), { status: 403 })));
    const transport = createPortalRuntimeTransport({
      baseUrl: () => "http://dai.test",
      getAccessToken: () => "portal-token"
    });
    await expect(transport.request("GET", "/runtime/v1/models")).rejects.toThrow("Model not authorized");
  });

  it("forwards cancellation to runtime reads", async () => {
    const fetchMock = vi.fn((_url: string, init: RequestInit) => new Promise<Response>((_resolve, reject) => {
      init.signal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
    }));
    vi.stubGlobal("fetch", fetchMock);
    const transport = createPortalRuntimeTransport({ baseUrl: () => "/", getAccessToken: () => "token" });
    const controller = new AbortController();
    const request = transport.request("GET", "/runtime/v1/images/tasks/task-1", undefined, undefined, controller.signal);
    controller.abort();
    await expect(request).rejects.toMatchObject({ name: "AbortError" });
    expect(fetchMock).toHaveBeenCalledOnce();
  });
});
