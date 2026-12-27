import type { ProblemDetail, RequestAdapter } from "@/api";
import { joinUrl, withQuery } from "@/api";
import { ElMessage, ElMessageBox } from "element-plus";

import type { PortalEnv } from "./env";
import { SessionChangedError } from "./auth/api";

export class HttpProblem extends Error {
  status: number;
  code?: string;
  detail?: string;
  meta?: ProblemDetail["meta"];
  errors?: ProblemDetail["errors"];

  constructor(problem: ProblemDetail) {
    super(problem.detail || problem.title);
    this.name = "HttpProblem";
    this.status = problem.status;
    this.code = problem.code;
    this.detail = problem.detail;
    this.meta = problem.meta;
    this.errors = problem.errors;
  }
}

export type RequestRecoveryResult = boolean | "retry" | "handled" | void;

export interface HttpClientOptions {
  getAccessToken?: () => string | undefined;
  getSessionEpoch?: () => number | undefined;
  onUnauthorized?: () => Promise<RequestRecoveryResult> | RequestRecoveryResult;
  onRecentAuthRequired?: () => Promise<RequestRecoveryResult> | RequestRecoveryResult;
  defaultHeaders?: Record<string, string>;
}

export interface PortalAuthLike {
  accessToken: string;
  getSessionEpoch?: () => number;
  userInfo?: { mfaEnabled?: boolean } | null;
  refreshAccessToken: () => Promise<unknown>;
  reauthenticate?: (password: string, code?: string) => Promise<unknown>;
  ensureSession: (options?: { force?: boolean }) => Promise<unknown>;
  clear: () => void;
}

export interface PortalRequestContext {
  apiHeaders: Record<string, string>;
  apiBaseUrl: string;
  authenticatedRequest: () => RequestAdapter;
}

export interface CreatePortalRequestContextOptions {
  env: PortalEnv;
  useAuthStore: () => PortalAuthLike;
}

export function createFetchAdapter(options: HttpClientOptions = {}): RequestAdapter {
  return async function request<T>({
    method,
    path,
    query,
    headers,
    body,
    baseUrl,
    signal
  }: {
    method: string;
    path: string;
    query?: Record<string, string | number | boolean | undefined | null>;
    headers?: Record<string, string | undefined>;
    body?: unknown;
    baseUrl?: string;
    signal?: AbortSignal;
  }) {
    if (!baseUrl) {
      throw new Error(`missing baseUrl for request ${method} ${path}`);
    }

    const epoch = options.getSessionEpoch?.();
    const requireCurrentSession = () => {
      if (options.getSessionEpoch?.() !== epoch) throw new SessionChangedError();
    };
    const url = joinUrl(baseUrl, withQuery(path, query));
    const payload = body === undefined ? undefined : JSON.stringify(body);
    const execute = () =>
      fetch(url, {
        method,
        headers: buildHeaders(options, headers, body),
        credentials: "include",
        body: payload,
        signal
      });

    let response = await execute();
    requireCurrentSession();

    if (response.status === 401 && (options.onUnauthorized || options.onRecentAuthRequired)) {
      const recentAuthRequired = await isRecentAuthRequired(response);
      requireCurrentSession();
      const result = recentAuthRequired
        ? await options.onRecentAuthRequired?.() ?? false
        : await options.onUnauthorized?.() ?? false;
      if (result === "handled") {
        return suspendForNavigation<T>();
      }
      requireCurrentSession();
      if (result === true || result === "retry") {
        response = await execute();
        requireCurrentSession();
      }
    }

    if (!response.ok) {
      const contentType = response.headers.get("content-type") || "";
      if (contentType.includes("application/problem+json")) {
        const problem = (await response.json()) as ProblemDetail;
        requireCurrentSession();
        throw new HttpProblem(problem);
      }
      // Non-problem responses still need the status for scoped recovery.
      // Keep an untrusted response body out of the user-visible fallback.
      throw new HttpProblem({ status: response.status, title: `HTTP ${response.status}` });
    }

    if (response.status === 204) {
      return undefined as T;
    }

    const data = (await response.json()) as T;
    requireCurrentSession();
    return data;
  };
}

export function createPortalRequestContext(options: CreatePortalRequestContextOptions): PortalRequestContext {
  const apiHeaders: Record<string, string> = {};
  let recentAuthInFlight: Promise<RequestRecoveryResult> | null = null;

  function requestRecentAuth(): Promise<RequestRecoveryResult> {
    if (!recentAuthInFlight) {
      recentAuthInFlight = promptRecentAuth(options.useAuthStore()).finally(() => {
        recentAuthInFlight = null;
      });
    }
    return recentAuthInFlight;
  }

  function authenticatedRequest(): RequestAdapter {
    return createFetchAdapter({
      getAccessToken: () => options.useAuthStore().accessToken,
      getSessionEpoch: () => options.useAuthStore().getSessionEpoch?.(),
      onRecentAuthRequired: requestRecentAuth,
      async onUnauthorized() {
        const authStore = options.useAuthStore();
        try {
          await authStore.refreshAccessToken();
          return true;
        } catch (error) {
          if (error instanceof SessionChangedError) return false;
          authStore.clear();
          return (await redirectPortalToLogin(options.env)) ? "handled" : false;
        }
      }
    });
  }

  return {
    apiHeaders,
    apiBaseUrl: options.env.apiBaseUrl,
    authenticatedRequest
  };
}

async function isRecentAuthRequired(response: Response): Promise<boolean> {
  if (response.status !== 401) return false;
  try {
    const problem = (await response.clone().json()) as Partial<ProblemDetail>;
    const detail = String(problem.detail || "").toLowerCase();
    return problem.code === "recent_auth_required"
      || detail === "recent re-authentication is required"
      || detail.includes("recent re-authentication")
      || detail.includes("近期重新认证");
  } catch {
    return false;
  }
}

async function promptRecentAuth(authStore: PortalAuthLike): Promise<RequestRecoveryResult> {
  if (!authStore.reauthenticate) {
    ElMessage.error("当前页面不支持重新认证，请重新登录");
    return false;
  }

  try {
    const passwordPrompt = await ElMessageBox.prompt(
      "该操作需要近期重新认证，请输入当前账号密码。认证成功后 30 分钟内有效。",
      "需要重新认证",
      {
        confirmButtonText: "验证",
        cancelButtonText: "取消",
        inputType: "password",
        inputPlaceholder: "请输入当前密码",
        inputPattern: /\S+/,
        inputErrorMessage: "请输入当前密码",
        closeOnClickModal: false,
        closeOnPressEscape: false
      }
    );

    let code = "";
    if (authStore.userInfo?.mfaEnabled) {
      const codePrompt = await ElMessageBox.prompt(
        "当前账号已启用 MFA，请输入 6 位动态验证码。",
        "验证 MFA",
        {
          confirmButtonText: "验证并继续",
          cancelButtonText: "取消",
          inputPlaceholder: "请输入 6 位验证码",
          inputPattern: /^\d{6}$/,
          inputErrorMessage: "请输入 6 位动态验证码",
          closeOnClickModal: false,
          closeOnPressEscape: false
        }
      );
      code = codePrompt.value.trim();
    }

    await authStore.reauthenticate(passwordPrompt.value, code);
    ElMessage.success("重新认证成功");
    return "retry";
  } catch (error) {
    if (error === "cancel" || error === "close") return false;
    ElMessage.error(error instanceof Error && error.message ? error.message : "重新认证失败");
    return false;
  }
}

export function createPortalRequestBindings(options: CreatePortalRequestContextOptions): PortalRequestContext {
  return createPortalRequestContext(options);
}

let portalLoginRedirectStarted = false;

export async function redirectPortalToLogin(
  env: PortalEnv,
  redirectPath = `${window.location.pathname}${window.location.search}${window.location.hash}`
): Promise<boolean> {
  if (portalLoginRedirectStarted) {
    return true;
  }
  const loginUrl = new URL("/login", window.location.origin);
  loginUrl.searchParams.set("redirect", redirectPath);
  portalLoginRedirectStarted = true;
  window.location.assign(`${loginUrl.pathname}${loginUrl.search}${loginUrl.hash}`);
  return true;
}


function suspendForNavigation<T>(): Promise<T> {
  // 已经发起整页跳转时，挂起当前请求，避免页面在离开前再消费错误。
  return new Promise<T>(() => undefined);
}

function buildHeaders(
  options: HttpClientOptions,
  headers: Record<string, string | undefined> | undefined,
  body: unknown
): Headers {
  const requestHeaders = new Headers(options.defaultHeaders ?? undefined);
  for (const [key, value] of Object.entries(headers ?? {})) {
    if (value) requestHeaders.set(key, value);
  }

  const accessToken = options.getAccessToken?.();
  if (accessToken) {
    requestHeaders.set("Authorization", `Bearer ${accessToken}`);
  }

  if (body !== undefined && !requestHeaders.has("Content-Type")) {
    requestHeaders.set("Content-Type", "application/json");
  }

  return requestHeaders;
}
