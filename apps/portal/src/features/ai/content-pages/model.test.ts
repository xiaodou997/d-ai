import { describe, expect, it } from "vitest";
import { applyProposal, clone, parseAsset, parseBundle, parsePage } from "./model";
import { renderPage } from "./render";
import runtime from "./page-runtime.js?raw";
import { copyBundle } from "./storage";
import { samples } from "./samples";

const pixel = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Wl2TgAAAABJRU5ErkJggg==";
const asset = { id: "river-scroll", name: "Test image", data: pixel };
describe("content page contract and portable rendering", () => {
  it("accepts all three authored content types without presentation limits", () => {
    expect(samples.map(s => parsePage(s).kind)).toEqual(["lesson", "feature", "report"]);
    const page = clone(samples[0]); page.sections[0].intro = "一段较长但需要保留的背景说明。".repeat(100);
    expect(parsePage(page).sections[0].intro).toBe(page.sections[0].intro);
  });
  it("rejects duplicate targets, broken references and malformed tables", () => {
    const page = clone(samples[0]);
    page.sections[1].id = page.sections[0].id; expect(() => parsePage(page)).toThrow("标识重复");
    const ref = clone(samples[0]); ref.sections[0].sourceIds.push("missing"); expect(() => parsePage(ref)).toThrow("不存在的来源");
    const table = clone(samples[0]); const block = table.sections[1].blocks[0];
    if (block.type === "table") block.rows[0].pop();
    expect(() => parsePage(table)).toThrow();
  });
  it("rejects executable source URLs and non-image asset payloads", () => {
    const page = clone(samples[0]); page.sources[0].url = "javascript:alert(1)"; expect(() => parsePage(page)).toThrow("HTTP");
    expect(() => parseAsset({ ...asset, data: "data:image/png;base64," + btoa("<svg onload='alert(1)'></svg>") })).toThrow();
    expect(() => parseAsset({ ...asset, data: "https://example.test/image.png" })).toThrow();
    expect(parseAsset(asset)).toEqual(asset);
  });
  it("escapes untrusted prose while keeping controls and network isolation", () => {
    const page = clone(samples[0]); page.title = '</title><script>alert("injected")</script>';
    const html = renderPage(page, { [asset.id]: asset });
    expect(html).not.toContain('<script>alert("injected")');
    expect(html).toContain("&lt;script&gt;");
    expect(html).toContain("connect-src 'none'");
    expect(html).toContain("data-next");
    expect(html).toContain('id="section-' + page.sections[0].id + '"');
    expect(html.match(/<script>/g)).toHaveLength(1);
    // Compile only the checked-in reader script; do not execute page content.
    expect(() => new Function(runtime)).not.toThrow();
  });
  it("copies portable projects with independent asset references", () => {
    const bundle = parseBundle({ format: "dai.content-page.bundle", version: 1, document: samples[0], assets: [asset] });
    const imported = copyBundle(bundle);
    expect(imported.document.id).not.toBe(bundle.document.id);
    expect(imported.document.hero.assetId).toBe(imported.assets[0].id);
    expect(imported.assets[0].id).not.toBe(asset.id);
    expect(imported.assets[0].data).toBe(asset.data);
    expect(bundle.document.hero.assetId).toBe(asset.id);
    expect(() => parseBundle({ ...bundle, assets: [] })).toThrow("缺少");
  });
  it("applies a targeted candidate atomically and rejects stale edits", () => {
    const current = clone(samples[0]), original = current.sections[0].blocks[0];
    const replacement = { ...original, title: "观察与证据" };
    const proposal = { format: "dai.content-page.proposal", documentId: current.id, baseDocument: current, summary: "修改小标题", changes: [{ sectionId: current.sections[0].id, blockId: original.id, replacement }] };
    const next = applyProposal(current, proposal);
    expect(next.sections[0].blocks[0].title).toBe("观察与证据");
    expect(next.sections.slice(1)).toEqual(current.sections.slice(1));
    expect(current.sections[0].blocks[0]).toEqual(original);
    expect(() => applyProposal(next, proposal)).toThrow("已经修改");
    const invalid = clone(proposal); invalid.changes.push({ ...invalid.changes[0], blockId: "missing" });
    expect(() => applyProposal(current, invalid)).toThrow();
    expect(current.sections[0].blocks[0].title).toBe(original.title);
  });
});
