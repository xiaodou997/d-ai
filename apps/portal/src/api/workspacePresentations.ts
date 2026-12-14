import { createTypedOperationRequest, type OperationResponse } from ".";
import { apiBaseUrl, apiHeaders, authenticatedRequest } from "./request";
import { mutationHeaders } from "./workspaceAssistants";
import { workspaceRuntimeRequest } from "./workspaceRuntime";
type StyleID = "blueprint" | "editorial" | "business";
const request=createTypedOperationRequest(authenticatedRequest()),prefix="/api/v1/users/me/workspace/presentations",common={headers:apiHeaders,baseUrl:apiBaseUrl};
export type CloudPresentation=OperationResponse<"ai-user-workspace-presentations-get">;
export type PresentationSummary=OperationResponse<"ai-user-workspace-presentations-save">;
export interface PresentationTaskRequest { kind:"plan"|"rewrite";brief:string;style_id:StyleID;group_id:string;model_code:string;document_id?:string;base_revision?:number;slide_id?:string;element_id?:string }
export interface PresentationResult { state:"design_ready"|"proposal_ready";style_id:StyleID;plan?:unknown;document_id?:string;base_revision?:number;slide_id?:string;element_id?:string;before?:string;text?:string }
export interface PresentationTask { id:string;status:string;model?:string;request_id?:string;error?:{code:string;message:string};usage?:{cost_usd:number};result?:PresentationResult;created_at:number }
export const presentationsApi={
 list(cursor?:string,signal?:AbortSignal){return request<"ai-user-workspace-presentations-list">({...common,method:"GET",path:prefix,query:{limit:20,cursor},signal});},
 get(presentationID:string,revision=0,signal?:AbortSignal){return request<"ai-user-workspace-presentations-get">({...common,method:"GET",path:`${prefix}/${presentationID}`,pathParams:{presentationID},query:{revision},signal});},
 create(document:string,key:string){return request<"ai-user-workspace-presentations-create">({...common,method:"POST",path:prefix,body:{document},headers:mutationHeaders(key)});},
 save(presentationID:string,revision:number,document:string,key:string){return request<"ai-user-workspace-presentations-save">({...common,method:"PUT",path:`${prefix}/${presentationID}`,pathParams:{presentationID},body:{document},headers:mutationHeaders(key,revision)});},
 versions(presentationID:string,signal?:AbortSignal){return request<"ai-user-workspace-presentations-versions">({...common,method:"GET",path:`${prefix}/${presentationID}/versions`,pathParams:{presentationID},signal});},
 submit(input:PresentationTaskRequest,key:string){return workspaceRuntimeRequest<{id:string;duplicate:boolean}>("/presentations/tasks","POST",input,key);},
 tasks(after?:string,signal?:AbortSignal){return workspaceRuntimeRequest<{items:PresentationTask[];has_more:boolean}>(`/presentations/tasks${after?`?starting_after=${encodeURIComponent(after)}`:""}`,"GET",undefined,undefined,signal);},
 task(id:string,signal?:AbortSignal){return workspaceRuntimeRequest<PresentationTask>(`/presentations/tasks/${encodeURIComponent(id)}`,"GET",undefined,undefined,signal);},
 cancel(id:string){return workspaceRuntimeRequest(`/tasks/${encodeURIComponent(id)}/cancel`,"POST");}
};
