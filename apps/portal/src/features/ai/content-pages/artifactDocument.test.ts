import { describe, expect, it } from "vitest";
import { artifactDocument } from "./artifactDocument";
import { MAX_DOCUMENT_BYTES } from "./model";
import { renderPage } from "./render";

describe("local content page from a text artifact", () => {
  it("preserves a source, Markdown headings and fenced text without evaluating markup", () => {
    const document = artifactDocument(
      "季度报告",
      "原件.txt",
      "引言\r\n## 进展\r\n第一行\n```\n# 代码标题\n```\n<script>test()</script>\n## 建议\n下一步",
    );
    expect(document.sections.map((s) => s.title)).toEqual(["内容概览", "进展", "建议"]);
    expect(document.sections[1].blocks[0]).toMatchObject({
      type: "text",
      text: "第一行\n```\n# 代码标题\n```\n<script>test()</script>",
    });
    expect(document.sections.every((section) => section.sourceIds[0] === document.sources[0].id)).toBe(true);
    expect(document.sources[0].detail).toBe("原件.txt");
    const html = renderPage(document, {});
    expect(html).not.toContain("<script>test()</script>");
    expect(html).toContain("&lt;script&gt;");
  });

  it("keeps the original past preview length and splits only at character boundaries", () => {
    const body = "字".repeat(15999) + "🌱" + "a".repeat(52000) + "原件末尾";
    const document = artifactDocument("报告", "测试.txt", body);
    const blocks = document.sections[0].blocks;
    expect(blocks.length).toBeGreaterThan(3);
    const parts = blocks.map((block) => (block.type === "text" ? block.text : ""));
    expect(parts.every((part) => part.length <= 16000 && !/[\ud800-\udbff]$/.test(part))).toBe(true);
    expect(parts.join("")).toBe(body);
  });

  it("rejects unsupported size, excess sections and empty input without silently losing content", () => {
    expect(() => artifactDocument("标题", "", " \n\t")).toThrow("为空");
    expect(() => artifactDocument("标题", "", "a".repeat(MAX_DOCUMENT_BYTES + 1))).toThrow("过大");
    expect(() => artifactDocument("标题", "", "## 标题\n正文\n".repeat(31))).toThrow("30 个");
  });
});
