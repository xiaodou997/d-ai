// @vitest-environment jsdom
import { describe, it, expect } from "vitest";
import { createSample, parseDocument, applyTextChanges, plainText, textElements } from "./document";
import { parseOutline, parseRewrite, parseImportedAI } from "./ai";
import { applyStyle } from "./styles";
import { readFileSync } from "node:fs";

describe("presentation document boundary", () => {
  it("preserves IDs, text and images while changing styles", () => {
    const sample = createSample(), changed = applyStyle(sample, "warm");
    expect(changed.slides.map(s => s.elements.map(e => e.id))).toEqual(sample.slides.map(s => s.elements.map(e => e.id)));
    expect(changed.slides.flatMap(s => s.elements.filter(e => e.type === "image"))).toEqual(sample.slides.flatMap(s => s.elements.filter(e => e.type === "image")));
    expect(plainText(textElements(changed, 0)[0].content)).toBe(plainText(textElements(sample, 0)[0].content));
    expect(changed.theme).not.toEqual(sample.theme);
  });
  it("treats model text as text and changes only the requested element", () => {
    const d = createSample(), id = textElements(d, 0)[0].id;
    const changes = parseRewrite(JSON.stringify({ text: '<img src=x onerror="alert(1)"> 新标题' }), { slideId: d.slides[0].id, elementId: id });
    const result = applyTextChanges(d, changes);
    expect(textElements(result, 0)[0].content).not.toContain("<img");
    expect(plainText(textElements(result, 0)[0].content)).toContain("<img");
    expect(result.slides.slice(1)).toEqual(d.slides.slice(1));
    expect(textElements(result, 0)[0].content).toContain("48px");
  });
  it("rejects unknown targets, locked targets and repeated IDs atomically", () => {
    const d = createSample(), el = textElements(d, 0)[0], before = JSON.stringify(d);
    expect(() => applyTextChanges(d, [{ slideId: d.slides[0].id, elementId: "foreign", text: "x" }])).toThrow();
    const c = { slideId: d.slides[0].id, elementId: el.id, text: "x" };
    expect(() => applyTextChanges(d, [c, c])).toThrow();
    expect(JSON.stringify(d)).toBe(before);
    el.lock = true; expect(() => applyTextChanges(d, [c])).toThrow();
  });
  it("rejects external images and unsupported or oversized documents", () => {
    const d = createSample(), image = d.slides[1].elements.find(e => e.type === "image")!;
    if (image.type === "image") image.src = "https://example.invalid/private.png";
    expect(() => parseDocument(d)).toThrow("嵌入");
    const duplicate = createSample(); duplicate.slides[1].id = duplicate.slides[0].id;
    expect(() => parseDocument(duplicate)).toThrow("唯一");
    expect(() => parseDocument({ ...createSample(), version: 100 })).toThrow("格式");
    expect(() => parseDocument({ ...createSample(), viewportSize: Infinity })).toThrow("画布");
  });
  it("sanitizes imported HTML and forbids CSS resource fetching", () => {
    const d = createSample();
    textElements(d, 0)[0].content = '<p onclick="alert(1)"><script>alert(1)</script><span style="font-size: 24px; background-image: url(https://example.invalid/x)">safe</span></p>';
    const result = textElements(parseDocument(d), 0)[0].content;
    expect(result).toContain("safe"); expect(result).not.toMatch(/script|onclick|url|background/);
  });
  it("requires a complete bounded five-page outline before any mutation", () => {
    const d = createSample(), before = JSON.stringify(d);
    expect(() => parseOutline('{"slides":[]}', d)).toThrow();
    const outline = JSON.stringify({ slides: Array.from({ length: 5 }, (_, i) => ({ title: "标题 " + i, body: "正文 " + i })) });
    const changes = parseOutline(outline, d);
    expect(changes).toHaveLength(10);
    expect(JSON.stringify(d)).toBe(before);
    expect(plainText(textElements(applyTextChanges(d, changes), 4)[0].content)).toBe("标题 4");
  });
  it("checks the original text before accepting externally generated changes", () => {
    const d = createSample(), el = textElements(d, 0)[0];
    const proposal = { format: "dai.presentation.changes", version: 1, changes: [{ slideId: d.slides[0].id, elementId: el.id, before: plainText(el.content), text: "新标题" }] };
    expect(parseImportedAI(JSON.stringify(proposal), d)).toHaveLength(1);
    proposal.changes[0].before = "过期的原文";
    expect(() => parseImportedAI(JSON.stringify(proposal), d)).toThrow("不一致");
  });
  it("keeps paragraph and manual line breaks when editing multi-line titles", () => {
    expect(plainText('<p>让想法</p><p>成为好演示<br>继续修改</p>')).toBe("让想法\n成为好演示\n继续修改");
    const d = createSample(), el = textElements(d,0)[0];
    const result = applyTextChanges(d,[{slideId:d.slides[0].id,elementId:el.id,text:"两行\n标题"}]);
    expect(plainText(textElements(result,0)[0].content)).toBe("两行\n标题");
  });
  it("preserves title size, weight and alignment when its paragraph also has styles", () => {
    const d=createSample(), el=textElements(d,0)[0];
    el.content='<p style="text-align:center"><span style="font-size:82px;font-weight:700">旧标题</span></p>';
    const result=applyTextChanges(d,[{slideId:d.slides[0].id,elementId:el.id,text:"新标题"}]);
    const html=textElements(result,0)[0].content;
    expect(html).toContain("82px"); expect(html).toContain("700"); expect(html).toContain("center");
  });
  it.each(["blueprint","editorial","business"])("loads the complete editable %s sample within document limits", name => {
    const raw = JSON.parse(readFileSync(`apps/portal/public/presentation-samples/${name}.json`,"utf8"));
    const d = parseDocument(raw);
    expect(d.slides).toHaveLength(3);
    expect(d.slides.every(s=>s.elements.filter(e=>e.type==="text").length>=5)).toBe(true);
    expect(d.slides[2].elements.filter(e=>e.type==="shape").length).toBeGreaterThan(6);
    expect(d.slides.every(s=>s.elements.every(e=>"height" in e && e.left>=0 && e.top>=0 && e.left+e.width<=1280 && e.top+e.height<=720))).toBe(true);
    const title = textElements(d,0).find(e=>e.textType==="title")!;
    expect(plainText(title.content)).toBe("让想法\n成为好演示");
    const next = applyTextChanges(d,[{slideId:d.slides[0].id,elementId:title.id,text:"修改后的\n主标题"}]);
    expect(next.slides.slice(1)).toEqual(d.slides.slice(1));
  });
});
