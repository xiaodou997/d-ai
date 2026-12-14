// @vitest-environment jsdom
import { describe, it, expect } from "vitest";
import { compilePlan } from "./compiler";
import { parsePlan, parseDesign, stylePacks, type StyleID } from "./design";
import { createSample, migrateDocument, parseDocument, applyTextChanges, plainText } from "./document";
import sample from "./demo-plan.json";
import { readFileSync } from "node:fs";
const measure=(s:string,n:number)=>Array.from(s).reduce((v,c)=>v+(/[\u0000-\u00ff]/.test(c)?.57:1),0)*n;
describe("versioned presentation compilation",()=>{
 it("compiles ten complete editable slides in three genuinely different arrangements",()=>{
  const signatures=new Set<string>();
  for(const pack of stylePacks){const {document,issues}=compilePlan(parsePlan(sample),pack.id as StyleID,{measure});expect(document.slides).toHaveLength(10);expect(document.version).toBe(2);expect(issues).toEqual([]);
   const ids=document.slides.flatMap(s=>[s.id,...s.elements.map(e=>e.id)]);expect(new Set(ids).size).toBe(ids.length);
   for(const slide of document.slides){expect(slide.elements.length).toBeLessThanOrEqual(100);for(const e of slide.elements){expect(e.left).toBeGreaterThanOrEqual(0);expect(e.top).toBeGreaterThanOrEqual(0);expect(e.left+e.width).toBeLessThanOrEqual(1280);expect(e.top+("height" in e ? e.height : 0)).toBeLessThanOrEqual(720);}}
   for(const b of document.design!.bindings){const el=document.slides[b.page].elements.find(e=>e.id===b.elementId);expect(el?.type).toBe("text");if(el?.type!=="text")throw new Error("missing native text");const page=sample.pages[b.page];const value=b.slot==="title"||b.slot==="body"?page[b.slot]:page.points[b.point!][b.slot==="pointTitle"?"title":"body"];expect(plainText(el.content)).toBe(value);}
   signatures.add(JSON.stringify(document.slides.map(s=>s.elements.map(e=>[e.type,e.left,e.top,e.width,"height" in e ? e.height : 0]))));
  }expect(signatures.size).toBe(3);
 });
 it("upgrades v1 without rebuilding or losing scene elements",()=>{const before=createSample(),after=migrateDocument(before);expect(before.version).toBe(1);expect(after.version).toBe(2);expect(after.slides).toEqual(before.slides);expect(after.design?.sourceVersion).toBe(1);expect(migrateDocument(after)).toEqual(after);});
 it("keeps manual positions and syncs only the edited content binding",()=>{
  const d=compilePlan(parsePlan(sample),"blueprint",{measure}).document,b=d.design!.bindings[0];const el=d.slides[0].elements.find(e=>e.id===b.elementId)!;el.left+=5;
  const next=applyTextChanges(d,[{slideId:b.slideId,elementId:b.elementId,text:"保留人工编辑的新标题"}]);expect(next.design?.plan?.pages[0].title).toBe("保留人工编辑的新标题");expect(next.design?.bindings[0].layoutEdited).toBe(true);expect(next.slides[0].elements.find(e=>e.id===b.elementId)?.left).toBe(el.left);
  next.slides[0].elements=next.slides[0].elements.filter(e=>e.id!==b.elementId);expect(parseDocument(next).design?.bindings[0].detached).toBe(true);
 });
 it("keeps source URLs as plain text without enabling external resources",()=>{
  const plan=structuredClone(sample);plan.pages[0].body="参考资料：https://example.test/report";
  const d=compilePlan(parsePlan(plan),"business",{measure}).document;expect(d.slides[0].elements.some(e=>e.type==="text"&&plainText(e.content).includes("https://example.test/report"))).toBe(true);
 });
 it("rejects invalid AI capacity and malformed persisted bindings",()=>{
  const tooLong=structuredClone(sample);tooLong.pages[1].title="长".repeat(37);expect(()=>parsePlan(tooLong)).toThrow();
  const d=compilePlan(parsePlan(sample),"business",{measure}).document;d.design!.bindings[0].geometry=[0,0,NaN,10];expect(()=>parseDesign(d.design)).toThrow();
 });
 it("reports oversized text without dropping or rasterizing the content",()=>{
  const long=structuredClone(sample);long.pages[2].points.forEach(p=>{p.title="标题".repeat(9);p.body="正文".repeat(40);});
  const result=compilePlan(parsePlan(long),"editorial",{measure});expect(result.document.slides[2].elements.some(e=>e.type==="text"&&plainText(e.content)==="正文".repeat(40))).toBe(true);
 });
 it("keeps every content slot when a page changes layout and embeds portable artwork",()=>{
  const cover={src:"data:image/jpeg;base64,"+readFileSync("apps/portal/public/presentation-design/assets/editorial.jpg").toString("base64"),width:960,height:1200};
  const detail={...cover,src:"data:image/jpeg;base64,"+readFileSync("apps/portal/public/presentation-design/assets/paper-study.jpg").toString("base64")};
  const first=compilePlan(parsePlan(sample),"editorial",{measure,assets:{cover,detail}}).document;
  const next=compilePlan(parsePlan(sample),"editorial",{measure,assets:{cover,detail},layouts:{0:"type-cover",2:"columns",3:"steps",5:"matrix"}}).document;
  expect(first.design?.styleVersion).toBe("1.2.0");
  expect(first.slides[0].elements.some(e=>e.type==="image")).toBe(true);
  expect(next.slides[0].elements.some(e=>e.type==="image")).toBe(false);
  expect(first.design?.plan).toEqual(next.design?.plan);
  for(let i=0;i<10;i++){
   const bound=(d:typeof first)=>d.design!.bindings.filter(b=>b.page===i).map(b=>[b.slot,b.point,plainText((d.slides[i].elements.find(e=>e.id===b.elementId)! as any).content)]).sort();
   expect(bound(first)).toEqual(bound(next));
  }
  expect(next.design?.layouts?.[3]).toBe("steps");
  expect(JSON.stringify(first).length).toBeLessThan(8*1024*1024);
 });
 it("retains native content and canvas bounds across the magazine recipes and missing-art fallbacks",()=>{
  const image=(name:string)=>({src:"data:image/jpeg;base64,"+readFileSync("apps/portal/public/presentation-design/assets/"+name+".jpg").toString("base64"),width:1440,height:960});
  const assets={cover:image("editorial"),detail:image("paper-study"),workshop:image("editorial-workshop"),archive:image("editorial-archive"),gallery:[image("blueprint"),image("editorial"),image("business")]};
  const result=compilePlan(parsePlan(sample),"editorial",{measure,assets}),doc=result.document;
  expect(result.issues).toEqual([]);
  expect(doc.design?.layouts).toEqual(["image-cover","editorial-feature","editorial-atlas","editorial-route","editorial-chapter","editorial-dialogue","editorial-gallery","editorial-index","editorial-manifesto","editorial-chapter"]);
  expect(doc.slides.flatMap(s=>s.elements).filter(e=>e.type==="image")).toHaveLength(8);
  expect(JSON.stringify(doc).length).toBeLessThan(8*1024*1024);
  for(const slide of doc.slides)for(const e of slide.elements){
   expect(e.left).toBeGreaterThanOrEqual(0);expect(e.top).toBeGreaterThanOrEqual(0);
   expect(e.left+e.width).toBeLessThanOrEqual(1280);expect(e.top+("height" in e?e.height:0)).toBeLessThanOrEqual(720);
  }
  const fallback=compilePlan(parsePlan(sample),"editorial",{measure,layouts:{1:"editorial-feature",2:"editorial-atlas",4:"editorial-chapter",6:"editorial-gallery"}}).document;
  expect(fallback.slides.every(s=>s.elements.every(e=>e.type!=="image"))).toBe(true);
  for(const d of [doc,fallback])for(const b of d.design!.bindings){
   const item=sample.pages[b.page],el=d.slides[b.page].elements.find(e=>e.id===b.elementId);
   const source=b.slot==="title"||b.slot==="body"?item[b.slot]:item.points[b.point!][b.slot==="pointTitle"?"title":"body"];
   expect(el?.type==="text"&&plainText(el.content)).toBe(source);
  }
  expect(doc.design!.bindings.length).toBe(fallback.design!.bindings.length);
 });
 it("loads the previous design version without applying the new recipes",()=>{
  const legacy=JSON.parse(readFileSync("docs/fixtures/presentations/compiled-v2.json","utf8"));
  expect(legacy.design.compilerVersion).toBe("1.0.0");
  expect(migrateDocument(legacy)).toEqual(parseDocument(legacy));
  const previous=JSON.parse(readFileSync("docs/fixtures/presentations/compiled-design-1.1.json","utf8"));
  expect(previous.design.compilerVersion).toBe("1.1.0");
  expect(migrateDocument(previous)).toEqual(parseDocument(previous));
  const invalid=structuredClone(legacy);invalid.design.layouts=["unknown"];expect(()=>parseDocument(invalid)).toThrow();
 });
});
