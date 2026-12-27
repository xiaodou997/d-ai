import { afterEach, describe, expect, it, vi } from "vitest";

import { createFetchAdapter, createPortalRequestContext, HttpProblem } from "./http";
import type { PortalAuthLike } from "./http";
import type { PortalEnv } from "./env";

afterEach(() => vi.unstubAllGlobals());

const env: PortalEnv = {
  portal: "unified",
  apiBaseUrl: "http://dai.test",
  appVersion: "test",
  title: "test",
  theme: "customer",
  storagePrefix: "test",
};

function authStore(): PortalAuthLike {
  return {
    accessToken: "portal-token",
    refreshAccessToken: vi.fn(),
    ensureSession: vi.fn(),
    clear: vi.fn()
  };
}

describe("unified Portal HTTP", () => {
  it("uses the same base URL and token for every functional area", async () => {
    const fetchMock = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const context = createPortalRequestContext({ env, useAuthStore: authStore });

    expect(context.apiBaseUrl).toBe("http://dai.test");
    await context.authenticatedRequest()({ method: "GET", path: "/api/v1/models", baseUrl: env.apiBaseUrl });

    const headers = fetchMock.mock.calls[0]?.[1]?.headers as Headers;
    expect(headers.get("Authorization")).toBe("Bearer portal-token");
    expect(context.apiHeaders).toEqual({});
  });

  it("keeps the status for a plain response without rendering the response body", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("internal details", { status: 404 })));
    const request = createFetchAdapter()({method:"GET",path:"/missing",baseUrl:env.apiBaseUrl});
    await expect(request).rejects.toMatchObject({ status:404,message:"HTTP 404" });
  });

  it("preserves structured problem metadata", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ status: 409, code: "conflict", title: "Conflict", meta: { retry_at: "later" } }), { status: 409, headers: { "Content-Type": "application/problem+json" } })));
    const error = await createFetchAdapter()<HttpProblem>({ method: "POST", path: "/orders", baseUrl: env.apiBaseUrl }).catch((caught) => caught as HttpProblem);
    expect(error).toBeInstanceOf(HttpProblem);
    expect(error.meta).toEqual({ retry_at: "later" });
  });

  it("does not refresh a valid session for a recent-auth requirement", async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ status: 401, title: "Unauthorized", detail: "recent re-authentication is required" }), {
        status: 401,
        headers: { "Content-Type": "application/problem+json" }
      }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    const onUnauthorized = vi.fn();
    const onRecentAuthRequired = vi.fn().mockResolvedValue("retry");
    vi.stubGlobal("fetch", fetchMock);

    await createFetchAdapter({ onUnauthorized, onRecentAuthRequired })({
      method: "PATCH",
      path: "/groups/g1/status",
      body: { status: "disabled" },
      baseUrl: env.apiBaseUrl
    });

    expect(onRecentAuthRequired).toHaveBeenCalledOnce();
    expect(onUnauthorized).not.toHaveBeenCalled();
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
});

describe("HTTP session boundaries", () => {
  it("never retries an old request under a new session", async () => {
    let epoch = 1;
    let resolve!: (response: Response) => void;
    const first = new Promise<Response>((done) => { resolve = done; });
    const fetchMock = vi.fn().mockReturnValueOnce(first);
    const onUnauthorized = vi.fn().mockResolvedValue("retry");
    vi.stubGlobal("fetch", fetchMock);
    const request = createFetchAdapter({ getSessionEpoch: () => epoch, onUnauthorized });
    const pending = request({ method: "PATCH", path: "/groups/g1/status", baseUrl: env.apiBaseUrl });
    epoch++;
    resolve(new Response(null, { status: 401 }));
    await expect(pending).rejects.toThrow("登录会话已变化");
    expect(fetchMock).toHaveBeenCalledOnce();
    expect(onUnauthorized).not.toHaveBeenCalled();
  });

  it("rejects a successful response from a prior session", async () => {
    let epoch = 1;
    let resolve!: (response: Response) => void;
    const first = new Promise<Response>((done) => { resolve = done; });
    vi.stubGlobal("fetch", vi.fn().mockReturnValueOnce(first));
    const request = createFetchAdapter({ getSessionEpoch: () => epoch });
    const pending = request({ method: "GET", path: "/profile", baseUrl: env.apiBaseUrl });
    epoch++;
    resolve(new Response(JSON.stringify({ balance: 100 })));
    await expect(pending).rejects.toThrow("登录会话已变化");
  });
});
