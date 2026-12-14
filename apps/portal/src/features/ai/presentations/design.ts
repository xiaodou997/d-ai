import packs from "./style-packs.json";
import { validateCreation, type CreationMetadata } from "./creation";
export const stylePacks = packs;
export type StyleID = "blueprint" | "editorial" | "business";
export type PageKind = "cover" | "section" | "statement" | "columns" | "process" | "comparison" | "closing";
export type DesignVersion = "1.0.0" | "1.1.0" | "1.2.0";
export type LayoutID = "image-cover" | "type-cover" | "focus" | "list" | "photo-notes" | "columns" | "timeline" | "steps" | "split" | "matrix" | "section" | "closing"
 | "editorial-feature" | "editorial-atlas" | "editorial-gallery" | "editorial-route" | "editorial-index" | "editorial-dialogue" | "editorial-chapter" | "editorial-manifesto";
export const layoutNames: Record<LayoutID,string> = {"image-cover":"图像封面","type-cover":"文字封面",focus:"观点聚焦",list:"要点展开","photo-notes":"图文编排",columns:"分栏陈述",timeline:"横向流程",steps:"纵向步骤",split:"分组对照",matrix:"信息矩阵",section:"章节过渡",closing:"收尾强调",
 "editorial-feature":"摄影特写","editorial-atlas":"错位图文","editorial-gallery":"视觉画廊","editorial-route":"色彩叙事","editorial-index":"深色索引","editorial-dialogue":"双面观点","editorial-chapter":"影像过场","editorial-manifesto":"大字宣言"};
export function layoutOptions(kind:PageKind,styleId?:StyleID):LayoutID[]{
 const basic=({cover:["image-cover","type-cover"],section:["section","type-cover"],statement:["focus","list"],columns:["photo-notes","columns"],process:["timeline","steps"],comparison:["split","matrix"],closing:["closing","type-cover"]} as Record<PageKind,LayoutID[]>)[kind];
 const magazine=({cover:[],section:["editorial-chapter"],statement:["editorial-feature","editorial-manifesto"],columns:["editorial-atlas","editorial-gallery"],process:["editorial-route","editorial-index"],comparison:["editorial-dialogue"],closing:["editorial-chapter"]} as Record<PageKind,LayoutID[]>)[kind];
 return styleId==="editorial"?[...magazine,...basic]:basic;
}
export interface ContentPoint { title: string; body: string }
export interface PageSpec { kind: PageKind; title: string; body: string; points: ContentPoint[] }
export interface ContentPlan { title: string; pages: PageSpec[] }
export interface SlotBinding {
 slideId: string; elementId: string; page: number; slot: "title" | "body" | "pointTitle" | "pointBody"; point?: number;
 geometry: [number, number, number, number]; detached?: boolean; layoutEdited?: boolean;
}
export interface DesignMetadata {
 version: 1; styleId: StyleID | "custom"; styleVersion: DesignVersion; compilerVersion: DesignVersion; layouts?: LayoutID[];
 source?: "conversation" | "platform" | "legacy"; plan?: ContentPlan; bindings: SlotBinding[]; sourceVersion?: 1; taskId?: string; requestId?: string;
 creation?: CreationMetadata;
}
export interface LayoutIssue { slideId: string; elementId: string; message: string }
const kinds = new Set(["cover","section","statement","columns","process","comparison","closing"]);
const text = (s: unknown, min: number, max: number): s is string => typeof s === "string" && Array.from(s.trim()).length >= min && Array.from(s.trim()).length <= max && !/[<>]/.test(s);
export function parsePlan(raw: unknown, flexible=false): ContentPlan {
 const d = raw as ContentPlan;
 if (!d || !text(d.title,1,80) || !Array.isArray(d.pages) || (flexible?(d.pages.length<2||d.pages.length>30):d.pages.length!==10)) throw new Error(flexible?"文稿名称不能为空，页数需要为 2 至 30 页。":"内容规划需要恰好十页。");
 d.pages.forEach((p,i) => {
  if (["cover","section","closing"].includes(p?.kind) && p.points?.length) throw new Error(`第 ${i+1} 页封面或章节页不应包含要点。`);
  if (!p || !kinds.has(p.kind) || !text(p.title,1,36) || !text(p.body,0,120) || !Array.isArray(p.points) || p.points.length > 4 ||
      (i===0 && p.kind!=="cover") || (i===d.pages.length-1 && p.kind!=="closing") || (["columns","process","comparison"].includes(p.kind) && p.points.length<2)) throw new Error(`第 ${i+1} 页内容不符合版式容量。`);
  for (const point of p.points) if (!point || !text(point.title,1,18) || !text(point.body,1,80)) throw new Error(`第 ${i+1} 页要点过长。`);
 });
 return JSON.parse(JSON.stringify(d));
}
export function parseDesign(raw: unknown): DesignMetadata {
 const d = raw as DesignMetadata;
 if (!d || d.version!==1 || !["custom",...packs.map(p=>p.id)].includes(d.styleId) || !["1.0.0","1.1.0","1.2.0"].includes(d.styleVersion) || !["1.0.0","1.1.0","1.2.0"].includes(d.compilerVersion) || !Array.isArray(d.bindings) || d.bindings.length>3000) throw new Error("风格工程元数据不合法。");
 if(d.layouts!==undefined && (!Array.isArray(d.layouts)||d.layouts.length>30||d.layouts.some(l=>!Object.hasOwn(layoutNames,l)))) throw new Error("页面版式记录不合法。");
 if(d.creation!==undefined)d.creation=validateCreation(d.creation);
 if(d.creation?.preset&&d.creation.preset.revision.definition.baseStyleId!==d.styleId)throw new Error("风格快照与当前风格不匹配。");
 // A plan becomes user-editable after compilation; initial AI capacity limits
 // no longer apply. The bounded canonical scene remains the export source.
 if (d.plan && (!Array.isArray(d.plan.pages) || d.plan.pages.length>30 || typeof d.plan.title!=="string" || d.plan.title.length>120)) throw new Error("内容规划元数据不合法。");
 if(d.plan) for(const p of d.plan.pages){if(!p || !kinds.has(p.kind) || typeof p.title!=="string" || p.title.length>20000 || typeof p.body!=="string" || p.body.length>20000 || !Array.isArray(p.points) || p.points.length>4 || p.points.some(pt=>!pt || typeof pt.title!=="string" || typeof pt.body!=="string" || pt.title.length>20000 || pt.body.length>20000)) throw new Error("内容规划元数据不合法。");}
 const ids=new Set<string>();
 for(const b of d.bindings){
  if(!b || typeof b.elementId!=="string" || ids.has(b.elementId) || typeof b.slideId!=="string" || !Number.isInteger(b.page) || b.page<0 || b.page>29 || !["title","body","pointTitle","pointBody"].includes(b.slot) || !Array.isArray(b.geometry) || b.geometry.length!==4 || b.geometry.some(n=>!Number.isFinite(n)) || (b.point!==undefined && (!Number.isInteger(b.point)||b.point<0||b.point>3))) throw new Error("内容槽位引用不合法。");
  ids.add(b.elementId);
 }
 return d;
}
