import { createTypedOperationRequest, type OperationResponse } from "@/api";
import { apiBaseUrl, apiHeaders, authenticatedRequest } from "@/api/request";

export type AccessReport = OperationResponse<"ai-tenant-user-access-check">;
export type AccessKind = "chat" | "image";
export type AccessTarget = {
  userId: string;
  tenantId: string;
  username: string;
  tenantName?: string;
};

const request = createTypedOperationRequest(authenticatedRequest());

export function checkUserAccess(
  role: "admin" | "tenant",
  target: AccessTarget,
  query: { kind: AccessKind; group_id?: string; model?: string },
  signal: AbortSignal,
): Promise<AccessReport> {
  const { userId, tenantId } = target;
  const shared = { method: "GET" as const, baseUrl: apiBaseUrl, headers: apiHeaders, query, signal };
  if (role === "admin") {
    return request<"ai-admin-user-access-check">({
      ...shared,
      path: "/api/v1/admin/tenants/" + encodeURIComponent(tenantId) + "/users/" + encodeURIComponent(userId) + "/access-check",
      pathParams: { tenantID: tenantId, userID: userId },
    });
  }
  return request<"ai-tenant-user-access-check">({
    ...shared,
    path: "/api/v1/tenants/me/users/" + encodeURIComponent(userId) + "/access-check",
    pathParams: { userID: userId },
  });
}
