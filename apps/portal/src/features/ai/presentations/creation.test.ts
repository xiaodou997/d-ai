// @vitest-environment jsdom
import { describe, it, expect } from "vitest";
import { builtinDefinition, copy, createDraft, creationMetadata, validateCatalog, validateDraft, validateDefinition, planningIssues, summarizeLayouts } from "./creation";
import { demoCases } from "./demo-cases";
import { parsePlan, type StyleID } from "./design";
import { compilePlan } from "./compiler";
import { parseDocument, plainText } from "./document";
const measure=(s:string,n:number)=>Array.from(s).reduce((v,c)=>v+(/[\u0000-\u00ff]/.test(c)?.57:1),0)*n;
const art={src:"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=",width:1,height:1};
describe("presentation creation workflow",()=>{
 it("accepts reviewed variable-length plans while keeping the AI ten-page boundary",()=>{
  const d=createDraft(parsePlan(demoCases[0].plan),"editorial");
  d.plan.pages.splice(3,0,copy(d.plan.pages[2]));d.pages.splice(3,0,{...copy(d.pages[2]),id:crypto.randomUUID()});
  expect(()=>parsePlan(d.plan)).toThrow();expect(parsePlan(d.plan,true).pages).toHaveLength(11);
  const result=compilePlan(d.plan,"editorial",{measure,creation:creationMetadata(d)});
  expect(result.document.slides).toHaveLength(11);expect(result.document.design?.creation?.pages[3].goal).toBe(d.pages[2].goal);
  const short={title:"两页文稿",pages:[d.plan.pages[0],d.plan.pages.at(-1)!]};
  expect(compilePlan(short,"business",{measure}).document.slides).toHaveLength(2);
 });
 it("preserves unfinished long copy and blocks confirmation instead of truncating it",()=>{
  const draft=createDraft(parsePlan(demoCases[0].plan),"editorial");draft.plan.pages[1].body="待整理的内容".repeat(60);
  expect(validateDraft(draft).plan.pages[1].body).toBe(draft.plan.pages[1].body);
  expect(planningIssues(draft.plan).some(s=>s.includes("正文超过"))).toBe(true);
  expect(()=>parsePlan(draft.plan,true)).toThrow();
 });
 it("captures reusable design preferences without retaining slide content",()=>{
  const draft=createDraft(parsePlan(demoCases[0].plan),"editorial"),compiled=compilePlan(draft.plan,"editorial",{measure});
  const definition=summarizeLayouts(draft,compiled.document.design!.layouts!);
  expect(JSON.stringify(definition)).not.toContain(draft.plan.title);
  expect(JSON.stringify(definition)).not.toContain(draft.plan.pages[1].body);
  expect(definition.layouts.process).toEqual(["editorial-route","editorial-index"]);
 });
 it("applies an immutable font and image-policy snapshot and preserves it in the project",()=>{
  const draft=createDraft(parsePlan(demoCases[0].plan),"editorial"),definition=builtinDefinition("editorial");
  definition.imagePolicy="none";definition.fonts.title="PingFang SC";
  draft.preset={id:"my-style",name:"文字策划",revision:{id:"v1",name:"初版",createdAt:"2026-10-20T00:00:00.000Z",definition:copy(definition)}};
  const options={measure,style:definition,assets:{cover:art,workshop:art,archive:art,gallery:[art]},creation:creationMetadata(draft)};
  const compiled=compilePlan(draft.plan,"editorial",options).document;
  expect(compiled.slides.every(s=>s.elements.every(e=>e.type!=="image"))).toBe(true);
  expect(compiled.slides[0].elements.find(e=>e.type==="text")?.defaultFontName).toBe("PingFang SC");
  const override=compilePlan(draft.plan,"editorial",{...options,visuals:["artwork"]}).document;
  expect(override.slides[0].elements.some(e=>e.type==="image")).toBe(true);
  definition.fonts.title="Songti SC";
  expect(compiled.design?.creation?.preset?.revision.definition.fonts.title).toBe("PingFang SC");
  expect(parseDocument(compiled).design?.creation).toEqual(creationMetadata(draft));
 });
 it("rejects executable styles, incompatible recipes and mismatched metadata",()=>{
  const definition=builtinDefinition("editorial");
  expect(()=>validateDefinition({...definition,colors:{...definition.colors,bg:"url(https://bad.test)"}})).toThrow();
  expect(()=>validateDefinition({...definition,fonts:{...definition.fonts,title:"external-font"}})).toThrow();
  expect(()=>validateDefinition({...definition,layouts:{process:["image-cover"]}})).toThrow();
  const draft=createDraft(parsePlan(demoCases[0].plan),"business");
  draft.preset={id:"custom",name:"错误风格",revision:{id:"v1",name:"初版",createdAt:new Date().toISOString(),definition}};
  expect(()=>validateDraft(draft)).toThrow();
  const compiled=compilePlan(draft.plan,"business",{measure}).document;compiled.design!.creation=creationMetadata(draft);
  expect(()=>parseDocument(compiled)).toThrow();
  expect(()=>validateCatalog({version:1,styles:[],favorites:["unknown"]})).toThrow();
 });
 it("retains all supplied copy in the three independent example topics",()=>{
  for(const example of demoCases)for(const style of ["editorial","business","blueprint"] as StyleID[]){
   const plan=parsePlan(example.plan),d=compilePlan(plan,style,{measure}).document;
   expect(d.slides).toHaveLength(10);
   for(const b of d.design!.bindings){
    const p=plan.pages[b.page],source=b.slot==="title"||b.slot==="body"?p[b.slot]:p.points[b.point!][b.slot==="pointTitle"?"title":"body"];
    const el=d.slides[b.page].elements.find(e=>e.id===b.elementId);
    expect(el?.type==="text"&&plainText(el.content)).toBe(source);
   }
  }
 });
});
