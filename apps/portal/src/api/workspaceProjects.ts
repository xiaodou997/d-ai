import { createTypedOperationRequest, joinUrl, type OperationBody, type OperationResponse } from ".";
import { authenticatedRequest, apiBaseUrl, apiHeaders } from "./request";
import { mutationHeaders } from "./workspaceAssistants";
import { useAuthStore } from "@/stores/auth";

const request = createTypedOperationRequest(authenticatedRequest());
const prefix = "/api/v1/users/me/workspace";
export type ArtifactShareInput = OperationBody<"ai-user-workspace-projects-share">;
export type ArtifactSharePreview = OperationResponse<"ai-user-workspace-projects-share-preview">;
export type ArtifactGrant = OperationResponse<"ai-user-workspace-projects-share">;
export type WorkspaceArtifact = OperationResponse<"ai-user-workspace-assets-artifact">;

export type ProjectOrigin = OperationResponse<"ai-user-workspace-projects-request-origin">;
export type WorkspaceProject = OperationResponse<"ai-user-workspace-projects-get">;
export type ProjectItem = NonNullable<OperationResponse<"ai-user-workspace-projects-items">["items"]>[number];
export type SharedArtifact = OperationResponse<"ai-user-workspace-projects-shared-get">;
export type TrashItem = NonNullable<OperationResponse<"ai-user-workspace-projects-trash">["items"]>[number];
const common = { headers: apiHeaders, baseUrl: apiBaseUrl };
export const workspaceProjectsApi = {
  list(state: "active" | "archived" = "active", cursor?: string, signal?: AbortSignal, limit = 100) { return request<"ai-user-workspace-projects-list">({ ...common,method:"GET",path:`${prefix}/projects`,query:{state,cursor,limit},signal }); },
  get(projectID: string, signal?: AbortSignal) { return request<"ai-user-workspace-projects-get">({ ...common,method:"GET",path:`${prefix}/projects/${projectID}`,pathParams:{projectID},signal }); },
  create(title: string, key: string) { return request<"ai-user-workspace-projects-create">({ ...common,method:"POST",path:`${prefix}/projects`,body:{title},headers:mutationHeaders(key) }); },
  rename(p: WorkspaceProject, title: string, key: string) { return request<"ai-user-workspace-projects-rename">({ ...common,method:"PATCH",path:`${prefix}/projects/${p.id}`,pathParams:{projectID:p.id},body:{title},headers:mutationHeaders(key,p.revision) }); },
  state(p: WorkspaceProject, state: "active" | "archived" | "deleted", key: string) { return request<"ai-user-workspace-projects-state">({ ...common,method:"PUT",path:`${prefix}/projects/${p.id}/state`,pathParams:{projectID:p.id},body:{state},headers:mutationHeaders(key,p.revision) }); },
  items(projectID: string, cursor?: string, signal?: AbortSignal) { return request<"ai-user-workspace-projects-items">({ ...common,method:"GET",path:`${prefix}/projects/${projectID}/items`,pathParams:{projectID},query:{cursor,limit:100},signal }); },
  link(p: WorkspaceProject, body: OperationBody<"ai-user-workspace-projects-link">, remove: boolean, key: string) { return request<"ai-user-workspace-projects-link" | "ai-user-workspace-projects-unlink">({ ...common,method:remove?"DELETE":"POST",path:`${prefix}/projects/${p.id}/items`,pathParams:{projectID:p.id},body,headers:mutationHeaders(key,p.revision) }); },
  grants(cursor?: string, signal?: AbortSignal) { return request<"ai-user-workspace-projects-grants">({ ...common,method:"GET",path:`${prefix}/artifact-grants`,query:{cursor,limit:100},signal }); },
  revoke(grant: ArtifactGrant, key: string) { return request<"ai-user-workspace-projects-revoke">({ ...common,method:"POST",path:`${prefix}/artifact-grants/${grant.id}/revoke`,pathParams:{grantID:grant.id},headers:mutationHeaders(key,grant.revision) }); },
  shared(cursor?: string, signal?: AbortSignal) { return request<"ai-user-workspace-projects-shared-list">({ ...common,method:"GET",path:`${prefix}/shared-artifacts`,query:{cursor,limit:100},signal }); },
  sharedItem(grantID: string, signal?: AbortSignal) { return request<"ai-user-workspace-projects-shared-get">({ ...common,method:"GET",path:`${prefix}/shared-artifacts/${grantID}`,pathParams:{grantID},signal }); },
  trash(cursor?: string, signal?: AbortSignal) { return request<"ai-user-workspace-projects-trash">({ ...common,method:"GET",path:`${prefix}/trash`,query:{cursor,limit:100},signal }); },
  restore(item: TrashItem, key: string) { return request<"ai-user-workspace-projects-restore">({ ...common,method:"POST",path:`${prefix}/trash/${item.kind}/${item.id}/restore`,pathParams:{kind:item.kind,id:item.id},headers:mutationHeaders(key,item.kind === "project" ? item.revision : undefined) }); },
  requestOrigin(requestID: string, signal?: AbortSignal) {
    return request<"ai-user-workspace-projects-request-origin">({ method: "GET", path: `${prefix}/requests/${encodeURIComponent(requestID)}/project`, pathParams: { requestID }, headers: apiHeaders, baseUrl: apiBaseUrl, signal });
  },
  artifacts(cursor?: string, signal?: AbortSignal) {
    return request<"ai-user-workspace-assets-artifacts">({ method: "GET", path: `${prefix}/artifacts`, query: { cursor, limit: 20 }, headers: apiHeaders, baseUrl: apiBaseUrl, signal });
  },
  preview(body: ArtifactShareInput, signal?: AbortSignal) {
    return request<"ai-user-workspace-projects-share-preview">({ method: "POST", path: `${prefix}/artifact-grants/preview`, body, headers: apiHeaders, baseUrl: apiBaseUrl, signal });
  },
  share(body: ArtifactShareInput, key: string) {
    return request<"ai-user-workspace-projects-share">({ method: "POST", path: `${prefix}/artifact-grants`, body, headers: { ...apiHeaders, "Idempotency-Key": key }, baseUrl: apiBaseUrl });
  },
  async previewImage(fileID: string, signal?: AbortSignal) {
    if (!/^[a-f0-9-]{36}$/i.test(fileID)) throw new Error("无效的图片引用");
    const auth = useAuthStore();
    const read = () => fetch(joinUrl(apiBaseUrl, `${prefix}/files/${encodeURIComponent(fileID)}/content?variant=preview`), {
      headers: { Authorization: `Bearer ${auth.accessToken}` }, signal, cache: "no-store", credentials: "omit", redirect: "error"
    });
    let response = await read();
    if (response.status === 401) { await auth.refreshAccessToken(); response = await read(); }
    if (!response.ok) throw new Error("图片已到期或无法预览，请重新选择成果。");
    return response.blob();
  }
};
