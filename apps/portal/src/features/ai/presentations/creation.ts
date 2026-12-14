import { layoutOptions, stylePacks, type ContentPlan, type PageKind, type StyleID, type LayoutID, type DesignVersion } from "./design";

export type VisualMode = "auto" | "text" | "artwork";
export interface PageIntent { id:string; goal:string; visual:VisualMode; imageBrief:string; layouts:Partial<Record<StyleID,LayoutID>> }
export interface StyleDefinition {
 baseStyleId:StyleID; baseVersion:DesignVersion;
 colors:typeof stylePacks[number]["colors"]; fonts:typeof stylePacks[number]["fonts"];
 imagePolicy:"artwork"|"none"; layouts:Partial<Record<PageKind,LayoutID[]>>;
}
export interface StyleRevision { id:string; name:string; createdAt:string; definition:StyleDefinition }
export interface PersonalStyle { id:string; name:string; description:string; versions:StyleRevision[] }
export interface StyleCatalog { version:1; favorites:string[]; styles:PersonalStyle[] }
export interface PresetSelection { id:string; name:string; revision:StyleRevision }
export interface CreationMetadata {
 version:1; audience:string; purpose:string;
 pages:{slideId:string;goal:string;visual:VisualMode;imageBrief:string}[];
 preset?:PresetSelection;
}
export interface CreationDraft {
 version:1; stage:"outline"|"planning"|"design"; plan:ContentPlan; pages:PageIntent[];
 audience:string; purpose:string; styleId:StyleID; preset?:PresetSelection;
}
export const kindNames:Record<PageKind,string>={cover:"封面",section:"章节过渡",statement:"核心观点",columns:"并列内容",process:"流程步骤",comparison:"比较分析",closing:"结束页"};
export const visualNames:Record<VisualMode,string>={auto:"跟随风格",text:"文字与图形",artwork:"使用风格配图"};
export const copy=<T>(value:T):T=>JSON.parse(JSON.stringify(value));
const bounded=(v:unknown,max:number)=>typeof v==="string"&&Array.from(v).length<=max;
const safeID=(v:unknown)=>typeof v==="string"&&/^[a-zA-Z0-9:_-]{1,100}$/.test(v);
const validStyle=(v:unknown):v is StyleID=>stylePacks.some(p=>p.id===v);
function bad():never{throw new Error("创作规划或风格文件格式不正确。");}
export function builtinDefinition(id:StyleID):StyleDefinition{
 const p=stylePacks.find(p=>p.id===id)!;
 return copy({baseStyleId:id,baseVersion:p.version as DesignVersion,colors:p.colors,fonts:p.fonts,imagePolicy:"artwork",layouts:{}});
}
export function validateDefinition(value:unknown):StyleDefinition{
 const d=value as StyleDefinition;
 if(!d||!validStyle(d.baseStyleId)||!["1.0.0","1.1.0","1.2.0"].includes(d.baseVersion)||!["artwork","none"].includes(d.imagePolicy)||!d.colors||!d.fonts||!d.layouts||Array.isArray(d.layouts))bad();
 for(const k of Object.keys(stylePacks[0].colors) as (keyof StyleDefinition["colors"])[])if(!/^#[0-9a-f]{6}$/i.test(d.colors[k]))bad();
 for(const k of ["body","title","number"] as const)if(!["PingFang SC","Songti SC","Menlo"].includes(d.fonts[k]))bad();
 for(const [kind,layouts] of Object.entries(d.layouts)){
  if(!Object.hasOwn(kindNames,kind)||!Array.isArray(layouts)||layouts.length>10||layouts.some(l=>!layoutOptions(kind as PageKind,d.baseStyleId).includes(l)))bad();
 }
 return copy(d);
}
function validateRevision(r:StyleRevision){
 if(!r||!safeID(r.id)||!bounded(r.name,40)||!r.name.trim()||!bounded(r.createdAt,40)||!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})$/.test(r.createdAt)||!Number.isFinite(Date.parse(r.createdAt)))bad();
 validateDefinition(r.definition);
}
function validatePreset(p:PresetSelection){
 if(!p||!safeID(p.id)||!bounded(p.name,60)||!p.name.trim())bad();validateRevision(p.revision);
}
export function validateCatalog(value:unknown):StyleCatalog{
 const c=value as StyleCatalog;
 if(!c||c.version!==1||!Array.isArray(c.favorites)||c.favorites.length>60||!Array.isArray(c.styles)||c.styles.length>50)bad();
 const ids=new Set<string>();
 for(const s of c.styles){
  if(!s||!safeID(s.id)||validStyle(s.id)||ids.has(s.id)||!bounded(s.name,60)||!s.name.trim()||!bounded(s.description,180)||!Array.isArray(s.versions)||!s.versions.length||s.versions.length>20)bad();
  ids.add(s.id);const revisions=new Set<string>();
  for(const r of s.versions){validateRevision(r);if(revisions.has(r.id))bad();revisions.add(r.id);}
 }
 if(c.favorites.some(id=>!validStyle(id)&&!ids.has(id))||new Set(c.favorites).size!==c.favorites.length)bad();
 return copy(c);
}
export function validateCreation(value:unknown):CreationMetadata{
 const d=value as CreationMetadata;
 if(!d||d.version!==1||!bounded(d.audience,200)||!bounded(d.purpose,300)||!Array.isArray(d.pages)||d.pages.length>30)bad();
 const ids=new Set<string>();
 for(const p of d.pages){
  if(!p||!safeID(p.slideId)||ids.has(p.slideId)||!bounded(p.goal,300)||!bounded(p.imageBrief,500)||!Object.hasOwn(visualNames,p.visual))bad();ids.add(p.slideId);
 }
 if(d.preset!==undefined)validatePreset(d.preset);
 return copy(d);
}
export function createDraft(plan:ContentPlan,styleId:StyleID):CreationDraft{
 return {version:1,stage:"outline",plan:copy(plan),audience:"",purpose:"",styleId,pages:plan.pages.map(p=>({id:crypto.randomUUID(),goal:p.title.replaceAll("\n",""),visual:"auto",imageBrief:"",layouts:{}}))};
}
// In-progress copy may exceed final layout capacity. Persist it without truncation;
// parsePlan(..., true) enforces the final capacities at the confirmation boundary.
export function validateDraft(value:unknown):CreationDraft{
 const d=value as CreationDraft;
 if(!d||d.version!==1||!["outline","planning","design"].includes(d.stage)||!validStyle(d.styleId)||!bounded(d.audience,200)||!bounded(d.purpose,300)||!d.plan||!bounded(d.plan.title,120)||!Array.isArray(d.plan.pages)||d.plan.pages.length<2||d.plan.pages.length>30||!Array.isArray(d.pages)||d.pages.length!==d.plan.pages.length)bad();
 if(d.plan.pages[0]?.kind!=="cover"||d.plan.pages.at(-1)?.kind!=="closing")bad();
 const ids=new Set<string>();
 d.plan.pages.forEach((p,i)=>{
  if(!p||!Object.hasOwn(kindNames,p.kind)||!bounded(p.title,2000)||!bounded(p.body,6000)||!Array.isArray(p.points)||p.points.length>4||p.points.some(pt=>!pt||!bounded(pt.title,2000)||!bounded(pt.body,6000)))bad();
  const intent=d.pages[i];
  if(!intent||!safeID(intent.id)||ids.has(intent.id)||!bounded(intent.goal,300)||!bounded(intent.imageBrief,500)||!Object.hasOwn(visualNames,intent.visual)||!intent.layouts||Array.isArray(intent.layouts))bad();
  ids.add(intent.id);
  for(const [style,l] of Object.entries(intent.layouts))if(!validStyle(style)||!layoutOptions(p.kind,style).includes(l))bad();
 });
 if(d.preset!==undefined){validatePreset(d.preset);if(d.preset.revision.definition.baseStyleId!==d.styleId)bad();}
 return copy(d);
}
export function summarizeLayouts(draft:CreationDraft,layouts:LayoutID[]):StyleDefinition{
 const definition=copy(draft.preset?.revision.definition||builtinDefinition(draft.styleId));
 const previous=copy(definition.layouts);
 definition.layouts={};
 draft.plan.pages.forEach((p,i)=>{
  const family=previous[p.kind],occurrence=draft.plan.pages.slice(0,i).filter(item=>item.kind===p.kind).length;
  const layout=draft.pages[i].layouts[draft.styleId]||(family?.length?family[occurrence%family.length]:layouts[i]);
  const list=definition.layouts[p.kind]??=[];if(layout&&!list.includes(layout))list.push(layout);
 });
 return definition;
}
export function creationMetadata(draft:CreationDraft):CreationMetadata{
 return validateCreation({version:1,audience:draft.audience,purpose:draft.purpose,pages:draft.pages.map((p,i)=>({slideId:"p"+(i+1),goal:p.goal,visual:p.visual,imageBrief:p.imageBrief})),...(draft.preset?{preset:draft.preset}:{})});
}
export function planningIssues(plan:ContentPlan):string[]{
 const issues:string[]=[];
 if(!plan.title.trim()||Array.from(plan.title).length>80)issues.push("文稿名称需要 1 至 80 字。");
 plan.pages.forEach((p,i)=>{
  const prefix=`第 ${i+1} 页：`;
  if(!p.title.trim()||Array.from(p.title).length>36)issues.push(prefix+"标题需要 1 至 36 字。");
  if(Array.from(p.body).length>120)issues.push(prefix+"正文超过 120 字，请精简或拆页。");
  if(["cover","section","closing"].includes(p.kind)&&p.points.length)issues.push(prefix+"此页面类型不包含要点，请调整类型或移走要点。");
  if(["columns","process","comparison"].includes(p.kind)&&p.points.length<2)issues.push(prefix+"至少需要两个要点。");
  p.points.forEach((pt,j)=>{if(!pt.title.trim()||Array.from(pt.title).length>18||!pt.body.trim()||Array.from(pt.body).length>80)issues.push(prefix+`要点 ${j+1} 的标题需为 1 至 18 字，说明需为 1 至 80 字。`);});
 });
 return issues;
}
