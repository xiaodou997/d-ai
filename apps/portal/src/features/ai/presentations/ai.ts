import { applyTextChanges, plainText, textElements, type PresentationDocument, type TextChange } from "./document";

export function parseRewrite(raw: string, target: { slideId: string; elementId: string }): TextChange[] {
  const value = JSON.parse(raw);
  if (!value || typeof value.text !== "string") throw new Error("模型没有返回有效文字，请重新生成。");
  return [{ ...target, text: value.text }];
}
export function parseOutline(raw: string, d: PresentationDocument): TextChange[] {
  const value = JSON.parse(raw);
  if (!value || !Array.isArray(value.slides) || value.slides.length !== 5 || d.slides.length !== 5) throw new Error("需要完整的五页内容。");
  const changes: TextChange[] = [];
  for (const [i, item] of value.slides.entries()) {
    if (!item || typeof item.title !== "string" || !item.title.trim() || item.title.length > 40 ||
        typeof item.body !== "string" || !item.body.trim() || item.body.length > 260) throw new Error("标题应在 40 字内，正文应在 260 字内。");
    const elements = textElements(d, i), title = elements.find(el => el.textType === "title"), body = elements.find(el => el.textType === "content");
    if (!title || !body) throw new Error("请使用包含标题和正文的五页文稿。");
    changes.push({ slideId: d.slides[i].id, elementId: title.id, text: item.title }, { slideId: d.slides[i].id, elementId: body.id, text: item.body });
  }
  applyTextChanges(d, changes);
  return changes;
}

export function parseImportedAI(raw: string, d: PresentationDocument): TextChange[] {
  if (raw.length > 30000) throw new Error("AI 内容文件不能超过 30,000 字符。");
  const value = JSON.parse(raw);
  if (value?.format === "dai.presentation.outline" && value.version === 1) return parseOutline(raw, d);
  if (value?.format !== "dai.presentation.changes" || value.version !== 1 ||
      !Array.isArray(value.changes) || !value.changes.length || value.changes.length > 20) throw new Error("不支持的 AI 内容或修改建议格式。");
  const changes: TextChange[] = value.changes.map((c: Record<string, unknown>) => {
    if (!c || typeof c.slideId !== "string" || typeof c.elementId !== "string" || typeof c.before !== "string" || typeof c.text !== "string") throw new Error("修改建议缺少目标或原文。");
    const el = d.slides.find(s => s.id === c.slideId)?.elements.find(e => e.id === c.elementId);
    if (!el || el.type !== "text" || plainText(el.content) !== c.before) throw new Error("建议中的原文与当前文稿不一致，请重新生成建议。");
    return { slideId: c.slideId, elementId: c.elementId, text: c.text };
  });
  applyTextChanges(d, changes);
  return changes;
}
