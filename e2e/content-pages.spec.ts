import { test, expect, type Page } from "@playwright/test";
import { readFile } from "node:fs/promises";
// The block-service-workers harness probes navigator.serviceWorker in opaque
// sandbox frames and throws. This app registers no workers. Keep the sandbox.
test.use({ serviceWorkers: "allow" });
async function start(page: Page) {
  await page.goto("/content-page-validation.html");
  await expect(page.getByRole("heading", { name: "宋代，城市如何生长", exact: true })).toBeVisible();
  await expect(page.getByText("已保存到当前浏览器", { exact: true })).toBeVisible();
  await expect(page.frameLocator('iframe[title="内容页实时预览"]').getByRole("heading", { name: "宋代，城市如何生长", exact: true })).toBeVisible();
}
async function jsonDownload(page: Page, button: string) {
  const promise = page.waitForEvent("download");
  await page.getByRole("button", { name: button, exact: true }).click();
  const download = await promise;
  return { download, data: JSON.parse(await readFile((await download.path())!, "utf8")) };
}
async function title(page: Page, value: string) {
  await page.getByRole("button", { name: "标题与资料", exact: true }).click();
  await page.getByLabel("文稿标题", { exact: true }).fill(value);
  await page.getByRole("button", { name: "应用文稿设置", exact: true }).click();
}

test("responsive reader preserves evidence, reveals answers and advances a timeline", async ({ page, isMobile }, info) => {
  const errors: string[] = [];
  page.on("pageerror", e => errors.push(e.message));
  await start(page);
  const reader = page.frameLocator('iframe[title="内容页实时预览"]');
  await expect(reader.locator(".hero-figure img")).toHaveJSProperty("complete", true);
  await reader.getByRole("link", { name: "01 画中有哪些谋生方式？", exact: true }).click();
  expect(await reader.locator("html").evaluate(() => location.href)).toBe("about:srcdoc");
  await expect(reader.getByText("不能直接证明。", { exact: false })).not.toBeVisible();
  await reader.getByText("一幅繁华的城市图，能证明整个社会都富裕吗？", { exact: true }).click();
  await expect(reader.getByText("不能直接证明。", { exact: false })).toBeVisible();
  await expect(reader.locator("[data-steps] .timeline li:visible")).toHaveCount(1);
  await reader.getByRole("button", { name: "下一阶段", exact: true }).click();
  await expect(reader.locator("[data-steps] .timeline li:visible")).toHaveCount(2);
  await reader.getByRole("button", { name: "下一阶段", exact: true }).click();
  await expect(reader.getByRole("button", { name: "下一阶段", exact: true })).toBeDisabled();
  await reader.getByRole("button", { name: "重新开始", exact: true }).click();
  await expect(reader.locator("[data-steps] .timeline li:visible")).toHaveCount(1);
  for (const theme of ["杂志叙事", "清晰报告", "纸上历史"]) {
    await page.getByRole("button", { name: theme, exact: true }).click();
    await expect(reader.getByRole("heading", { name: "宋代，城市如何生长", exact: true })).toBeVisible();
    const overflow = await reader.locator("body").evaluate(el => el.scrollWidth > document.documentElement.clientWidth + 2);
    expect(overflow).toBe(false);
  }
  await page.screenshot({ path: info.outputPath(isMobile ? "reader-mobile.png" : "reader-desktop.png"), fullPage: true });
  expect(errors).toEqual([]);
});

test("edits, structural undo, immutable versions and dialogue proposals survive reload", async ({ page, isMobile }, info) => {
  test.skip(isMobile, "Editing workflow runs on desktop; reader checked separately.");
  await page.setViewportSize({ width: 1600, height: 1100 });
  await start(page);
  const original = (await jsonDownload(page, "工程备份")).data;
  await page.getByRole("button", { name: "编辑内容", exact: true }).click();
  await page.getByLabel("正文 1", { exact: true }).fill("先观察画面，再核对材料。保留这段人工修改。");
  await page.getByRole("navigation", { name: "章节列表" }).getByRole("button", { name: /经济重心南移/ }).click();
  await expect(page.getByRole("alert")).toContainText("未应用");
  await page.getByRole("button", { name: "应用内容修改", exact: true }).click();
  await expect(page.frameLocator('iframe[title="内容页实时预览"]').getByText("先观察画面，再核对材料。保留这段人工修改。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "复制章节", exact: true }).click();
  await expect(page.getByText("教学讲解 / 6 个章节", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "撤销修改", exact: true }).click();
  await expect(page.getByText("教学讲解 / 5 个章节", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "版本", exact: true }).click();
  await page.getByLabel("版本名称", { exact: true }).fill("课堂初版");
  await page.getByRole("button", { name: "保存版本", exact: true }).click();
  await expect(page.getByText("命名版本已保存在当前浏览器。")).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: /关闭/ }).click();
  await title(page, "宋代城市生活 · 修改稿");
  await expect(page.getByText("已保存到当前浏览器", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { name: "宋代城市生活 · 修改稿", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "版本", exact: true }).click();
  await page.getByRole("button", { name: "恢复此版本", exact: true }).click();
  await expect(page.getByRole("heading", { name: "宋代，城市如何生长", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "对话修改", exact: true }).click();
  const context = (await jsonDownload(page, "导出对话上下文")).data.document;
  const proposal = { format: "dai.content-page.proposal", documentId: context.id, baseDocument: context, summary: "补充观察方法", changes: [{ sectionId: context.sections[0].id, blockId: context.sections[0].blocks[0].id, replacement: { ...context.sections[0].blocks[0], text: "把图像观察与文字证据相互核对。" } }] };
  await page.getByLabel("对话修改建议").fill(JSON.stringify(proposal));
  await page.getByRole("button", { name: "检查并预览建议", exact: true }).click();
  await expect(page.frameLocator('iframe[title="修改建议预览"]').getByText("把图像观察与文字证据相互核对。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "应用修改建议", exact: true }).click();
  await page.getByRole("button", { name: "撤销修改", exact: true }).click();
  const saved = await jsonDownload(page, "工程备份");
  expect(saved.data.document.sections[0].blocks[0].text).toContain("保留这段人工修改");
  expect(saved.data.document.sections.slice(1)).toEqual(original.document.sections.slice(1));
  await saved.download.saveAs(info.outputPath("lesson.content-page.json"));
  await page.getByRole("button", { name: "编辑内容", exact: true }).click();
  await page.screenshot({ path: info.outputPath("editor.png"), fullPage: true });
});

test("HTML works offline and imported files never overwrite the original draft", async ({ page, isMobile }, info) => {
  test.skip(isMobile, "Portable file roundtrip");
  const calls: string[] = [];
  page.on("request", request => { if (/^\/(api|runtime)\//.test(new URL(request.url()).pathname)) calls.push(request.url()); });
  await start(page);
  const bundle = await jsonDownload(page, "工程备份");
  const promise = page.waitForEvent("download");
  await page.getByRole("button", { name: "下载 HTML", exact: true }).click();
  const html = await promise; await html.saveAs(info.outputPath("lesson.html"));
  const markup = await readFile((await html.path())!, "utf8");
  expect(markup).toContain("data:image/jpeg;base64,");
  expect(markup).not.toContain("127.0.0.1");
  await page.getByRole("button", { name: "我的内容页", exact: true }).click();
  await page.getByLabel("导入内容工程", { exact: true }).setInputFiles({ name: "copy.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(bundle.data)) });
  await expect(page.getByText("已导入为独立副本，原有文稿保持不变。")).toBeVisible();
  const copied = (await jsonDownload(page, "工程备份")).data;
  expect(copied.document.id).not.toBe(bundle.data.document.id);
  expect(copied.document.hero.assetId).not.toBe(bundle.data.document.hero.assetId);
  await page.goto("file://" + info.outputPath("lesson.html"));
  await expect(page.getByRole("heading", { name: "宋代，城市如何生长", exact: true })).toBeVisible();
  await expect(page.locator(".hero-figure img")).toHaveJSProperty("naturalWidth", 3200);
  await page.getByRole("button", { name: "下一阶段", exact: true }).click();
  await expect(page.locator(".timeline li:visible")).toHaveCount(2);
  expect(calls).toEqual([]);
});

test("competing windows keep recoverable edits and expose a save conflict", async ({ page, context, isMobile }) => {
  test.skip(isMobile, "Concurrent desktop writers");
  await start(page);
  const second = await context.newPage();
  await start(second);
  await title(page, "窗口一已保存");
  await expect(page.getByText("已保存到当前浏览器", { exact: true })).toBeVisible();
  await title(second, "窗口二未覆盖");
  await expect(second.getByText("存在保存冲突", { exact: true })).toBeVisible();
  expect((await jsonDownload(second, "工程备份")).data.document.title).toBe("窗口二未覆盖");
  await second.getByRole("button", { name: "载入已保存版本", exact: true }).click();
  await expect(second.getByRole("heading", { name: "窗口一已保存", exact: true })).toBeVisible();
  await second.close();
});

test("table validation preserves input and a restored version recovers its image", async ({ page, isMobile }) => {
  test.skip(isMobile, "Desktop content authoring and image version recovery");
  await page.setViewportSize({ width: 1600, height: 1100 });
  await start(page);
  await page.getByRole("button", { name: "编辑内容", exact: true }).click();
  await page.getByRole("navigation", { name: "章节列表" }).getByRole("button", { name: /繁荣背后的生产与交换/ }).click();
  await page.getByLabel("表格数据 1", { exact: true }).fill("只有一列");
  await page.getByRole("button", { name: "应用内容修改", exact: true }).click();
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(page.getByLabel("表格数据 1", { exact: true })).toHaveValue("只有一列");
  await page.getByLabel("表格数据 1", { exact: true }).fill("农业\t稻麦复种\t支持生产与交换");
  await page.getByRole("button", { name: "应用内容修改", exact: true }).click();
  await expect(page.frameLocator('iframe[title="内容页实时预览"]').getByRole("cell", { name: "支持生产与交换", exact: true })).toBeVisible();
  const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Wl2TgAAAABJRU5ErkJggg==";
  await page.getByLabel("上传内容图片", { exact: true }).setInputFiles({ name: "classroom.png", mimeType: "image/png", buffer: Buffer.from(pixel, "base64") });
  await expect(page.getByText("图片已加入本机素材，可在图片内容块或首图中选择。")).toBeVisible();
  await page.getByRole("button", { name: "标题与资料", exact: true }).click();
  await page.getByLabel("文稿首图", { exact: true }).selectOption({ label: "classroom.png" });
  await page.getByRole("button", { name: "应用文稿设置", exact: true }).click();
  await page.getByRole("button", { name: "版本", exact: true }).click();
  await page.getByLabel("版本名称", { exact: true }).fill("保留配图");
  await page.getByRole("button", { name: "保存版本", exact: true }).click();
  await expect(page.getByText("命名版本已保存在当前浏览器。")).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "关闭", exact: true }).click();
  await page.getByRole("button", { name: "标题与资料", exact: true }).click();
  await page.getByLabel("文稿首图", { exact: true }).selectOption("");
  await page.getByRole("button", { name: "应用文稿设置", exact: true }).click();
  await expect(page.getByText("已保存到当前浏览器", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { name: "宋代，城市如何生长", exact: true })).toBeVisible();
  await expect(page.frameLocator('iframe[title="内容页实时预览"]').locator(".hero-figure")).toHaveCount(0);
  await page.getByRole("button", { name: "版本", exact: true }).click();
  await page.getByRole("button", { name: "恢复此版本", exact: true }).click();
  const bundle = (await jsonDownload(page, "工程备份")).data;
  expect(bundle.assets).toHaveLength(1);
  expect(bundle.assets[0].name).toBe("classroom.png");
  expect(bundle.assets[0].data).toBe("data:image/png;base64," + pixel);
});

test("manual drafts retain supplied text and reopen the selected library entry", async ({ page, isMobile }) => {
  test.skip(isMobile, "Desktop library workflow");
  await start(page);
  await page.getByRole("button", { name: "新建", exact: true }).click();
  await page.getByLabel("新文稿标题", { exact: true }).fill("我的历史学习笔记");
  await page.getByLabel("已有文字资料", { exact: true }).fill("材料一：用户提供的原文。\n材料二：还需要核对的资料。");
  await page.getByRole("button", { name: "建立草稿", exact: true }).click();
  await expect(page.getByRole("heading", { name: "我的历史学习笔记", exact: true })).toBeVisible();
  await expect(page.frameLocator('iframe[title="内容页实时预览"]').getByText("材料一：用户提供的原文。", { exact: false })).toBeVisible();
  await page.getByRole("button", { name: "我的内容页", exact: true }).click();
  await page.getByRole("button", { name: /专题介绍 把散落的资料/ }).click();
  await expect(page.getByRole("heading", { name: "把散落的资料，整理成一份可读的专题", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "我的内容页", exact: true }).click();
  await page.getByRole("button", { name: /图文报告 项目复盘/ }).click();
  await expect(page.getByRole("heading", { name: "项目复盘：进展、问题与下一步", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "我的内容页", exact: true }).click();
  await page.getByRole("button", { name: /我的历史学习笔记 教学讲解/ }).click();
  await expect(page.getByRole("heading", { name: "我的历史学习笔记", exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { name: "我的历史学习笔记", exact: true })).toBeVisible();
});
