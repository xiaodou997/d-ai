import { createTypedOperationRequest, joinUrl, type OperationBody, type OperationResponse } from ".";
import { apiBaseUrl, apiHeaders, authenticatedRequest } from "./request";
import { useAuthStore } from "@/stores/auth";
import { mutationHeaders, workspaceBase } from "./workspaceAssistants";
export type AssetRole = "user" | "tenant";
export type WorkspaceFile = OperationResponse<"ai-user-workspace-assets-file">;
export type WorkspaceArtifact = OperationResponse<"ai-user-workspace-assets-artifact">;
const request = createTypedOperationRequest(authenticatedRequest());
const common = { headers: apiHeaders, baseUrl: apiBaseUrl };
async function binary(path: string, method: string, signal?: AbortSignal, body?: File, headers?: Record<string,string>) {
  const auth = useAuthStore(), identity = `${auth.userInfo?.sub}:${auth.userInfo?.tenantId}`;
  const run = () => fetch(joinUrl(apiBaseUrl,path),{method,headers:{ Authorization:`Bearer ${auth.accessToken}`,...headers },body,signal,cache:"no-store",credentials:"omit",redirect:"error"});
  let response = await run();
  if (response.status===401) { await auth.refreshAccessToken(); if (`${auth.userInfo?.sub}:${auth.userInfo?.tenantId}` !== identity) throw new Error("登录身份已变化"); response = await run(); }
  if (!response.ok) throw new Error(response.status===404 ? "内容已到期、删除或不再有访问权限" : `文件操作失败（${response.status}），可重试`);
  return response;
}
export const assetsApi = {
  files(role: AssetRole, cursor?: string, signal?: AbortSignal) { return request<"ai-user-workspace-assets-files" | "ai-tenant-workspace-assets-files">({ ...common,method:"GET",path:`${workspaceBase(role)}/files`,query:{cursor,limit:100},signal }); },
  file(role: AssetRole, fileID: string, signal?: AbortSignal) { return request<"ai-user-workspace-assets-file" | "ai-tenant-workspace-assets-file">({ ...common,method:"GET",path:`${workspaceBase(role)}/files/${fileID}`,pathParams:{fileID},signal }); },
  artifacts(role: AssetRole, cursor?: string, signal?: AbortSignal) { return request<"ai-user-workspace-assets-artifacts" | "ai-tenant-workspace-assets-artifacts">({ ...common,method:"GET",path:`${workspaceBase(role)}/artifacts`,query:{cursor,limit:100},signal }); },
  artifact(role: AssetRole, artifactID: string, signal?: AbortSignal) { return request<"ai-user-workspace-assets-artifact" | "ai-tenant-workspace-assets-artifact">({ ...common,method:"GET",path:`${workspaceBase(role)}/artifacts/${artifactID}`,pathParams:{artifactID},signal }); },
  save(role: AssetRole, body: OperationBody<"ai-user-workspace-assets-save">, key: string) { return request<"ai-user-workspace-assets-save" | "ai-tenant-workspace-assets-save">({ ...common,method:"POST",path:`${workspaceBase(role)}/artifacts`,body,headers:mutationHeaders(key) }); },
  async upload(role: AssetRole, file: File, key: string, signal?: AbortSignal): Promise<WorkspaceFile> {
    const type = file.type || (file.name.toLowerCase().endsWith(".md") ? "text/markdown" : file.name.toLowerCase().endsWith(".txt") ? "text/plain" : "application/octet-stream");
    if (file.size>32*1024*1024) throw new Error("单个文件不能超过 32 MiB");
    const response = await binary(`${workspaceBase(role)}/files`,"POST",signal,file,{"Content-Type":type,"X-File-Name":encodeURIComponent(file.name),"Idempotency-Key":key}); return response.json();
  },
  async read(role: AssetRole, fileID: string, variant: "original" | "preview" = "original", signal?: AbortSignal) { return (await binary(`${workspaceBase(role)}/files/${encodeURIComponent(fileID)}/content?variant=${variant}`,"GET",signal)).blob(); },
  async readShared(grantID: string, fileID: string, variant: "original" | "preview", signal?: AbortSignal) { return (await binary(`${workspaceBase("user")}/shared-artifacts/${encodeURIComponent(grantID)}/files/${encodeURIComponent(fileID)}/content?variant=${variant}`,"GET",signal)).blob(); },
  deleteFile(role: AssetRole, fileID: string) { return request<"ai-user-workspace-assets-delete-file" | "ai-tenant-workspace-assets-delete-file">({ ...common,method:"DELETE",path:`${workspaceBase(role)}/files/${fileID}`,pathParams:{fileID} }); },
  deleteArtifact(role: AssetRole, artifactID: string) { return request<"ai-user-workspace-assets-delete-artifact" | "ai-tenant-workspace-assets-delete-artifact">({ ...common,method:"DELETE",path:`${workspaceBase(role)}/artifacts/${artifactID}`,pathParams:{artifactID} }); }
};
