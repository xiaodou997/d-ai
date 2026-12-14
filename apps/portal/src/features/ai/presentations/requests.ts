import type { PresentationTaskRequest } from "@/api/workspacePresentations";
export interface GenerationIntent { key:string; input:PresentationTaskRequest }
// Write intent before a paid request; an unknown outcome can be retried using
// the same durable key after refresh. Local content is isolated by account.
const key=(identity:string)=>`dai.presentation.intent:${identity}`;
export function readGenerationIntent(identity:string):GenerationIntent|undefined {
 const raw=localStorage.getItem(key(identity));if(!raw)return;
 const v=JSON.parse(raw) as GenerationIntent;
 if(!v || typeof v.key!=="string" || !v.input || raw.length>40000)throw new Error("上次生成请求无法恢复，请检查任务列表。");return v;
}
export function writeGenerationIntent(identity:string,v:GenerationIntent){localStorage.setItem(key(identity),JSON.stringify(v));}
export function clearGenerationIntent(identity:string){localStorage.removeItem(key(identity));}
