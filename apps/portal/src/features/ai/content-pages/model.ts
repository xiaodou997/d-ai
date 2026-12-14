export const PAGE_FORMAT = "dai.content-page";
export const MAX_DOCUMENT_BYTES = 700_000;
export const MAX_ASSET_BYTES = 4 * 1024 * 1024;
export const MAX_PORTABLE_BYTES = 16 * 1024 * 1024;
export type ThemeID = "archive" | "editorial" | "report";
export type PageKind = "lesson" | "feature" | "report";
export interface Source { id: string; label: string; detail: string; url?: string }
export interface Item { id: string; label: string; title: string; text: string }
interface BlockBase { id: string; title: string }
export type Block =
  | (BlockBase & { type: "text"; text: string })
  | (BlockBase & { type: "quote"; text: string; attribution: string })
  | (BlockBase & { type: "timeline" | "reveal"; items: Item[] })
  | (BlockBase & { type: "table"; columns: string[]; rows: string[][] })
  | (BlockBase & { type: "image"; assetId: string; alt: string; caption: string });
export interface Section { id: string; eyebrow: string; title: string; intro: string; layout: "stack" | "split"; sourceIds: string[]; blocks: Block[] }
export interface PageDocument {
  format: typeof PAGE_FORMAT; version: 1; id: string; kind: PageKind; theme: ThemeID;
  title: string; subtitle: string; eyebrow: string; audience: string;
  hero: { assetId: string; caption: string }; sections: Section[]; sources: Source[];
}
export interface Asset { id: string; name: string; data: string }
export type Assets = Record<string, Asset>;
export interface PageBundle { format: "dai.content-page.bundle"; version: 1; document: PageDocument; assets: Asset[] }
export interface Proposal { format: "dai.content-page.proposal"; documentId: string; baseDocument: PageDocument; summary: string; changes: { sectionId: string; blockId: string; replacement: Block }[] }

export const kindNames: Record<PageKind, string> = { lesson: "教学讲解", feature: "专题介绍", report: "图文报告" };
export const blockNames: Record<Block["type"], string> = { text: "正文", quote: "史料与引用", timeline: "时间线 / 步骤", reveal: "分步揭示", table: "比较表", image: "图片" };
export const clone = <T>(value: T): T => JSON.parse(JSON.stringify(value));
export const newID = () => crypto.randomUUID();
function fail(message: string): never { throw new Error(message); }
function record(v: unknown): Record<string, unknown> { if (!v || typeof v !== "object" || Array.isArray(v)) fail("内容格式不正确。"); return v as Record<string, unknown>; }
function text(v: unknown, max: number, required = false): string {
  if (typeof v !== "string" || v.length > max || (required && !v.trim())) fail("内容为空或超过容量，请检查输入。");
  return v;
}
function id(v: unknown): string { if (typeof v !== "string" || !/^[a-zA-Z0-9_-]{1,80}$/.test(v)) fail("内容标识不合法。"); return v; }
function array(v: unknown, min: number, max: number): unknown[] { if (!Array.isArray(v) || v.length < min || v.length > max) fail("章节、内容块或条目数量超出范围。"); return v; }
export function parseBlock(raw: unknown): Block {
  const b = record(raw), base = { id: id(b.id), title: text(b.title, 180) };
  switch (b.type) {
    case "text": return { ...base, type: "text", text: text(b.text, 16000) };
    case "quote": return { ...base, type: "quote", text: text(b.text, 12000), attribution: text(b.attribution, 600) };
    case "timeline": case "reveal": return { ...base, type: b.type, items: array(b.items, 1, 24).map(v => {
      const i = record(v); return { id: id(i.id), label: text(i.label, 120), title: text(i.title, 180, true), text: text(i.text, 6000) };
    }) };
    case "table": {
      const columns = array(b.columns, 1, 8).map(v => text(v, 180, true));
      const rows = array(b.rows, 1, 40).map(v => array(v, columns.length, columns.length).map(x => text(x, 3000)));
      return { ...base, type: "table", columns, rows };
    }
    case "image": return { ...base, type: "image", assetId: id(b.assetId), alt: text(b.alt, 600, true), caption: text(b.caption, 1000) };
    default: return fail("此内容类型尚不支持，请保留原文件。");
  }
}
export function parsePage(raw: unknown): PageDocument {
  const serialized = JSON.stringify(raw);
  if (!serialized || new TextEncoder().encode(serialized).length > MAX_DOCUMENT_BYTES) fail("文稿过大，请将图片作为独立素材保存。");
  const d = record(raw);
  if (d.format !== PAGE_FORMAT || d.version !== 1) fail("请选择内容页工程；不支持 PPTX 或未知版本。");
  if (!["lesson", "feature", "report"].includes(String(d.kind)) || !["archive", "editorial", "report"].includes(String(d.theme))) fail("内容类型或风格不支持。");
  const hero = record(d.hero);
  const sources = array(d.sources, 0, 60).map(v => {
    const s = record(v), result: Source = { id: id(s.id), label: text(s.label, 240, true), detail: text(s.detail, 2000) };
    if (s.url) { const url = text(s.url, 2000); if (!/^https?:\/\//i.test(url)) fail("来源链接只支持 HTTP 或 HTTPS。"); try { const parsed = new URL(url); if (parsed.username || parsed.password) fail("来源链接不能包含账号凭据。"); } catch { fail("来源链接不合法。"); } result.url = url; }
    return result;
  });
  const sections = array(d.sections, 1, 30).map(v => {
    const s = record(v);
    if (s.layout !== "stack" && s.layout !== "split") fail("章节布局不支持。");
    return { id: id(s.id), eyebrow: text(s.eyebrow, 120), title: text(s.title, 240, true), intro: text(s.intro, 6000),
      layout: s.layout, sourceIds: array(s.sourceIds, 0, 20).map(id), blocks: array(s.blocks, 1, 30).map(parseBlock) } as Section;
  });
  if (sections.reduce((n, s) => n + s.blocks.length, 0) > 300) fail("一个内容页最多容纳 300 个内容块。");
  const ids = new Set<string>();
  const unique = (value: string) => { if (ids.has(value)) fail("章节、来源或内容标识重复。"); ids.add(value); };
  sources.forEach(s => unique(s.id));
  sections.forEach(s => { unique(s.id); if (s.sourceIds.some(ref => !sources.some(source => source.id === ref))) fail("章节引用了不存在的来源。");
    s.blocks.forEach(b => { unique(b.id); if ("items" in b) b.items.forEach(i => unique(i.id)); });
  });
  return { format: PAGE_FORMAT, version: 1, id: id(d.id), kind: d.kind as PageKind, theme: d.theme as ThemeID,
    title: text(d.title, 240, true), subtitle: text(d.subtitle, 2000), eyebrow: text(d.eyebrow, 120), audience: text(d.audience, 300),
    hero: { assetId: hero.assetId ? id(hero.assetId) : "", caption: text(hero.caption, 1000) }, sections, sources };
}
export function parseAsset(raw: unknown): Asset {
  const a = record(raw), data = text(a.data, MAX_ASSET_BYTES * 1.4, true);
  if (!/^data:image\/(?:png|jpeg|webp);base64,[a-zA-Z0-9+/]+={0,2}$/.test(data)) fail("素材仅支持嵌入的 PNG、JPEG 和 WebP 图片。");
  const encoded = data.slice(data.indexOf(",") + 1);
  if (encoded.length % 4 !== 0 || encoded.length * .75 > MAX_ASSET_BYTES) fail("图片损坏或超过 4 MiB，请选择较小的图片。");
  const signature = atob(encoded.slice(0, 24));
  if (!(data.startsWith("data:image/png;") && signature.startsWith("\x89PNG\r\n\x1a\n")) &&
      !(data.startsWith("data:image/jpeg;") && signature.startsWith("\xff\xd8\xff")) &&
      !(data.startsWith("data:image/webp;") && signature.startsWith("RIFF") && signature.slice(8, 12) === "WEBP")) fail("图片格式与内容不匹配。");
  return { id: id(a.id), name: text(a.name, 240, true), data };
}
export function referencedAssets(d: PageDocument): string[] {
  return [...new Set([d.hero.assetId, ...d.sections.flatMap(s => s.blocks.flatMap(b => b.type === "image" ? [b.assetId] : []))].filter(Boolean))];
}
export function parseBundle(raw: unknown): PageBundle {
  const b = record(raw);
  if (b.format !== "dai.content-page.bundle" || b.version !== 1) fail("请选择导出的内容页工程文件。");
  if (new TextEncoder().encode(JSON.stringify(raw)).length > MAX_PORTABLE_BYTES) fail("工程包超过 16 MiB。");
  const document = parsePage(b.document), assets = array(b.assets, 0, 80).map(parseAsset);
  if (new Set(assets.map(a => a.id)).size !== assets.length) fail("素材标识重复。");
  if (referencedAssets(document).some(ref => !assets.some(a => a.id === ref))) fail("工程包缺少文稿引用的图片。");
  return { format: "dai.content-page.bundle", version: 1, document, assets };
}
export function applyProposal(current: PageDocument, raw: unknown): PageDocument {
  const p = record(raw);
  if (p.format !== "dai.content-page.proposal" || p.documentId !== current.id) fail("修改建议不属于当前文稿。");
  if (JSON.stringify(parsePage(p.baseDocument)) !== JSON.stringify(current)) fail("文稿已经修改，请基于最新工程重新生成建议。");
  text(p.summary, 1200, true);
  const next = clone(current), seen = new Set<string>();
  for (const value of array(p.changes, 1, 60)) {
    const c = record(value), section = next.sections.find(s => s.id === c.sectionId), blockID = id(c.blockId);
    if (!section || seen.has(blockID)) fail("修改目标不存在或重复。");
    const at = section.blocks.findIndex(b => b.id === blockID), replacement = parseBlock(c.replacement);
    if (at < 0 || replacement.id !== blockID) fail("修改建议不能改变内容块标识。");
    seen.add(blockID); section.blocks[at] = replacement;
  }
  return parsePage(next);
}
export function newBlock(type: Block["type"]): Block {
  const base = { id: newID(), title: "" };
  if (type === "text") return { ...base, type, text: "在这里写下需要表达的内容。" };
  if (type === "quote") return { ...base, type, text: "填写引文或史料。", attribution: "填写来源" };
  if (type === "table") return { ...base, type, columns: ["项目", "说明"], rows: [["待补充", "填写内容"]] };
  if (type === "image") return { ...base, type, assetId: "river-scroll", alt: "古画局部", caption: "请替换为与内容相关的图片，并填写来源。" };
  return { ...base, type, items: [{ id: newID(), label: type === "timeline" ? "阶段一" : "问题一", title: "填写标题", text: "填写说明或答案。" }] };
}
