import DOMPurify from "dompurify";
import type { Slide, SlideTheme, PPTTextElement } from "@dai/pptist/src/types/slides";
import sample from "./sample.json";
import { parseDesign, type DesignMetadata } from "./design";

export const ENGINE_REVISION = "04e06cb397b7f146c6e3e4f62ccddc0b72c041d2";
export const MAX_DOCUMENT_BYTES = 8 * 1024 * 1024;
export interface PresentationDocument {
  format: "dai.presentation";
  version: 1 | 2;
  design?: DesignMetadata;
  engineRevision: string;
  title: string;
  viewportSize: number;
  viewportRatio: number;
  theme: SlideTheme;
  slides: Slide[];
}
export interface TextChange {
  slideId: string;
  elementId: string;
  text: string;
}
export interface EditorState {
  preview: boolean;
  revision: number;
  document: PresentationDocument;
  slideIndex: number;
  selectedIds: string[];
  canUndo: boolean;
  canRedo: boolean;
}
export function clone<T>(value: T): T { return JSON.parse(JSON.stringify(value)) as T; }
export function createSample(): PresentationDocument { return parseDocument(clone(sample)); }
export function plainText(html: string): string {
  const div = document.createElement("div");
  div.innerHTML = DOMPurify.sanitize(html);
  for (const br of div.querySelectorAll("br")) br.replaceWith(document.createTextNode("\n"));
  for (const block of div.querySelectorAll("p,div,li")) block.append(document.createTextNode("\n"));
  return (div.textContent || "").replace(/\n{3,}/g, "\n\n").trimEnd();
}
export function textHTML(text: string, previous: string): string {
  const div = document.createElement("div");
  div.innerHTML = cleanHTML(previous);
  const styled = Array.from(div.querySelectorAll<HTMLElement>("[style]"));
  const source = styled.find(el => !!el.style.fontSize)?.style;
  const align = div.querySelector<HTMLElement>("p")?.style.textAlign;
  return text.split("\n").map(line => {
    const p = document.createElement("p"), span = document.createElement("span");
    span.style.fontSize = source?.fontSize || "24px";
    for (const key of ["font-family", "font-weight", "font-style", "text-decoration", "color", "letter-spacing"]) {
      const value = source?.getPropertyValue(key);
      if (value) span.style.setProperty(key, value);
    }
    if (align) p.style.textAlign = align;
    span.textContent = line || " "; p.append(span);
    return p.outerHTML;
  }).join("");
}
function cleanHTML(html: string): string {
  const div = document.createElement("div");
  div.innerHTML = DOMPurify.sanitize(html, {
    ALLOWED_TAGS: ["p", "span", "strong", "em", "u", "s", "br", "ul", "ol", "li", "sup", "sub"],
    ALLOWED_ATTR: ["style"]
  });
  const allowed = new Set(["font-size", "font-family", "font-weight", "font-style", "text-decoration", "text-align", "color", "line-height", "letter-spacing"]);
  for (const el of div.querySelectorAll<HTMLElement>("[style]")) {
    for (const key of Array.from(el.style)) {
      if (!allowed.has(key) || /url|expression|[<>]/i.test(el.style.getPropertyValue(key))) el.style.removeProperty(key);
    }
  }
  return div.innerHTML;
}
export function parseDocument(value: unknown): PresentationDocument {
  const serialized = JSON.stringify(value);
  if (!serialized || new TextEncoder().encode(serialized).length > MAX_DOCUMENT_BYTES) throw new Error("工程文件超过 8 MiB 限制。");
  const d = JSON.parse(serialized) as PresentationDocument;
  if (!d || d.format !== "dai.presentation" || (d.version !== 1 && d.version !== 2) || d.engineRevision !== ENGINE_REVISION) throw new Error("不支持的工程格式或编辑器版本。");
  if (typeof d.title !== "string" || d.title.length > 120 || !Array.isArray(d.slides) || !d.slides.length || d.slides.length > 30) throw new Error("工程标题或页数不合法。");
  if (!Number.isFinite(d.viewportSize) || d.viewportSize < 320 || d.viewportSize > 2000 ||
      !Number.isFinite(d.viewportRatio) || d.viewportRatio < 0.4 || d.viewportRatio > 1.5 ||
      !d.theme || !Array.isArray(d.theme.themeColors)) throw new Error("工程画布或主题不合法。");
  const ids = new Set<string>();
  const unique = (id: string) => {
    if (typeof id !== "string" || !id || id.length > 100 || ids.has(id)) throw new Error("页面与元素 ID 必须唯一。");
    ids.add(id);
  };
  if (d.version === 2) d.design = parseDesign(d.design);
  else delete d.design;
  // Native tables and charts are admitted in the next compatibility stage.
  for (const slide of d.slides) {
    unique(slide.id);
    if (!Array.isArray(slide.elements) || slide.elements.length > 100) throw new Error("页面元素数量不合法。");
    if (slide.background && slide.background.type !== "solid") throw new Error("验证版暂只支持纯色背景。");
    delete slide.notes; delete slide.animations;
    for (const el of slide.elements) {
      unique(el.id);
      if (el.type !== "text" && el.type !== "image" && el.type !== "shape") throw new Error("验证版支持文字、图片与基础形状。");
      for (const key of ["left", "top", "width", "height", "rotate"] as const) {
        if (!Number.isFinite(el[key]) || Math.abs(el[key]) > 10000) throw new Error("元素位置或尺寸不合法。");
      }
      if (el.width <= 0 || el.height <= 0) throw new Error("元素尺寸必须为正数。");
      delete el.link;
      if (el.type === "text") {
        if (typeof el.content !== "string" || el.content.length > 20000) throw new Error("文字内容过长。");
        el.content = cleanHTML(el.content);
      }
      if (el.type === "shape") {
        if (typeof el.path !== "string" || el.path.length > 30000 || !Array.isArray(el.viewBox)) throw new Error("形状数据不合法。");
        if (el.text) el.text.content = cleanHTML(el.text.content);
        delete el.pattern;
      }
      if (el.type === "image" && (typeof el.src !== "string" || !/^data:image\/(png|jpeg|webp);base64,[a-zA-Z0-9+/=\s]+$/.test(el.src))) throw new Error("请使用嵌入工程的 PNG、JPEG 或 WebP 图片。");
    }
  }
  // Reject external resources even in optional upstream element properties.
  const activeResource = (v: unknown, key = ""): boolean => {
    // Rich text was sanitized above; these fields are rendered as content only.
    if (["content", "title", "name", "design"].includes(key)) return false;
    if (key === "src" && typeof v === "string" && /^data:image\/(png|jpeg|webp);base64,[a-zA-Z0-9+/=\s]+$/.test(v)) return false;
    if (typeof v === "string") return /(?:https?:\/\/|javascript:|url\b|expression|\\)/i.test(v);
    if (v && typeof v === "object") return Object.entries(v).some(([k, value]) => activeResource(value, k));
    return false;
  };
  if (activeResource(d)) throw new Error("工程不能包含外部资源或脚本地址。");
  if (d.design) d.design = reconcileDesign(d.design, d.slides);
  return d;
}
export function textElements(d: PresentationDocument, slideIndex: number): PPTTextElement[] {
  return (d.slides[slideIndex]?.elements || []).filter((el): el is PPTTextElement => el.type === "text");
}
export function applyTextChanges(d: PresentationDocument, changes: TextChange[]): PresentationDocument {
  const next = clone(d), seen = new Set<string>();
  if (!Array.isArray(changes) || changes.length < 1 || changes.length > 20) throw new Error("修改数量不合法。");
  for (const change of changes) {
    const el = next.slides.find(s => s.id === change.slideId)?.elements.find(e => e.id === change.elementId);
    if (!el || el.type !== "text" || el.lock || seen.has(change.elementId)) throw new Error("修改目标不存在、已锁定或重复。");
    if (typeof change.text !== "string" || !change.text.trim() || change.text.length > 1000) throw new Error("新文字为空或超过 1,000 字。");
    seen.add(change.elementId);
    el.content = textHTML(change.text, el.content);
  }
  return parseDocument(next);
}

// Upgrading does not reconstruct the scene or guess bindings in older projects.
export function migrateDocument(input: PresentationDocument): PresentationDocument {
  const d = parseDocument(input);
  if (d.version === 2) return d;
  return parseDocument({ ...d, version: 2, design: { version: 1, styleId: "custom", styleVersion: "1.0.0", compilerVersion: "1.0.0", sourceVersion: 1, source: "legacy", bindings: [] } });
}
export function reconcileDesign(input: DesignMetadata, slides: Slide[]): DesignMetadata {
  const design = clone(input);
  for (const b of design.bindings) {
    const el = slides.find(s => s.id === b.slideId)?.elements.find(e => e.id === b.elementId);
    if (!el || el.type !== "text") { b.detached = true; continue; }
    if (b.detached) continue;
    b.layoutEdited = [el.left, el.top, el.width, el.height].some((v,i) => v !== b.geometry[i]);
    const p = design.plan?.pages[b.page];
    if (!p) { b.detached = true; continue; }
    const value = plainText(el.content);
    if (b.slot === "title" || b.slot === "body") p[b.slot] = value;
    else if (b.point !== undefined && p.points[b.point]) p.points[b.point][b.slot === "pointTitle" ? "title" : "body"] = value;
    else b.detached = true;
  }
  return design;
}
