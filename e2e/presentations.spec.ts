import { test, expect, type Page } from "@playwright/test";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
const path = "/customer/workbench/presentations/validation";
async function setup(page: Page) {
  let calls = 0;
  await page.route("**/*", async route => {
    const p = new URL(route.request().url()).pathname;
    if (!p.startsWith("/api/") && !p.startsWith("/runtime/")) return route.continue();
    let data: unknown = { items: [], total: 0, unreadCount: 0 };
    if (p === "/api/auth/login" || p === "/api/auth/refresh") data = { accessToken: "presentation-test", expiresIn: 900, refreshExpiresIn: 604800 };
    if (p === "/api/auth/me") data = { sub: "ppt-test-user", username: "演示验证", userType: 4, tenantId: "ppt-test-tenant", tenantName: "验证空间", mfaEnabled: false };
    if (p.endsWith("/portal-brand")) data = { siteName: "蓝喵", faviconPath: "" };
    if (p.endsWith("/chat/models")) data = { items: [{ model_code: "test-model", group_id: "test-group", status: "active", supports_stream: true, capability_type: "chat", available_api_formats: ["openai_chat"], default_api_format: "openai_chat" }] };
    if (p.endsWith("/chat/sessions") && route.request().method() === "POST") data = { id: "test-session", title: "验证", model_code: "test-model", group_id: "test-group", status: "active", created_at: 0, updated_at: 0 };
    if (p.endsWith("/messages:stream")) {
      calls++;
      const content = JSON.stringify({ text: "AI 改写后的标题" });
      return route.fulfill({ contentType: "text/event-stream", body: "data: " + JSON.stringify({ choices: [{ delta: { content } }] }) + "\n\ndata: [DONE]\n\n" });
    }
    return route.fulfill({ contentType: "application/json", body: JSON.stringify(data) });
  });
  await page.goto("/login?redirect=" + encodeURIComponent(path));
  await page.locator('input[name="username"]').fill("ppt-test");
  await page.locator('input[name="password"]').fill("Presentation-Test-47");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(path + "$"));
  await expect(page.getByRole("button", { name: "导出 PPTX", exact: true })).toBeEnabled({ timeout: 30000 });
  return { calls: () => calls };
}
test("editable sample, style preview, undo, local restore and native PPTX export", async ({ page, isMobile }, info) => {
  test.skip(isMobile, "Desktop editor verification");
  const errors: string[] = []; page.on("pageerror", e => errors.push(e.message));
  await page.setViewportSize({ width: 1600, height: 1000 });
  await setup(page);
  const editor = page.frameLocator('iframe[title="幻灯片编辑器"]');
  // The upstream responsive toolbar hides its left group at narrow widths.
  await expect(editor.locator(".canvas-tool svg:visible").first()).toBeVisible();
  const text = page.getByLabel("元素文字");
  const original = await text.inputValue();
  await text.fill("首轮验证标题");
  await page.getByRole("button", { name: "更新文字", exact: true }).click();
  await expect(text).toHaveValue("首轮验证标题");
  await page.getByRole("button", { name: "撤销", exact: true }).click();
  await expect(text).toHaveValue(original);
  await page.getByRole("button", { name: "重做", exact: true }).click();
  await expect(text).toHaveValue("首轮验证标题");
  await page.getByLabel("选择风格").selectOption("warm");
  await page.getByRole("button", { name: "预览风格", exact: true }).click();
  await expect(page.getByRole("button", { name: "导出 PPTX", exact: true })).toBeDisabled();
  await page.getByRole("button", { name: "取消预览", exact: true }).click();
  await page.getByRole("button", { name: "预览风格", exact: true }).click();
  await page.getByRole("button", { name: "保留此风格", exact: true }).click();
  await expect(page.getByText("已保存到当前浏览器", { exact: true })).toBeVisible();
  await page.reload();
  await expect(text).toHaveValue("首轮验证标题", { timeout: 30000 });
  const projectDownload = page.waitForEvent("download");
  await page.getByRole("button", { name: "下载工程", exact: true }).click();
  const project = await projectDownload;
  await project.saveAs(info.outputPath("five-slides.dai-presentation.json"));
  const data = JSON.parse(await readFile((await project.path())!, "utf8"));
  expect(data.slides).toHaveLength(5);
  expect(data.theme.themeColors[0]).toBe("#A05A3A");
  const pptDownload = page.waitForEvent("download");
  await page.getByRole("button", { name: "导出 PPTX", exact: true }).click();
  const ppt = await pptDownload;
  expect(ppt.suggestedFilename()).toMatch(/\.pptx$/);
  await ppt.saveAs(info.outputPath("five-slides.pptx"));
  await page.screenshot({ path: info.outputPath("presentation-editor.png"), fullPage: true });
  expect(errors).toEqual([]);
});
test("AI suggestion applies only on confirmation and can be undone", async ({ page, isMobile }) => {
  test.skip(isMobile, "Desktop editor verification");
  const mock = await setup(page), text = page.getByLabel("元素文字"), original = await text.inputValue();
  await page.getByText("连接项目 AI（可选）", { exact: true }).click();
  await page.getByRole("button", { name: "AI 改写选中文字", exact: true }).click();
  await expect(page.getByRole("button", { name: "应用 AI 修改", exact: true })).toBeVisible();
  await expect(text).toHaveValue(original);
  await page.getByRole("button", { name: "应用 AI 修改", exact: true }).click();
  await expect(text).toHaveValue("AI 改写后的标题");
  await page.getByRole("button", { name: "撤销", exact: true }).click();
  await expect(text).toHaveValue(original);
  expect(mock.calls()).toBe(1);
});
test("stale AI proposals cannot overwrite newer manual edits", async ({ page, isMobile }) => {
  test.skip(isMobile, "Desktop editor verification");
  const mock = await setup(page), text = page.getByLabel("元素文字");
  await page.getByText("连接项目 AI（可选）", { exact: true }).click();
  await page.getByRole("button", { name: "AI 改写选中文字", exact: true }).click();
  await expect(page.getByRole("button", { name: "应用 AI 修改", exact: true })).toBeVisible();
  await text.fill("用户的新内容");
  await page.getByRole("button", { name: "更新文字", exact: true }).click();
  await page.getByRole("button", { name: "应用 AI 修改", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("文稿已变化");
  await expect(text).toHaveValue("用户的新内容");
  expect(mock.calls()).toBe(1);
});

test("local validation imports actual Codex content without backend requests", async ({ page, isMobile }, info) => {
  test.skip(isMobile, "Desktop editor verification");
  await page.setViewportSize({ width: 1600, height: 1000 });
  const requests: string[] = [], errors: string[] = [];
  page.on("request", req => { if (/\/(api|runtime)\//.test(new URL(req.url()).pathname)) requests.push(req.url()); });
  page.on("pageerror", e => errors.push(e.message));
  await page.goto("/presentation-validation.html?sample=legacy");
  await expect(page.getByRole("button", { name: "导出 PPTX", exact: true })).toBeEnabled({ timeout: 30000 });
  await expect(page.getByLabel("元素文字")).toHaveValue("让想法，更快成为演示文稿");
  const input = page.getByLabel("导入 AI 内容或修改建议");
  await input.setInputFiles(resolve("docs/fixtures/presentations/codex-outline.json"));
  await page.getByRole("button", { name: "应用 AI 修改", exact: true }).click();
  await expect(page.getByLabel("元素文字")).toHaveValue("让想法，更快成为演示文稿");
  await input.setInputFiles(resolve("docs/fixtures/presentations/codex-changes.json"));
  await page.getByRole("button", { name: "应用 AI 修改", exact: true }).click();
  await expect(page.getByLabel("元素文字")).toHaveValue("从一个想法，到一份好演示");
  await page.getByRole("button", { name: "撤销", exact: true }).click();
  await expect(page.getByLabel("元素文字")).toHaveValue("让想法，更快成为演示文稿");
  await page.getByRole("button", { name: "重做", exact: true }).click();
  await expect(page.getByLabel("元素文字")).toHaveValue("从一个想法，到一份好演示");
  const projectPromise = page.waitForEvent("download");
  await page.getByRole("button", { name: "下载工程", exact: true }).click();
  const project = await projectPromise;
  await project.saveAs(info.outputPath("codex-five-slides.dai-presentation.json"));
  const pptPromise = page.waitForEvent("download");
  await page.getByRole("button", { name: "导出 PPTX", exact: true }).click();
  await (await pptPromise).saveAs(info.outputPath("codex-five-slides.pptx"));
  await page.screenshot({ path: info.outputPath("codex-presentation-preview.png"), fullPage: true });
  expect(requests).toEqual([]); expect(errors).toEqual([]);
});

test("another window cannot silently replace an already saved draft", async ({ page, context, isMobile }) => {
  test.skip(isMobile, "Desktop editor verification");
  await setup(page);
  // Both windows start from one persisted revision. Wait for the editor reply
  // before reading save status, which may still describe the preceding revision.
  await page.getByLabel("元素文字").fill("两个窗口共同的已保存版本");
  await page.getByRole("button", { name: "更新文字", exact: true }).click();
  await expect(page.getByRole("button", { name: "更新文字", exact: true })).toBeEnabled();
  await expect(page.getByText("已保存到当前浏览器", { exact: true })).toBeVisible();
  const other = await context.newPage(); await setup(other);
  await expect(other.getByLabel("元素文字")).toHaveValue("两个窗口共同的已保存版本");
  await page.getByLabel("元素文字").fill("窗口一的新版本");
  await page.getByRole("button", { name: "更新文字", exact: true }).click();
  await expect(page.getByRole("button", { name: "更新文字", exact: true })).toBeEnabled();
  await expect(page.getByText("已保存到当前浏览器", { exact: true })).toBeVisible();
  await other.getByLabel("元素文字").fill("窗口二的未同步修改");
  await other.getByRole("button", { name: "更新文字", exact: true }).click();
  await expect(other.getByRole("alert")).toContainText("另一个窗口");
  await expect(other.getByLabel("元素文字")).toHaveValue("窗口二的未同步修改");
  await page.reload();
  await expect(page.getByLabel("元素文字")).toHaveValue("窗口一的新版本");
  await other.close();
});
