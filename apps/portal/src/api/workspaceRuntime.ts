import { createTypedOperationRequest, joinUrl, type OperationBody, type OperationResponse } from ".";
import { apiBaseUrl, apiHeaders, authenticatedRequest } from "./request";
import { workspaceBase } from "./workspaceAssistants";
import type { AssetRole } from "./workspaceAssets";
import { useAuthStore } from "@/stores/auth";
const request = createTypedOperationRequest(authenticatedRequest());
const common = { headers: apiHeaders, baseUrl: apiBaseUrl };
export type WorkspaceSession = OperationResponse<"ai-api-v1-users-me-workspace-chat-sessions:create">;
export type WorkspaceMessage = NonNullable<
  OperationResponse<"ai-api-v1-users-me-workspace-chat-sessions-sessionid">["messages"]
>[number];
export interface AssistantTaskView {
  task: { id: string; status: string; error?: { message?: string }; status_message?: string };
  run?: {
    assistant_message_id: string;
    user_message_id: string;
    content: string;
    status: string;
    caller_charge_micro: number;
    assistant_version_id: string;
  };
}
async function runtime<T>(
  path: string,
  method = "GET",
  body?: unknown,
  key?: string,
  signal?: AbortSignal,
): Promise<T> {
  const auth = useAuthStore(),
    who = `${auth.userType}:${auth.userInfo?.sub}:${auth.userInfo?.tenantId}`;
  const read = () =>
    fetch(joinUrl(apiBaseUrl, `/runtime/v1${path}`), {
      method,
      headers: {
        Authorization: `Bearer ${auth.accessToken}`,
        "Content-Type": "application/json",
        ...(key ? { "Idempotency-Key": key } : {}),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
      cache: "no-store",
      credentials: "omit",
      redirect: "error",
    });
  let response = await read();
  if (response.status === 401) {
    await auth.refreshAccessToken();
    if (who !== `${auth.userType}:${auth.userInfo?.sub}:${auth.userInfo?.tenantId}`)
      throw new Error("登录身份已变化");
    response = await read();
  }
  if (who !== `${auth.userType}:${auth.userInfo?.sub}:${auth.userInfo?.tenantId}`)
    throw new Error("登录身份已变化");
  const parsed = await response.json();
  if (!response.ok)
    throw new Error(
      parsed?.error?.message || parsed?.message || `任务暂时不可访问（${response.status}），请检查权限或重试`,
    );
  return parsed && typeof parsed === "object" && "data" in parsed ? parsed.data : parsed;
}
export const workspaceRuntimeApi = {
  models(role: AssetRole, signal?: AbortSignal) {
    return request<"ai-api-v1-users-me-workspace-chat-models" | "ai-api-v1-tenants-me-workspace-chat-models">({
      ...common,
      method: "GET",
      path: `${workspaceBase(role)}/chat/models`,
      signal,
    });
  },
  sessions(role: AssetRole, signal?: AbortSignal, limit = 50) {
    return request<
      "ai-api-v1-users-me-workspace-chat-sessions" | "ai-api-v1-tenants-me-workspace-chat-sessions"
    >({ ...common, method: "GET", path: `${workspaceBase(role)}/chat/sessions`, query: { limit }, signal });
  },
  create(role: AssetRole, body: OperationBody<"ai-api-v1-users-me-workspace-chat-sessions:create">) {
    return request<
      | "ai-api-v1-users-me-workspace-chat-sessions:create"
      | "ai-api-v1-tenants-me-workspace-chat-sessions:create"
    >({ ...common, method: "POST", path: `${workspaceBase(role)}/chat/sessions`, body });
  },
  session(role: AssetRole, id: string, signal?: AbortSignal) {
    return request<
      | "ai-api-v1-users-me-workspace-chat-sessions-sessionid"
      | "ai-api-v1-tenants-me-workspace-chat-sessions-sessionid"
    >({
      ...common,
      method: "GET",
      path: `${workspaceBase(role)}/chat/sessions/${encodeURIComponent(id)}`,
      pathParams: { sessionID: id },
      signal,
    });
  },
  submit(
    session: string,
    body: { content?: string; project_id?: string; regenerate_message_id?: string; file_ids?: string[] },
    key: string,
  ) {
    return runtime<{ id: string; duplicate: boolean }>(
      `/chat/sessions/${encodeURIComponent(session)}/tasks`,
      "POST",
      body,
      key,
    );
  },
  task(session: string, id: string, signal?: AbortSignal) {
    return runtime<AssistantTaskView>(
      `/chat/sessions/${encodeURIComponent(session)}/tasks/${encodeURIComponent(id)}`,
      "GET",
      undefined,
      undefined,
      signal,
    );
  },
  cancel(id: string) {
    return runtime(`/tasks/${encodeURIComponent(id)}/cancel`, "POST");
  },
};
export { runtime as workspaceRuntimeRequest };
