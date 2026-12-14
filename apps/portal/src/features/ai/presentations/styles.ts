import styles from "./styles.json";
import { clone, parseDocument, type PresentationDocument } from "./document";
export const presentationStyles = styles;
export function applyStyle(d: PresentationDocument, styleId: string): PresentationDocument {
  const style = styles.find(s => s.id === styleId);
  if (!style) throw new Error("风格不存在。");
  const result = clone(d);
  result.theme = {
    ...result.theme, backgroundColor: style.background, fontColor: style.ink,
    themeColors: [style.accent, style.soft, style.muted], fontName: style.font,
    outline: { color: style.muted, width: 1, style: "solid" }
  };
  for (const slide of result.slides) {
    slide.background = { type: "solid", color: style.background };
    for (const el of slide.elements) {
      if (el.lock) continue;
      if (el.type === "text") {
        el.defaultFontName = style.font;
        el.defaultColor = el.textType === "footer" ? style.muted : style.ink;
      }
      if (el.type === "shape") {
        el.fill = el.name === "强调装饰" ? style.accent : style.soft;
      }
    }
  }
  return parseDocument(result);
}
