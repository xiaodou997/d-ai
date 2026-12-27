import { MAX_DOCUMENT_BYTES, newID, parsePage, type Block, type Section } from "./model";

// Keep content as plain text. Only Markdown headings outside fenced code
// determine sections. Never interpret a file as a page bundle, links or HTML.
function splitBlocks(body: string): Block[] {
  const blocks: Block[] = [];
  do {
    let end = Math.min(body.length, 16_000);
    if (end < body.length) {
      const line = body.lastIndexOf("\n", end - 1);
      if (line > 8_000) end = line + 1;
      const last = body.charCodeAt(end - 1);
      if (last >= 0xd800 && last <= 0xdbff) end--;
    }
    blocks.push({ id: newID(), type: "text", title: "", text: body.slice(0, end) });
    body = body.slice(end);
    if (blocks.length > 30) throw new Error("单个章节过长，请先将成果分为多个章节。");
  } while (body);
  return blocks;
}

export function artifactDocument(title: string, filename: string, raw: string) {
  if (!raw.trim()) throw new Error("成果正文为空，请选择其他文本成果。");
  if (new TextEncoder().encode(raw).length > MAX_DOCUMENT_BYTES) {
    throw new Error("成果过大，请先拆分。未创建截断的内容页。");
  }
  const source = newID();
  const sections: Section[] = [];
  let heading = "";
  let lines: string[] = [];
  let fence = "";
  function flush() {
    if (!heading && !lines.join("\n").trim()) return;
    sections.push({
      id: newID(),
      title: heading || "内容概览",
      intro: "",
      eyebrow: String(sections.length + 1).padStart(2, "0"),
      layout: "stack",
      sourceIds: [source],
      blocks: splitBlocks(lines.join("\n")),
    });
    lines = [];
  }
  for (const line of raw.replace(/\r\n?/g, "\n").split("\n")) {
    const marker = /^ {0,3}(`{3,}|~{3,})/.exec(line)?.[1];
    if (marker) {
      if (!fence) fence = marker;
      else if (marker.startsWith(fence) && line.trim() === marker) fence = "";
    }
    const next = !fence && /^ {0,3}#{1,6}[ \t]+(.{1,240})$/.exec(line)?.[1].trim();
    if (next) {
      flush();
      heading = next;
      lines = [];
    } else lines.push(line);
  }
  flush();
  if (sections.length > 30) throw new Error("章节超过 30 个，请先拆分文本成果。");
  return parsePage({
    format: "dai.content-page",
    version: 1,
    id: newID(),
    kind: "report",
    theme: "report",
    title: title.trim(),
    subtitle: "",
    eyebrow: "我的成果",
    audience: "",
    hero: { assetId: "", caption: "" },
    sections,
    sources: [{ id: source, label: "导入的文本成果", detail: filename || "未命名成果" }],
  });
}
