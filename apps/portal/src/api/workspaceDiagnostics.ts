import { createTypedOperationRequest, type OperationBody, type OperationResponse, joinUrl } from ".";
import { useAuthStore } from "@/stores/auth";
import { authenticatedRequest, apiBaseUrl, apiHeaders } from "./request";
export type DiagnosticRole = "admin" | "tenant" | "customer";
export type DiagnosticConsent = OperationBody<"ai-user-workspace-diagnostics-create">;
export type DiagnosticGrant = OperationResponse<"ai-user-workspace-diagnostics-create">;
export type DiagnosticContent = OperationResponse<"ai-admin-workspace-diagnostics-content">;
export type DiagnosticEvent = NonNullable<OperationResponse<"ai-user-workspace-diagnostics-events">["items"]>[number];
const request = createTypedOperationRequest(authenticatedRequest());
const common = { headers: apiHeaders, baseUrl: apiBaseUrl };
const base = (role: DiagnosticRole) => `/api/v1/${role === "admin" ? "admin" : role === "tenant" ? "tenants/me" : "users/me"}/workspace`;
export const diagnosticsApi = {
  grants(role: DiagnosticRole, cursor?: string, signal?: AbortSignal) {
    return request<"ai-user-workspace-diagnostics-list" | "ai-tenant-workspace-diagnostics-list" | "ai-admin-workspace-diagnostics-list">({ ...common, method: "GET", path: `${base(role)}/diagnostic-grants`, query: { cursor, limit: 20 }, signal });
  },
  events(role: DiagnosticRole, cursor?: string, signal?: AbortSignal) {
    return request<"ai-user-workspace-diagnostics-events" | "ai-tenant-workspace-diagnostics-events" | "ai-admin-workspace-diagnostics-events">({ ...common, method: "GET", path: `${base(role)}/content-access-events`, query: { cursor, limit: 20 }, signal });
  },
  create(role: Exclude<DiagnosticRole, "admin">, body: DiagnosticConsent, key: string) {
    return request<"ai-user-workspace-diagnostics-create" | "ai-tenant-workspace-diagnostics-create">({ ...common, method: "POST", path: `${base(role)}/diagnostic-grants`, body, headers: { ...apiHeaders, "Idempotency-Key": key } });
  },
  revoke(role: Exclude<DiagnosticRole, "admin">, grant: DiagnosticGrant, key: string) {
    return request<"ai-user-workspace-diagnostics-revoke" | "ai-tenant-workspace-diagnostics-revoke">({ ...common, method: "POST", path: `${base(role)}/diagnostic-grants/${grant.id}/revoke`, pathParams: { grantID: grant.id }, headers: { ...apiHeaders, "Idempotency-Key": key, "X-Expected-Revision": String(grant.revision) } });
  },
  content(id: string, signal?: AbortSignal) {
    return request<"ai-admin-workspace-diagnostics-content">({ ...common, method: "GET", path: `${base("admin")}/diagnostic-grants/${id}/content`, pathParams: { grantID: id }, signal });
  },
  async file(grantID: string, fileID: string, signal?: AbortSignal) {
    // Refresh the consent and recent-auth boundary before receiving any bytes.
    const content = await diagnosticsApi.content(grantID, signal);
    if (content.file?.id !== fileID) throw new Error("授权文件已变化，请重新读取");
    const response = await fetch(joinUrl(apiBaseUrl, `${base("admin")}/diagnostic-grants/${encodeURIComponent(grantID)}/files/${encodeURIComponent(fileID)}/content?variant=original`), { headers: { Authorization: `Bearer ${useAuthStore().accessToken}` }, signal, cache: "no-store", credentials: "omit", redirect: "error" });
    if (!response.ok) throw new Error("文件无法下载，授权可能已撤回或到期，请刷新后重试。");
    return response.blob();
  },
  async targets(role: Exclude<DiagnosticRole, "admin">, kind: DiagnosticConsent["target_kind"], signal?: AbortSignal) {
    const prefix = base(role);
    if (kind === "thread") {
      const page = await request<"ai-api-v1-users-me-workspace-chat-sessions" | "ai-api-v1-tenants-me-workspace-chat-sessions">({ ...common, method: "GET", path: `${prefix}/chat/sessions`, query: { limit: 100 }, signal });
      return (page.items ?? []).map(item => ({ id: item.id, label: item.title || "未命名会话" }));
    }
    if (kind === "file") {
      const page = await request<"ai-user-workspace-assets-files" | "ai-tenant-workspace-assets-files">({ ...common, method: "GET", path: `${prefix}/files`, query: { limit: 100 }, signal });
      return (page.items ?? []).filter(item => item.state === "ready").map(item => ({ id: item.id, label: item.name }));
    }
    if (kind === "artifact") {
      const page = await request<"ai-user-workspace-assets-artifacts" | "ai-tenant-workspace-assets-artifacts">({ ...common, method: "GET", path: `${prefix}/artifacts`, query: { limit: 100 }, signal });
      return (page.items ?? []).map(item => ({ id: item.id, label: item.file.name }));
    }
    return [];
  }
};
