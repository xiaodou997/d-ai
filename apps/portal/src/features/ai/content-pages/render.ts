import css from "./page.css?raw";
import runtime from "./page-runtime.js?raw";
import themes from "./themes.json";
import { parseAsset, parsePage, type Assets, type Block, type PageDocument } from "./model";
export const escapeHTML = (value: string) => value.replace(/[&<>"']/g, ch => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]!));
const e = escapeHTML;
function imageHTML(id: string, alt: string, assets: Assets, className = ""): string {
  const asset = assets[id];
  if (!asset) return '<div class="image-missing">图片尚未载入或已缺失，请返回编辑器检查素材。</div>';
  return '<img class="' + className + '" src="' + e(parseAsset(asset).data) + '" alt="' + e(alt) + '" loading="' + (className === 'panorama' ? 'eager' : 'lazy') + '" />';
}
function renderBlock(b: Block, assets: Assets): string {
  const title = b.title ? "<h3>" + e(b.title) + "</h3>" : "";
  switch (b.type) {
    case "text": return title + '<div class="block-text"><p>' + e(b.text) + "</p></div>";
    case "quote": return title + '<blockquote class="block-quote"><p>' + e(b.text) + "</p><cite>" + e(b.attribution) + "</cite></blockquote>";
    case "table": return title + '<div class="table-scroll" tabindex="0" role="region" aria-label="' + e(b.title || "数据表格") + '"><table><thead><tr>' + b.columns.map(c => '<th scope="col">' + e(c) + "</th>").join("") + "</tr></thead><tbody>" + b.rows.map(row => "<tr>" + row.map(c => "<td>" + e(c) + "</td>").join("") + "</tr>").join("") + "</tbody></table></div>";
    case "reveal": return title + b.items.map((i, index) => '<details class="answer"><summary><span class="answer-label">' + e(i.label || String(index + 1).padStart(2, "0")) + '</span><span class="answer-title">' + e(i.title) + '</span><span class="toggle" aria-hidden="true">＋</span></summary><div class="answer-body"><p>' + e(i.text) + "</p></div></details>").join("");
    case "timeline": return '<div data-steps>' + title + '<ol class="timeline">' + b.items.map((i, index) => "<li" + (index ? " hidden" : "") + '><span class="time">' + e(i.label || String(index + 1)) + '</span><div><h3>' + e(i.title) + "</h3><p>" + e(i.text) + "</p></div></li>").join("") + '</ol><div class="step-controls"><span class="step-status" role="status">1 / ' + b.items.length + '</span><button class="page-button" data-reset>重新开始</button><button class="page-button primary" data-next' + (b.items.length === 1 ? " disabled" : "") + ">下一阶段</button></div></div>";
    case "image": return title + '<figure class="block-image"><button data-image aria-label="放大图片：' + e(b.alt) + '">' + imageHTML(b.assetId, b.alt, assets) + "</button><figcaption>" + e(b.caption) + "</figcaption></figure>";
  }
}
export type ReadingMode = "scroll" | "slides";
export interface RenderOptions { mode?: ReadingMode; embedded?: boolean }
export function renderPage(raw: PageDocument, assets: Assets, options: RenderOptions = {}): string {
  const d = parsePage(raw), theme = themes.find(t => t.id === d.theme)!;
  const title = d.title.split(/(?<=[，：。？！])/u).map(part => '<span class="title-phrase">' + e(part) + '</span>').join('<wbr>');
  const variables = Object.entries(theme.colors).map(([key, value]) => "--ds-page-" + key + ":" + value).join(";") + ";--ds-page-font:" + theme.font;
  const sections = d.sections.map(s => '<section data-page-slide tabindex="-1" aria-label="' + e(s.title) + '" id="section-' + s.id + '"><p class="section-eyebrow">' + e(s.eyebrow) + "</p><h2>" + e(s.title) + "</h2>" + (s.intro ? '<p class="section-intro">' + e(s.intro) + "</p>" : "") +
    '<div class="section-body ' + s.layout + '">' + s.blocks.map(b => '<div class="block" data-block="' + b.id + '">' + renderBlock(b, assets) + "</div>").join("") + "</div>" +
    '<div class="sources-inline">' + s.sourceIds.map(ref => '<a href="#source-' + ref + '">来源 · ' + e(d.sources.find(source => source.id === ref)!.label) + "</a>").join("") + "</div></section>").join("");
  const sources = d.sources.length ? '<section data-page-slide tabindex="-1" aria-label="资料与来源" id="sources"><p class="section-eyebrow">资料与来源</p><h2>让每个判断都有来处</h2><ol class="source-list">' + d.sources.map(s => '<li id="source-' + s.id + '"><strong>' + (s.url ? '<a href="' + e(s.url) + '" target="_blank" rel="noopener noreferrer">' + e(s.label) + "</a>" : e(s.label)) + "</strong><p>" + e(s.detail) + "</p></li>").join("") + "</ol></section>" : "";
  const choices = [{ id: "page-cover", title: "封面" }, ...d.sections.map(s => ({ id: "section-" + s.id, title: s.title })), ...(d.sources.length ? [{ id: "sources", title: "资料与来源" }] : [])];
  const readerToolbar = options.embedded ? "" : '<div class="reader-toolbar" role="group" aria-label="阅读方式"><span>阅读方式</span><button class="page-button" data-reading-mode="scroll">滚动阅读</button><button class="page-button" data-reading-mode="slides">翻页演示</button></div>';
  const pagination = '<nav class="page-pagination" aria-label="演示翻页" hidden><button class="page-button" data-page-prev aria-label="上一页">←<span>上一页</span></button><div class="page-position"><span data-page-status role="status" aria-live="polite"></span><select data-page-select aria-label="跳转页面">' + choices.map((choice, i) => '<option value="' + choice.id + '">' + (i + 1) + ' · ' + e(choice.title) + '</option>').join("") + '</select></div><button class="page-button primary" data-page-next aria-label="下一页"><span>下一页</span>→</button><div class="page-presentation-tools"><button class="page-button" data-fullscreen>全屏</button><button class="page-button" data-reading-mode="scroll">滚动阅读</button></div><p class="page-overflow-hint" data-page-hint hidden>本页内容较长，可在页内滚动阅读。</p><p class="page-reader-error" role="alert" data-reader-error hidden></p></nav>';
  return '<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="referrer" content="no-referrer"><meta http-equiv="Content-Security-Policy" content="default-src \'none\'; img-src data:; style-src \'unsafe-inline\'; script-src \'unsafe-inline\'; connect-src \'none\'; base-uri \'none\'; form-action \'none\'"><title>' + e(d.title) + '</title><style>:root{' + variables + "}" + css + '</style></head><body class="theme-' + d.theme + '" data-reading-mode="' + (options.mode === "slides" ? "slides" : "scroll") + '" data-embedded="' + (options.embedded ? "true" : "false") + '">' + readerToolbar + '<div class="page-wrap"><header class="masthead"><span>' + e(d.eyebrow) + "</span><span>" + e(d.audience || "内容专题") + '</span></header><div class="hero" id="page-cover" data-page-slide tabindex="-1" aria-label="封面"><div class="hero-copy"><h1 aria-label="' + e(d.title) + '">' + title + '</h1><p class="subtitle">' + e(d.subtitle) + "</p></div>" +
    (d.hero.assetId ? '<figure class="hero-figure">' + imageHTML(d.hero.assetId, d.hero.caption || d.title, assets, "panorama") + "<figcaption>" + e(d.hero.caption) + "</figcaption></figure>" : "") +
    '</div><nav class="contents" aria-label="内容目录">' + d.sections.map((s, i) => '<a href="#section-' + s.id + '"><b>' + String(i + 1).padStart(2, "0") + "</b>" + e(s.title) + "</a>").join("") +
    '</nav><main>' + sections + sources + '</main><footer><span>' + e(d.title) + '</span><span>蓝喵 · 内容页</span></footer></div>' + pagination + '<dialog aria-label="图片大图"><button class="page-button">关闭图片</button><img alt=""></dialog><script>' + runtime + "</script></body></html>";
}
