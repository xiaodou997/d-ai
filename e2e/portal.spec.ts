import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page, type Request, type Route } from "@playwright/test";
import type { OverviewSnapshot } from "../apps/portal/src/api/types/overview";

type PortalRole = {
  userType: 1 | 2 | 3 | 4;
  username: string;
  theme: "admin" | "tenant" | "customer";
  defaultPath: string;
};

type MockState = {
  activeRole: PortalRole;
  expireNextUserInfo: boolean;
  permissionUserType?: PortalRole["userType"];
  revoked: boolean;
  refreshCount: number;
  logoutCount: number;
  requests: Array<{ method: string; path: string; body: unknown }>;
  registration?: unknown;
  balanceUsd: number;
  topupOrderCreated: boolean;
  topupPollCount: number;
  subscriptionPurchased: boolean;
  apiKeyCreated: boolean;
  tenantUserCreated: boolean;
  chatSessionCreated: boolean;
  chatMessageSent: boolean;
  imageTaskCreated: boolean;
  failedPaths?: string[];
  settlementBlocked?: boolean;
  lowBalanceUserCount?: number;
  adminRefunded: boolean;
};

const roles: PortalRole[] = [
  { userType: 1, username: "e2e-super-admin", theme: "admin", defaultPath: "/admin/dashboard" },
  { userType: 2, username: "e2e-platform-admin", theme: "admin", defaultPath: "/admin/dashboard" },
  { userType: 3, username: "e2e-tenant", theme: "tenant", defaultPath: "/tenant/overview/business" },
  { userType: 4, username: "e2e-customer", theme: "customer", defaultPath: "/customer/workbench" }
];

const liveCredentials: Record<string, { username: string; password: string }> = {
  admin: {
    username: process.env.DAI_E2E_ADMIN_USERNAME?.trim() || "dai_admin",
    password: process.env.DAI_E2E_ADMIN_PASSWORD || "DaiAdmin123!"
  },
  platformAdmin: {
    username: process.env.DAI_E2E_PLATFORM_ADMIN_USERNAME?.trim() || "dai_platform_admin",
    password: process.env.DAI_E2E_PLATFORM_ADMIN_PASSWORD || "DaiAdmin123!"
  },
  tenant: {
    username: process.env.DAI_E2E_TENANT_USERNAME?.trim() || "dai_tenant",
    password: process.env.DAI_E2E_TENANT_PASSWORD || "DaiAdmin123!"
  },
  customer: {
    username: process.env.DAI_E2E_CUSTOMER_USERNAME?.trim() || "u_dai_user",
    password: process.env.DAI_E2E_CUSTOMER_PASSWORD || "DaiAdmin123!"
  }
};

const useMockApi = process.env.DAI_E2E_MOCK !== "0";

function credentialsFor(role: PortalRole) {
  if (!useMockApi) {
    const key = role.userType === 1 ? "admin" : role.userType === 2 ? "platformAdmin" : role.theme;
    return liveCredentials[key];
  }
  return { username: role.username, password: "Correct-Horse-47" };
}

function watchBrowserErrors(page: Page) {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
  page.on("console", (message) => {
    if (message.type() === "error" || /Failed to resolve (component|directive)/.test(message.text())) {
      errors.push(`console: ${message.text()}`);
    }
  });
  return errors;
}

async function expectNoAccessibilityViolations(page: Page) {
  const results = await new AxeBuilder({ page }).analyze();
  const violations = results.violations.flatMap((item) =>
    item.nodes.map((node) => `${item.id} ${node.target.join(" ")}: ${item.help}`)
  );
  expect(violations, violations.join("\n")).toEqual([]);
}

async function fulfillJson(route: Route, payload: unknown, status = 200) {
  await route.fulfill({
    status,
    contentType: "application/json",
    body: JSON.stringify(payload)
  });
}

async function installMockApi(page: Page, role: PortalRole, options: Partial<MockState> = {}) {
  const state: MockState = {
    activeRole: role,
    expireNextUserInfo: false,
    revoked: false,
    refreshCount: 0,
    logoutCount: 0,
    requests: [],
    balanceUsd: 10,
    topupOrderCreated: false,
    topupPollCount: 0,
    subscriptionPurchased: false,
    apiKeyCreated: false,
    tenantUserCreated: false,
    chatSessionCreated: false,
    chatMessageSent: false,
    imageTaskCreated: false,
    adminRefunded: false,
    ...options
  };

  if (!useMockApi) return state;

  await page.route("**/*", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (!url.pathname.startsWith("/api/") && !url.pathname.startsWith("/runtime/")) {
      await route.continue();
      return;
    }

    const body = readPostData(request);
    state.requests.push({ method: request.method(), path: url.pathname, body });

    if (state.failedPaths?.includes(url.pathname)) {
      await fulfillJson(route, { message: "temporarily unavailable" }, 503);
      return;
    }

    if (url.pathname === "/api/auth/login" && request.method() === "POST") {
      const username = typeof body === "object" && body !== null && "username" in body
        ? String((body as { username?: unknown }).username)
        : "";
      const matched = roles.find((item) => item.username === username);
      if (matched) state.activeRole = matched;
      await fulfillJson(route, { accessToken: `e2e-access-${state.activeRole.userType}`, expiresIn: 900, refreshExpiresIn: 604800 });
      return;
    }

    if (url.pathname === "/api/auth/me" && request.method() === "GET") {
      if (state.expireNextUserInfo) {
        state.expireNextUserInfo = false;
        await fulfillJson(route, { status: 401, title: "Unauthorized", detail: "session expired" }, 401);
        return;
      }
      const userType = state.permissionUserType ?? state.activeRole.userType;
      await fulfillJson(route, userInfoFor(userType, state.activeRole.username));
      return;
    }

    if (url.pathname === "/api/auth/refresh" && request.method() === "POST") {
      state.refreshCount += 1;
      if (state.revoked) {
        await fulfillJson(route, { status: 401, title: "Unauthorized", detail: "session revoked" }, 401);
        return;
      }
      await fulfillJson(route, { accessToken: `e2e-refreshed-${state.refreshCount}`, expiresIn: 900, refreshExpiresIn: 604800 });
      return;
    }

    if (url.pathname === "/api/auth/logout" && request.method() === "POST") {
      state.logoutCount += 1;
      state.revoked = true;
      await fulfillJson(route, { success: true });
      return;
    }

    if (url.pathname === "/api/v1/account/balance" && request.method() === "GET") {
      await fulfillJson(route, balanceFixture(state));
      return;
    }

    if (url.pathname === "/api/v1/payments/topup-config" && request.method() === "GET") {
      await fulfillJson(route, topupConfigFixture());
      return;
    }

    if (url.pathname === "/api/v1/payments/topup-orders" && request.method() === "POST") {
      state.topupOrderCreated = true;
      await fulfillJson(route, topupOrderCreatedFixture());
      return;
    }

    if (url.pathname.startsWith("/api/v1/payments/topup-orders/") && request.method() === "GET") {
      state.topupPollCount += 1;
      state.balanceUsd = 15;
      await fulfillJson(route, state.topupPollCount === 1 ? topupOrderCreatedFixture() : topupOrderStatusFixture());
      return;
    }

    if (url.pathname === "/api/v1/admin/recharge-orders" && request.method() === "GET") {
      await fulfillJson(route, { items: [adminRechargeOrderFixture(state)], total: 1, page: 1, size: 20 });
      return;
    }

    if (url.pathname === "/api/v1/admin/recharge-orders/e2e-refund-order" && request.method() === "GET") {
      await fulfillJson(route, adminRechargeOrderFixture(state));
      return;
    }

    if (url.pathname === "/api/v1/admin/recharge-orders/e2e-refund-order/refund-reversal" && request.method() === "POST") {
      state.adminRefunded = true;
      await fulfillJson(route, adminRechargeOrderFixture(state));
      return;
    }

    if (url.pathname === "/api/v1/users" && request.method() === "GET") {
      await fulfillJson(route, { items: [tenantUserFixture(state)], total: 1, page: 1, size: 20 });
      return;
    }

    if (url.pathname === "/api/v1/users" && request.method() === "POST") {
      state.tenantUserCreated = true;
      await fulfillJson(route, {
        userId: "e2e-new-user",
        tenantId: "e2e-tenant",
        username: "created-user",
        activationToken: "e2e-activation-token",
        activationExpiresIn: 86_400
      });
      return;
    }

    if (url.pathname === "/api/v1/user-api-keys" && request.method() === "GET") {
      await fulfillJson(route, { items: state.apiKeyCreated ? [apiKeyFixture()] : [], total: state.apiKeyCreated ? 1 : 0 });
      return;
    }

    if (url.pathname === "/api/v1/users/me/groups" && request.method() === "GET") {
      await fulfillJson(route, { items: [apiKeyGroupFixture()], total: 1 });
      return;
    }

    if (url.pathname === "/api/v1/users/me/api-keys" && request.method() === "POST") {
      state.apiKeyCreated = true;
      await fulfillJson(route, { plaintext_key: "dai-e2e-plaintext-key", key: apiKeyFixture() });
      return;
    }

    if (url.pathname === "/api/v1/users/me/subscription-plans" && request.method() === "GET") {
      await fulfillJson(route, { items: [subscriptionPlanFixture()], total: 1, page: 1, size: 100 });
      return;
    }

    if (url.pathname === "/api/v1/users/me/subscriptions/current" && request.method() === "GET") {
      await fulfillJson(route, state.subscriptionPurchased ? subscriptionFixture() : null);
      return;
    }

    if (url.pathname === "/api/v1/users/me/subscriptions" && request.method() === "GET") {
      await fulfillJson(route, { items: state.subscriptionPurchased ? [subscriptionFixture()] : [], total: state.subscriptionPurchased ? 1 : 0, page: 1, size: 50 });
      return;
    }

    if (url.pathname === "/api/v1/users/me/subscription-orders" && request.method() === "GET") {
      await fulfillJson(route, { items: state.subscriptionPurchased ? [subscriptionOrderFixture()] : [], total: state.subscriptionPurchased ? 1 : 0, page: 1, size: 50 });
      return;
    }

    if (url.pathname === "/api/v1/users/me/subscription-orders" && request.method() === "POST") {
      state.subscriptionPurchased = true;
      state.balanceUsd = 13;
      await fulfillJson(route, { processing: false, order: subscriptionOrderFixture(), subscription: subscriptionFixture() }, 201);
      return;
    }

    if (url.pathname === "/api/v1/users/me/workspace/chat/models" && request.method() === "GET") {
      await fulfillJson(route, { items: [chatModelFixture()], total: 1 });
      return;
    }

    if (url.pathname === "/api/v1/users/me/workspace/chat/sessions" && request.method() === "GET") {
      await fulfillJson(route, { items: state.chatSessionCreated ? [chatSessionFixture()] : [], total: state.chatSessionCreated ? 1 : 0 });
      return;
    }

    if (url.pathname === "/api/v1/users/me/workspace/chat/sessions" && request.method() === "POST") {
      state.chatSessionCreated = true;
      await fulfillJson(route, chatSessionFixture(), 201);
      return;
    }

    if (url.pathname === "/api/auth/password-policy") {
      await fulfillJson(route, {
        minLength: 12,
        maxBytes: 72,
        requiredCharacterClasses: 3,
        description: "至少 12 个字符，至少包含三类字符"
      });
      return;
    }

    if (url.pathname === "/api/v1/public/invitations/ABCD2345" && request.method() === "GET") {
      await fulfillJson(route, invitationFixture());
      return;
    }

    if (url.pathname === "/api/v1/public/invitations/ABCD2345/registrations" && request.method() === "POST") {
      state.registration = body;
      await fulfillJson(route, { success: true, userId: "e2e-registered", message: "registered" });
      return;
    }

    if (url.pathname.includes("messages:stream")) {
      state.chatMessageSent = true;
      await route.fulfill({
        status: 200,
        contentType: "text/event-stream",
        body: "event: delta\ndata: {\"delta\":\"E2E 回复已生成\"}\n\nevent: done\ndata: [DONE]\n\n"
      });
      return;
    }

    await fulfillJson(route, fixtureFor(url.pathname, request.method(), state));
  });

  return state;
}

async function loginAs(page: Page, role: PortalRole, redirect = "/overview", options: Partial<MockState> = {}) {
  const state = await installMockApi(page, role, options);
  const credentials = credentialsFor(role);
  await page.goto(`/login?redirect=${encodeURIComponent(redirect)}`);
  await page.locator('input[name="username"]').fill(credentials.username);
  await page.locator('input[name="password"]').fill(credentials.password);
  await page.getByRole("button", { name: "登录" }).click();
  // A redirect parameter also ends in the destination name. Wait for
  // navigation itself before tests can replace the page or simulate reload.
  await page.waitForURL(url => url.pathname !== "/login");
  return state;
}

for (const { role, path, prefix } of [
  { role: roles[0], path: "/admin/ai/upstreams/pricing", prefix: "/api/v1/price-books" },
  { role: roles[2], path: "/tenant/ai/models/prices", prefix: "/api/v1/tenants/me/price-books" }
]) {
  test(`price book switching keeps the latest entries and capability for ${role.theme}`, async ({ page }, info) => {
    test.skip(!useMockApi, "Uses isolated price fixtures");
    await loginAs(page, role, role.defaultPath);
    await expect(page).toHaveURL(new RegExp(role.defaultPath + "$"));
    const books = ["b", "a"].map(id => ({
      id, name: "表 " + id, owner_type: role.theme === "admin" ? "platform" : "tenant",
      description: "", status: "active", writable: true, revision: 1
    }));
    const row = (id: string) => ({
      model_code: "model-" + id, capability_type: "image", image_default_price_usd: 0.002,
      token_price_tiers: [], video_default_price_usd: 0, image_prices: [], video_prices: [],
      audio_stt_per_minute_usd: 0, audio_tts_per_1m_chars_usd: 0
    });
    let release!: () => void;
    const gate = new Promise<void>(resolve => { release = resolve; });
    const previews: Record<string,unknown>[] = [];
    const writes: string[] = [];
    await page.route(`**${prefix}`, route => fulfillJson(route, { items: books, total: 2 }));
    await page.route(`**${prefix}/**`, async route => {
      const request = route.request(), url = new URL(request.url());
      if (request.method() === "POST" && url.pathname === prefix + "/b/preview") {
        previews.push(request.postDataJSON());
        return fulfillJson(route, {
          proposed:{cost_micro:9000,default_price:true},
          current:{cost_micro:6000,default_price:true}, current_status:"available", delta_micro:3000,
          bound_groups:3,bound_accounts:role.theme === "admin" ? 1 : 0,bound_pools:0
        });
      }
      if (request.method() !== "GET") {
        writes.push(request.method() + " " + url.pathname + url.search);
        return fulfillJson(route, request.method() === "DELETE" ? { deleted: true } : row("b"));
      }
      const id = url.pathname.split("/").at(-2)!;
      if (id === "a") await gate;
      return fulfillJson(route, { items: [row(id)], total: 1 });
    });
    await page.goto(path);
    await expect(page.getByText("model-b", { exact: true })).toBeVisible();
    const slow = page.waitForRequest(`**${prefix}/a/entries`);
    await page.getByText("表 a", { exact: true }).click();
    await slow;
    await page.getByText("表 b", { exact: true }).click();
    await expect(page.getByText("model-b", { exact: true })).toBeVisible();
    release();
    await expect(page.getByText("$0.002/张")).toBeVisible();
    await page.getByRole("button", { name: "编辑", exact: true }).first().click();
    const editor = page.getByRole("dialog", { name: "编辑条目 · 表 b" });
    await expect(editor).toBeVisible();
    await expect(editor.locator("input").first()).toHaveValue("model-b");
    const price = editor.locator(".el-input-number input").first();
    await price.fill("0.003");
    await price.blur();
    await editor.getByText("改价试算",{exact:true}).click();
    await editor.getByLabel("图片张数").fill("3");
    await editor.getByRole("button",{name:"计算差额"}).click();
    await expect(editor.getByText("+$0.003",{exact:true})).toBeInViewport();
    await expect(editor.getByText(/整张价格表绑定 3 个分组/)).toBeVisible();
    expect(previews).toEqual([expect.objectContaining({
      model_code:"model-b",entry:expect.objectContaining({capability_type:"image",image_default_price_usd:0.003}),
      sample:{image_count:3,resolution:"1024x1024"}
    })]);
    expect(writes).toEqual([]);
    await page.screenshot({path:info.outputPath("price-preview-"+role.theme+".png"),animations:"disabled"});
    await editor.getByLabel("图片张数").fill("2");
    await expect(editor.getByText("+$0.003",{exact:true})).toHaveCount(0);
    await editor.getByRole("button",{name:"取消",exact:true}).click();
    expect(writes).toEqual([]);
    await expect(editor).toBeHidden();
    await page.getByRole("button",{name:"编辑",exact:true}).first().click();
    await expect(editor.getByText("+$0.003",{exact:true})).toHaveCount(0);
    await editor.getByRole("button", { name: "保存", exact: true }).click();
    await expect(editor).toBeHidden();
    await page.getByRole("button", { name: "删除", exact: true }).first().click();
    await expect(page.getByText("删除「表 b」里的 model-b（image）？", { exact: true })).toBeVisible();
    await page.locator(".el-message-box__btns .el-button--primary").click();
    await expect.poll(() => writes).toEqual([
      `PUT ${prefix}/b/entries/model-b`,
      `DELETE ${prefix}/b/entries/model-b?capability_type=image`
    ]);
    await page.screenshot({ path: info.outputPath("price-book.png"), animations: "disabled" });
  });
}

test("upstream model batch delete confirmation fits and centers in the viewport", async ({ page }) => {
  test.skip(!useMockApi, "Uses isolated upstream fixtures");
  const account = {
    id: "batch-account", name: "Batch upstream", tenant_access_mode: "public", status: "active"
  };
  const bindings = ["model-a", "model-b"].map((model) => ({
    id: model, model_code: model, upstream_model_name: model, capability_type: "chat", status: "active"
  }));
  await loginAs(page, roles[0], roles[0].defaultPath);
  await expect(page).toHaveURL(/\/admin\/dashboard$/);
  await page.route("**/api/v1/upstream-accounts", (route) => fulfillJson(route, { items: [account], total: 1 }));
  await page.route(`**/api/v1/upstream-accounts/${account.id}/model-bindings`,
    (route) => fulfillJson(route, { items: bindings, total: bindings.length }));
  await page.goto(`/admin/ai/upstreams/accounts/${account.id}?tab=models`);

  await expect(page.getByText("2 条显式绑定", { exact: true })).toBeVisible();
  await page.getByRole("columnheader").locator(".el-checkbox").click();
  const deleteSelected = page.getByRole("button", { name: "删除所选" });
  await deleteSelected.click();
  const dialog = page.getByRole("dialog", { name: "批量删除模型绑定" });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText(/将删除选中的 2 条/)).toBeVisible();

  const { width, height } = page.viewportSize()!;
  await expect.poll(async () => {
    const box = await dialog.locator(".el-message-box").boundingBox();
    if (!box) return null;
    return {
      fits: box.width <= Math.min(420, width - 24),
      centered: Math.abs(box.x + box.width / 2 - width / 2) < 2 &&
        Math.abs(box.y + box.height / 2 - height / 2) < 2
    };
  }).toEqual({ fits: true, centered: true });

  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(deleteSelected).toBeEnabled();
});

test("upstream account creation starts with connection fields and opens model bindings", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "Uses isolated upstream fixtures");
  const listPath = "/admin/ai/upstreams/accounts";
  const apiPath = "/api/v1/upstream-accounts";
  const account = {
    id: "created-upstream", name: "New upstream", tenant_display_name: "New upstream",
    tenant_access_mode: "public", status: "disabled", tenant_multiplier: 1,
    endpoints: [{ id: "new-endpoint", api_format: "openai_responses", base_url: "https://upstream.example", status: "active" }]
  };
  let created = false;
  const state = await installMockApi(page, roles[0]);
  await page.route(`**${apiPath}`, async (route) => {
    const request = route.request();
    if (request.method() === "POST") {
      state.requests.push({ method: "POST", path: apiPath, body: readPostData(request) });
      created = true;
      await fulfillJson(route, account, 201);
    } else {
      await fulfillJson(route, { items: created ? [account] : [], total: created ? 1 : 0 });
    }
  });
  await page.goto(`/login?redirect=${encodeURIComponent(listPath)}`);
  await page.locator('input[name="username"]').fill(roles[0].username);
  await page.locator('input[name="password"]').fill(credentialsFor(roles[0]).password);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "新增账号", exact: true }).click();

  const dialog = page.getByRole("dialog", { name: "新增上游账号" });
  const create = dialog.getByRole("button", { name: "创建并配置模型" });
  await expect(dialog.getByRole("heading", { name: "租户展示" })).toBeHidden();
  await expect(dialog.getByRole("combobox", { name: "认证方式" })).toBeHidden();
  await expect(create).toBeInViewport({ ratio: 1 });
  await expect.poll(async () => {
    const panel = await dialog.locator(".upstream-connection-dialog").boundingBox();
    const button = await create.boundingBox();
    return panel && button ? panel.y + panel.height - button.y - button.height : Infinity;
  }).toBeLessThanOrEqual(24);
  await page.screenshot({ path: testInfo.outputPath("upstream-account-create.png"), animations: "disabled" });

  await dialog.getByPlaceholder("如 OpenAI 官方 / 某中转").fill(account.name);
  await dialog.getByPlaceholder("https://api.example.com").fill(account.endpoints[0].base_url);
  await dialog.getByPlaceholder("输入上游 API Key（密文存储）").fill("test-new-key");
  const options = dialog.getByText("租户、计费与并发（可选）", { exact: true });
  await options.click();
  await expect(dialog.getByPlaceholder("默认使用账号名称")).toBeVisible();
  const concurrency = dialog.getByRole("spinbutton", { name: "最大并发数" });
  await concurrency.fill("10");
  await concurrency.fill("");
  await expect(create).toBeInViewport({ ratio: 1 });
  await create.click();

  await expect(page.getByRole("tab", { name: "模型绑定" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("button", { name: "导入模型", exact: true })).toBeVisible();
  const writes = state.requests.filter(request => request.method === "POST" && request.path === apiPath);
  expect(writes).toHaveLength(1);
  expect(writes[0].body).toMatchObject({
    name: account.name, tenant_display_name: account.name, tenant_access_mode: "public", tenant_multiplier: 1,
    api_key: "test-new-key", endpoints: [{ api_format: "openai_responses", base_url: account.endpoints[0].base_url, status: "active" }]
  });
  expect(writes[0].body).not.toHaveProperty("concurrency_limit");
});

test("upstream node URL and credential save through one editor", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "Uses isolated upstream fixtures");
  const errors = watchBrowserErrors(page);
  const state = await installMockApi(page, roles[0]);
  const account = {
    id: "connection-1", name: "Primary upstream", tenant_display_name: "Primary upstream",
    tenant_access_mode: "public", status: "active", tenant_multiplier: 1,
    endpoints: [{
      id: "endpoint-1", account_id: "connection-1", api_format: "openai_responses",
      base_url: "https://original.example", auth_scheme: "format_default",
      extra_headers: { "X-Token": "***REDACTED***" }, status: "active", health_status: "unknown"
    }]
  };
  await page.route(url => url.pathname.startsWith("/api/v1/upstream-accounts"), async route => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path === "/api/v1/upstream-accounts" && request.method() === "GET") {
      await fulfillJson(route, { items: [account], total: 1 });
    } else if (path === "/api/v1/upstream-accounts/connection-1" && request.method() === "PATCH") {
      const body = readPostData(request);
      state.requests.push({ method: request.method(), path, body });
      const update = body as { endpoints: { base_url: string }[] };
      account.endpoints[0].base_url = update.endpoints[0].base_url;
      await fulfillJson(route, account);
    } else {
      await route.fallback();
    }
  });
  await page.goto("/login?redirect=%2Fadmin%2Fai%2Fupstreams%2Faccounts%2Fconnection-1");
  await page.locator('input[name="username"]').fill(roles[0].username);
  await page.locator('input[name="password"]').fill(credentialsFor(roles[0]).password);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "编辑连接", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "编辑上游连接" });
  await expect(dialog).toBeVisible();
  const save = dialog.getByRole("button", { name: "保存", exact: true });
  const advanced = dialog.getByText("高级连接设置", { exact: true });
  const headers = dialog.getByRole("textbox", { name: "请求头名称" });
  await expect(dialog.getByRole("heading", { name: "连接配置" })).toBeVisible();
  await expect(headers).toBeHidden();
  await expect(save).toBeInViewport({ ratio: 1 });
  await expect(dialog.getByPlaceholder("https://api.example.com")).toHaveCount(1);
  await expect(dialog.getByRole("button", { name: "添加格式" })).toHaveCount(0);
  await dialog.getByPlaceholder("留空不改；密文存储").fill("replacement-test-key");
  await dialog.getByPlaceholder("https://api.example.com").fill("https://replacement.example");
  expect(state.requests.filter(request => request.method === "PATCH")).toHaveLength(0);
  await page.screenshot({ path: testInfo.outputPath("upstream-connection-editor.png"), animations: "disabled" });
  await advanced.press("Enter");
  await expect(headers).toHaveValue("X-Token");
  await expect(headers).toBeVisible();
  await dialog.getByRole("spinbutton", { name: "最大并发数" }).scrollIntoViewIfNeeded();
  await expect(save).toBeInViewport({ ratio: 1 });
  expect(await dialog.locator(".el-dialog__body").evaluate((body) => body.scrollWidth <= body.clientWidth)).toBe(true);
  await save.click();
  await expect(dialog).not.toBeVisible();
  const writes = state.requests.filter(request => request.method === "PATCH");
  expect(writes).toHaveLength(1);
  expect(writes[0].body).toMatchObject({
    api_key: "replacement-test-key",
    endpoints: [{ id: "endpoint-1", base_url: "https://replacement.example", extra_headers: { "X-Token": "***REDACTED***" } }]
  });
  await page.getByRole("button", { name: "编辑连接", exact: true }).click();
  await expect(dialog.getByPlaceholder("https://api.example.com")).toHaveValue("https://replacement.example");
  await expect(dialog.getByPlaceholder("留空不改；密文存储")).toHaveValue("");
  await expect(headers).toBeHidden();
  expect(errors).toEqual([]);
});

test("pool account edits preserve identity and show independent model and quota observations", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "Uses isolated credential fixtures");
  const errors = watchBrowserErrors(page);
  await installMockApi(page, roles[0]);
  const account = {
    id: "pool-account-1", pool_id: "review-pool", name: "Primary subscription", provider_type: "codex",
    email: "account@example.com", token_type: "bearer", scope: "openid", status: "active", weight: 100,
    auth_metadata: { account_id: "workspace-one", user_id: "user-one" }, expires_at: Date.now() + 3600000,
    consecutive_fail_count: 0, success_count: 8, fail_count: 0,
    quotas: [{ source: "response_headers", observed_at: Date.now(), windows: [{ key: "primary", used_percent: 45, window_minutes: 10080, reset_at: Date.now() + 86400000 }, { key: "secondary", used_percent: 20, window_minutes: 300, reset_at: Date.now() + 3600000 }] }],
    model_catalog: { credential_id: "pool-account-1", models: [] as string[], source: "unknown", observed_at: 0, valid_until: 0 }
  };
  const limited = { ...account, id: "pool-account-2", name: "Limited subscription", quotas: [], model_catalog: { ...account.model_catalog, credential_id: "pool-account-2", models: [] as string[] } };
  let modelDiscoveries = 0;
  let quotaDiscoveries = 0;
  const writes: unknown[] = [];
  await page.route(url => url.pathname.startsWith("/api/v1/credential-pools"), async route => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/v1/credential-pools") await fulfillJson(route, { items: [{ id: "review-pool", name: "Codex review pool", tenant_display_name: "Codex", tenant_access_mode: "public", fixed_provider_type: "codex", oauth_strategy: "weighted", status: "active", tenant_multiplier: 1 }], total: 1 });
    else if (path.endsWith("/credentials/pool-account-1") && route.request().method() === "PATCH") {
      const update = readPostData(route.request()) as { name: string; weight: number };
      writes.push(update); account.name = update.name; account.weight = update.weight;
      await fulfillJson(route, account);
    } else if (path.endsWith("/credentials")) {
      const refreshed = new URL(route.request().url()).searchParams.get('refresh_quota') === 'true';
      if (refreshed) {
        quotaDiscoveries++;
        account.quotas[0].source = 'quota_api';
        account.quotas[0].windows[0].used_percent = 60;
      }
      await fulfillJson(route, { items: [{ ...account, quota_inspection: refreshed ? { state: 'live' } : undefined }, { ...limited, quota_inspection: refreshed ? { state: 'failed' } : undefined }], total: 2 });
    }
    else if (path.endsWith("/available-models")) {
      expect(new URL(route.request().url()).searchParams.get("refresh")).toBe("true");
      modelDiscoveries++;
      Object.assign(account.model_catalog, { models: ["premium-model"], source: "live", observed_at: Date.now(), valid_until: Date.now() + 600000 });
      Object.assign(limited.model_catalog, { models: ["basic-model", "basic-mini"], source: "live", observed_at: Date.now(), valid_until: Date.now() + 600000 });
      await fulfillJson(route, { pool_id: "review-pool", fixed_provider_type: "codex", models: ["premium-model", "basic-model", "basic-mini"], source: "live", accounts: [account.model_catalog, limited.model_catalog] });
    }
    else if (path.endsWith("/model-bindings")) await fulfillJson(route, { items: [], total: 0 });
    else await route.fallback();
  });
  const stability = { resource_kind: "oauth_pool", resource_id: "review-pool", config_status: "active", window: "24h", samples: 8, successes: 8, failures: 0, excluded: 0, cooldowns_last_hour: 0, endpoint_count: 0, credential_count: 1, model_count: 1, coverage_started_at: Date.now(), availability: "available", states: [], models: [], paths: [{ credential_id: account.id, model: "gpt-model", operation: "openai_responses" }] };
  await page.route(url => url.pathname.startsWith("/api/v1/upstream-stability"), route => fulfillJson(route, new URL(route.request().url()).pathname === "/api/v1/upstream-stability" ? { items: [stability] } : stability));
  await page.goto("/login?redirect=%2Fadmin%2Fai%2Fupstreams%2Fpools");
  await page.locator('input[name="username"]').fill(roles[0].username);
  await page.locator('input[name="password"]').fill(credentialsFor(roles[0]).password);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.locator(".pool-item").filter({ hasText: "Codex review pool" }).click();
  await expect(page.getByText("7 天窗口", { exact: true })).toBeVisible();
  await expect(page.getByText("5 小时窗口", { exact: true })).toBeVisible();
  await expect(page.getByText("模型权限未知", { exact: true }).first()).toBeVisible();
  await page.getByRole("button", { name: "识别账号模型", exact: true }).click();
  await expect(page.getByText("已确认 1 个模型", { exact: true })).toBeVisible();
  await expect(page.getByText("已确认 2 个模型", { exact: true })).toBeVisible();
  await expect(page.getByText("premium-model", { exact: true })).toBeVisible();
  await expect(page.getByText("basic-model、basic-mini", { exact: true })).toBeVisible();
  expect(modelDiscoveries).toBe(1);
  await page.getByRole('button', { name: '更新上游配额', exact: true }).click();
  await expect(page.getByText('剩余 40.0%', { exact: true })).toBeVisible();
  expect(quotaDiscoveries).toBe(1);
  await expect(page.getByText('查询失败 · 保留已有观测', { exact: true })).toBeVisible();
  await expect(page.getByText("已确认 1 个模型", { exact: true })).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: testInfo.outputPath("pool-account-models.png"), animations: "disabled" });
  await page.locator(".pools-workspace").getByRole("button", { name: "编辑", exact: true }).first().click();
  const dialog = page.getByRole("dialog", { name: "编辑池内账号" });
  await expect(dialog).toBeVisible();
  await dialog.getByLabel("账号名称", { exact: true }).fill("Updated subscription");
  await dialog.getByLabel("调度权重", { exact: true }).fill("0");
  await dialog.getByLabel("调度权重", { exact: true }).blur();
  await dialog.getByLabel("Access Token", { exact: true }).fill("replacement-access");
  await page.screenshot({ path: testInfo.outputPath("pool-account-editor.png"), animations: "disabled" });
  await dialog.getByRole("button", { name: "保存账号", exact: true }).click();
  await expect(dialog).not.toBeVisible();
  expect(writes).toHaveLength(1);
  expect(writes[0]).toMatchObject({ name: "Updated subscription", weight: 0, access_token: "replacement-access", auth_metadata: { account_id: "workspace-one", user_id: "user-one" } });
  expect(writes[0]).not.toHaveProperty("refresh_token");
  await page.locator(".pools-workspace").getByRole("button", { name: "编辑", exact: true }).first().click();
  await expect(dialog.getByLabel("Access Token", { exact: true })).toHaveValue("");
  await expect(dialog.getByLabel("账号名称", { exact: true })).toHaveValue("Updated subscription");
  expect(errors).toEqual([]);
});

test("tenant group priority edits persist after reload", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "Uses isolated group fixtures");
  const errors = watchBrowserErrors(page);
  await loginAs(page, roles[2]);
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(roles[2].defaultPath)}$`));
  let priority = 100;
  let version = 7;
  const target = () => ({
    id: "binding-1", group_id: "priority-group", account_id: "account-1", target_type: "account",
    account_name: "Primary", api_formats: ["openai_chat"], status: "active", available: true,
    priority
  });
  await page.route(/\/api\/v1\/tenants\/me\/groups\/priority-group(?:\/[^?]*)?(?:\?.*)?$/, async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/targets")) {
      if (route.request().method() === "PUT") {
        const body = route.request().postDataJSON();
        expect(body.expected_version).toBe(version);
        expect(body.targets).toEqual([{ account_id: "account-1", status: "active", priority: 10 }]);
        priority = body.targets[0].priority;
        version++;
      }
      await fulfillJson(route, { items: [target()], total: 1, route_policy_version: version });
    } else if (path.endsWith("/client-surface-policy")) {
      await fulfillJson(route, { group_id: "priority-group", mode: "all", allowed_surfaces: [] });
    } else if (path.endsWith("/priority-group")) {
      await fulfillJson(route, {
        id: "priority-group", name: "Priority routing", retail_price_book_id: "book-1", retail_price_book_name: "Standard",
        status: "active", default_user_multiplier: 1, user_default_visible: true, sort_order: 0,
        allow_protocol_conversion: false, route_policy: "balanced", route_policy_version: version
      });
    } else {
      await fulfillJson(route, { items: [], total: 0 });
    }
  });
  await page.route("**/api/v1/tenants/me/upstream-resources", (route) => fulfillJson(route, {
    items: [{ id: "account-1", resource_kind: "direct_upstream", name: "Primary", api_formats: ["openai_chat"], tenant_multiplier: 1,
      models: [{ model_code: "chat-model", capability_type: "chat", availability: "available" }] }], total: 1
  }));
  await page.goto("/tenant/ai/models/groups/priority-group?tab=targets");
  const input = page.getByRole("spinbutton", { name: "Primary优先级" });
  await expect(input).toHaveValue("100");
  await input.fill("10");
  await input.press("Tab");
  await expect.poll(() => priority).toBe(10);
  await expect(input).toBeEnabled();
  await page.reload();
  await expect(input).toHaveValue("10");
  await input.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("group-priority.png"), fullPage: true });
  expect(errors).toEqual([]);
});

for (const role of roles) {
  test(`${role.userType}: login resolves the correct shell and authorized menu`, async ({ page }) => {
    const errors = watchBrowserErrors(page);
    await loginAs(page, role);

    await expect(page).toHaveURL(new RegExp(`${escapeRegExp(role.defaultPath)}$`));
    await expect(page.locator(".ds-app-shell")).toHaveClass(new RegExp(`ds-theme-${role.theme}`));
    await expect(page.locator(".ds-topbar__user-name")).toHaveText(credentialsFor(role).username);

    const menu = (await page.locator(".ds-sidebar__link").allTextContents()).map((item) => item.trim()).filter(Boolean);
    if (role.userType === 1) {
      expect(menu).toContain("管理员与身份");
      expect(menu).toContain("系统模块");
    } else if (role.userType === 2) {
      expect(menu).not.toContain("管理员与身份");
      expect(menu).toContain("系统模块");
    } else if (role.userType === 3) {
      expect(menu).toContain("用户管理");
      expect(menu).toContain("AI 对话");
      expect(menu).not.toContain("系统模块");
    } else {
      expect(menu).toContain("工作台");
      expect(menu).toContain("模型定价");
      expect(menu).not.toContain("用户管理");
    }
    await page.waitForLoadState("networkidle");
    if (useMockApi && role.theme === "admin") {
      await expect(page.locator(".ds-trend-chart canvas").first()).toBeVisible();
    }
    await expectNoAccessibilityViolations(page);
    expect(errors).toEqual([]);
  });
}

test("invitation registration submits legal versions and reaches success", async ({ page }) => {
  test.skip(!useMockApi, "requires the deterministic invitation fixture; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await installMockApi(page, roles[3]);
  await page.goto("/register/ABCD2345");

  await expect(page.getByRole("heading", { name: "加入 示例工作区" })).toBeVisible();
  await page.locator('input[name="username"]').fill("registered-user");
  await page.locator('input[name="password"]').fill("Correct-Horse-47");
  await page.locator('input[name="confirmPassword"]').fill("Correct-Horse-47");
  await page.locator('input[name="email"]').fill("registered@example.com");
  await page.locator('input[name="accepted"]').check();
  await page.getByRole("button", { name: "创建账号" }).click();

  await expect(page.getByRole("heading", { name: "注册成功" })).toBeVisible();
  expect(state.registration).toMatchObject({
    username: "registered-user",
    email: "registered@example.com",
    termsVersion: "2026-07-19",
    privacyVersion: "2026-07-19"
  });
  expect(errors).toEqual([]);
});

test("tenant user management creates an activation credential", async ({ page }) => {
  test.skip(!useMockApi, "uses deterministic tenant user fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[2], "/tenant/users/directory");
  await expect(page).toHaveURL(/\/tenant\/users\/directory$/);
  await expect(page.getByText("e2e-end-user", { exact: true }).first()).toBeVisible();

  await page.getByRole("button", { name: "创建用户" }).first().click();
  const createDialog = page.getByRole("dialog", { name: "创建终端用户" });
  const createButton = createDialog.getByRole("button", { name: "创建", exact: true });
  await expect(createButton).toBeInViewport({ ratio: 1 });
  expect(await createButton.evaluate((button) => {
    const style = getComputedStyle(button);
    return style.getPropertyValue("--el-color-primary").trim() === style.getPropertyValue("--ds-accent").trim();
  })).toBe(true);
  await createDialog.getByLabel("用户名").fill("created-user");
  await createDialog.getByLabel("邮箱").fill("created@example.com");
  await createDialog.getByRole("button", { name: "创建" }).click();

  await expect.poll(() => state.tenantUserCreated).toBe(true);
  const activationBox = page.locator(".el-message-box");
  await expect(activationBox).toBeVisible();
  // Clipboard is unavailable in the deterministic browser fixture, so the
  // UI may show a manual-copy prompt while the first dialog's close
  // transition is still removing its DOM node. Always act on the topmost
  // dialog instead of querying a strict locator during that overlap.
  for (let attempt = 0; attempt < 3; attempt += 1) {
    const current = activationBox.last();
    if (!(await current.isVisible())) break;
    await current.getByRole("button").last().evaluate((button) => (button as HTMLButtonElement).click());
    await page.waitForTimeout(150);
  }
  await expect(page.getByText("created-user", { exact: true })).toBeVisible();
  expect(errors).toEqual([]);
});

test("customer API key, chat, and image workflows submit runtime requests", async ({ page }) => {
  test.skip(!useMockApi, "uses deterministic customer runtime fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[3], "/customer/developer/keys");
  await expect(page).toHaveURL(url => url.pathname === "/customer/developer/keys");
  await expect(page.getByRole("heading", { name: "API 密钥" }).last()).toBeVisible();
  await page.getByRole("button", { name: "创建模型 API 密钥" }).first().click();
  const keyDialog = page.getByRole("dialog", { name: "创建模型 API 密钥" });
  await keyDialog.getByLabel("名称").fill("E2E Key");
  const groupSelect = keyDialog.getByRole("combobox");
  await groupSelect.click();
  await page.getByRole("option", { name: /默认分组/ }).click();
  await keyDialog.getByRole("button", { name: "创建" }).click();
  await expect.poll(() => state.apiKeyCreated).toBe(true);
  await expect(page.getByRole("dialog", { name: "模型 API 密钥明文" })).toContainText("dai-e2e-plaintext-key");
  await page.getByRole("dialog", { name: "模型 API 密钥明文" }).getByRole("button", { name: "关闭", exact: true }).click();

  await page.goto("/customer/workbench/chat");
  await expect(page.getByRole("heading", { name: "AI 对话" })).toBeVisible();
  const chatInput = page.getByPlaceholder("输入消息，Enter 发送，Shift + Enter 换行");
  await chatInput.fill("你好，D-AI");
  await page.getByRole("button", { name: "发送消息" }).click();
  await expect.poll(() => state.chatMessageSent).toBe(true);
  await expect(page.getByText("E2E 回复已生成", { exact: true })).toBeVisible();

  await page.goto("/customer/workbench/images");
  await expect(page.getByRole("heading", { name: "AI 生图" })).toBeVisible();
  await page.getByPlaceholder("描述你希望生成的画面").fill("一只 E2E 小猫");
  await page.getByRole("button", { name: "生成图片" }).click();
  await expect.poll(() => state.imageTaskCreated).toBe(true);
  await expect(page.getByText("一只 E2E 小猫", { exact: true })).toBeVisible();
  expect(errors).toEqual([]);
});

test("customer recharge and subscription update the account balance", async ({ page }) => {
  test.skip(!useMockApi, "uses deterministic payment fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[3], "/customer/account/topup");
  await expect(page).toHaveURL(url => url.pathname === "/customer/account/topup");
  await expect(page.getByText("选择充值金额", { exact: true })).toBeVisible();
  await page.locator("button.package-card").filter({ hasText: "体验包" }).click();
  await expect.poll(() => state.topupOrderCreated).toBe(true);
  await expect(page.getByRole("dialog", { name: "微信扫码支付" })).toBeVisible();
  await expect.poll(() => state.topupPollCount, { timeout: 7_000 }).toBeGreaterThan(0);
  await expect(page.getByText("充值成功，USD 额度已到账", { exact: true })).toBeVisible();

  await page.goto("/customer/account/overview");
  await expect(page.getByText("$15.00", { exact: true }).first()).toBeVisible();

  await page.goto("/customer/services/subscription");
  await expect(page.getByText("成长套餐", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "购买" }).click();
  await expect(page.getByRole("dialog", { name: "确认购买订阅" })).toBeVisible();
  await page.getByRole("dialog", { name: "确认购买订阅" }).getByRole("button", { name: "确认购买" }).click();
  await expect.poll(() => state.subscriptionPurchased).toBe(true);
  await page.goto("/customer/account/overview");
  await expect(page.getByText("$13.00", { exact: true }).first()).toBeVisible();
  expect(errors).toEqual([]);
});

test("admin refund workflow records a completed refund and reversal", async ({ page },info) => {
  test.skip(!useMockApi, "uses deterministic refund fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[0], "/admin/settlement/recharges");
  await expect(page).toHaveURL(url => url.pathname === "/admin/settlement/recharges");
  await expect(page.getByText("e2e-refund-order", { exact: true })).toBeVisible();
  if (info.project.name === "mobile-chrome") {
    const orders = page.getByRole("list", { name: "充值订单" });
    await expect(orders).toContainText("e2e-customer");
    await expect(orders).toContainText("$5.00");
    expect(await orders.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true);
  }
  await page.getByRole("button", { name: "查看详情" }).click();
  const drawer = page.getByRole("dialog", { name: "充值订单详情" });
  await expect(drawer).toBeVisible();
  await drawer.getByRole("button", { name: "登记已完成退款" }).click();
  const refundDialog = page.getByRole("dialog", { name: "登记已完成的充值退款" });
  await refundDialog.getByLabel("商户退款单号").fill("e2e-refund-reference");
  await refundDialog.getByLabel("微信退款单号").fill("e2e-channel-refund");
  await refundDialog.getByLabel("退款原因").fill("E2E 用户退款");
  const submit = refundDialog.getByRole("button",{name:"登记并收回额度",exact:true});
  await expect(refundDialog).toContainText("这里不会向客户打款");
  await expect(refundDialog).toContainText("预计扣减 $1.00");
  await expect(refundDialog).toContainText("整笔退款 $5.00");
  await expect(refundDialog).toContainText("e2e-customer");
  await expect(submit).toBeDisabled();
  const proof = refundDialog.getByRole("checkbox",{name:"我已核对凭证，确认款项已退回客户"});
  await proof.check();
  await expect(submit).toBeEnabled();
  await refundDialog.getByLabel("退款原因").fill("E2E 用户退款修订");
  await expect(proof).not.toBeChecked();
  await refundDialog.getByLabel("退款原因").fill("E2E 用户退款");
  expect(state.adminRefunded).toBe(false);
  await proof.check();
  await page.screenshot({path:info.outputPath("recharge-confirm.png"),animations:"disabled"});
  await submit.click();
  await expect.poll(() => state.adminRefunded).toBe(true);
  await expect(drawer.getByText("已退款", { exact: true }).first()).toBeVisible();
  const refundRequest = state.requests.find((request) => request.path.endsWith("/refund-reversal"));
  expect(refundRequest?.body).toMatchObject({
    method: "wechat",
    refundReference: "e2e-refund-reference",
    channelRefundId: "e2e-channel-refund",
    reason: "E2E 用户退款"
  });
  expect(errors).toEqual([]);
});

for (const problem of ["stale", "uncertain", "unavailable"] as const) {
  test(`admin refund workflow checks original receipt after ${problem} state`, async ({ page }) => {
    test.skip(!useMockApi, "uses simulated payment receipts only");
    const state = await loginAs(page, roles[1], "/admin/settlement/recharges");
    let reads = 0;
    let writes = 0;
    const path = "**/api/v1/admin/recharge-orders/e2e-refund-order";
    await page.route(path, async route => {
      reads++;
      if (reads === 2 && problem === "stale") state.adminRefunded = true;
      if (reads === 2 && problem === "unavailable") {
        return fulfillJson(route, { detail: "internal detail must stay private" }, 503);
      }
      await fulfillJson(route, adminRechargeOrderFixture(state));
    });
    await page.route(path + "/refund-reversal", async route => {
      writes++;
      state.adminRefunded = true;
      await route.abort("failed");
    });
    await page.getByRole("button", { name: "查看详情" }).click();
    const drawer = page.getByRole("dialog", { name: "充值订单详情" });
    await drawer.getByRole("button", { name: "登记已完成退款" }).click();
    const dialog = page.getByRole("dialog", { name: "登记已完成的充值退款" });
    await dialog.getByLabel("商户退款单号").fill("e2e-refund-reference");
    await dialog.getByLabel("微信退款单号").fill("e2e-channel-refund");
    await dialog.getByLabel("退款原因").fill("客户取消了本次充值");
    await dialog.getByRole("checkbox", { name: "我已核对凭证，确认款项已退回客户" }).check();
    await dialog.getByRole("button", { name: "登记并收回额度" }).click();
    await expect(dialog.getByRole("alert")).toContainText(problem === "uncertain" ? "无法确认登记结果" : "本次没有提交");
    await expect(dialog).not.toContainText("internal detail");
    await expect(dialog.getByRole("button", { name: "登记并收回额度" })).toHaveCount(0);
    expect(reads).toBe(2);
    expect(writes).toBe(problem === "uncertain" ? 1 : 0);
    if (problem === "uncertain") {
      await dialog.getByRole("button", { name: "取消" }).click();
      await expect(drawer.getByRole("button", { name: "登记已完成退款" })).toHaveCount(0);
      await drawer.getByRole("button", { name: "核对最新状态" }).click();
    } else {
      await dialog.getByRole("button", { name: "核对最新状态" }).click();
    }
    await expect(dialog).not.toBeVisible();
    await expect(drawer.getByText(problem === "unavailable" ? "未退款" : "已退款", { exact: true }).first()).toBeVisible();
    expect(reads).toBe(3);
    expect(writes).toBe(problem === "uncertain" ? 1 : 0);
  });
}

test("manual recharge reclaims remaining credit only, after a second review", async ({ page }) => {
  test.skip(!useMockApi, "simulated manual credits only");
  const state = await loginAs(page, roles[0], "/admin/settlement/recharges");
  const original = adminRechargeOrderFixture(state);
  const manual = {
    ...original, method: "manual", paymentStatus: "not_required", refundStatus: "not_applicable",
    orderType: "tenant_to_user", tenantIncomeMicroUsd: 0, paidAt: null, paidAmountMinor: 0,
    transactionId: "", outTradeNo: "", channel: "manual",
    credits: [{ ...original.credits[0], orderType: "tenant_to_user", consumedAmountMicroUsd: 3_100_000, remainingAmountMicroUsd: 1_900_000 }]
  };
  let reads = 0;
  let writes = 0;
  const path = "**/api/v1/admin/recharge-orders/e2e-refund-order";
  await page.route(path, async route => {
    reads++;
    await fulfillJson(route, manual);
  });
  await page.route(path + "/reverse-credit", async route => {
    writes++;
    expect(route.request().postDataJSON()).toEqual({ reason: "录入金额错误" });
    await fulfillJson(route, { ...manual, fulfillmentStatus: "partially_reversed" });
  });
  await page.getByRole("button", { name: "查看详情" }).click();
  const drawer = page.getByRole("dialog", { name: "充值订单详情" });
  await expect(drawer.getByRole("button", { name: "登记已完成退款" })).toHaveCount(0);
  await drawer.getByRole("button", { name: "撤回额度" }).click();
  const dialog = page.getByRole("dialog", { name: "确认撤回额度" });
  await expect(dialog).toContainText("不会向客户打款");
  await expect(dialog).toContainText("$1.90");
  await expect(dialog).toContainText("$3.10");
  const submit = dialog.getByRole("button", { name: "确认撤回额度" });
  await expect(submit).toBeDisabled();
  await dialog.getByLabel("撤回原因").fill("录入金额错误");
  await dialog.getByRole("button", { name: "取消" }).click();
  await expect(dialog).not.toBeVisible();
  expect(writes).toBe(0);
  await drawer.getByRole("button", { name: "撤回额度" }).click();
  await expect(submit).toBeDisabled();
  await dialog.getByLabel("撤回原因").fill("录入金额错误");
  await submit.click();
  await expect(drawer.getByText("部分撤回", { exact: true }).first()).toBeVisible();
  expect(reads).toBe(2);
  expect(writes).toBe(1);
  expect(state.adminRefunded).toBe(false);
});

test("recharge list read failure hides stale orders until retry", async ({ page }) => {
  test.skip(!useMockApi, "simulated recharge order list only");
  const state = await loginAs(page, roles[0], "/admin/settlement/recharges");
  const row = page.getByText("e2e-refund-order", { exact: true });
  await expect(row).toBeVisible();
  await page.route("**/api/v1/admin/recharge-orders?*", route =>
    fulfillJson(route, { detail: "untrusted billing diagnostics" }, 503), { times: 1 });
  await page.getByLabel("搜索充值订单").fill("e2e-customer");
  await page.getByLabel("搜索充值订单").press("Enter");
  await expect(page.getByText(/订单列表暂时无法读取/)).toBeVisible();
  await expect(page.getByText("暂无充值订单")).toHaveCount(0);
  await expect(page.getByText("untrusted billing diagnostics")).toHaveCount(0);
  await expect(row).toHaveCount(0);
  await page.getByRole("button", {name:"重新查询"}).click();
  await expect(row).toBeVisible();
  await expect(page.getByLabel("搜索充值订单")).toHaveValue("e2e-customer");
  expect(state.adminRefunded).toBe(false);
});

test("recharge details do not offer a refund for a wrong order or missing income", async ({ page }) => {
  test.skip(!useMockApi, "simulated payment receipts only");
  const state = await loginAs(page, roles[0], "/admin/settlement/recharges");
  let reads = 0;
  await page.route("**/api/v1/admin/recharge-orders/e2e-refund-order", async route => {
    const order = adminRechargeOrderFixture(state);
    if (++reads === 1) order.orderId = "other-id";
    if (reads === 2) order.credits.pop();
    await fulfillJson(route, order);
  });
  await page.getByRole("button", { name: "查看详情" }).click();
  const drawer = page.getByRole("dialog", { name: "充值订单详情" });
  await expect(drawer).toContainText("无法读取这笔订单");
  await expect(drawer).not.toContainText("other-id");
  await drawer.getByRole("button", { name: "重试读取订单" }).click();
  await expect(drawer).toContainText("额度信息不完整");
  await expect(drawer.getByRole("button", { name: "登记已完成退款" })).toHaveCount(0);
  await drawer.getByRole("button", { name: "核对最新状态" }).click();
  await expect(drawer.getByRole("button", { name: "登记已完成退款" })).toBeVisible();
  expect(reads).toBe(3);
  expect(state.adminRefunded).toBe(false);
});

test("tenant and customer AI, user, usage, account, recharge, and subscription paths load", async ({ page }) => {
  test.skip(!useMockApi, "uses deterministic cross-role API fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  await loginAs(page, roles[2], "/tenant/users/directory");
  const tenantPaths: Array<[string, string]> = [
    ["/tenant/users/directory", "用户管理"],
    ["/tenant/developer/keys", "API 密钥"],
    ["/tenant/workbench/chat", "AI 对话"],
    ["/tenant/workbench/images", "AI 生图"],
    ["/tenant/workbench/tasks", "任务中心"],
    ["/tenant/ai/usage", "使用分析"]
  ];
  for (const [path, label] of tenantPaths) {
    if (new URL(page.url()).pathname !== path) await page.goto(path);
    await expect(page.getByText(label, { exact: true }).first()).toBeVisible();
  }

  await loginAs(page, roles[3], "/customer/workbench");
  await page.getByRole("button", { name: "用量与费用" }).click();
  await expect(page).toHaveURL(/\/customer\/usage\/overview$/);
  await expect(page.getByText("模型净扣款", { exact: true })).toBeVisible();
  await expect(page.getByText("每日用量", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "使用记录", exact: true }).click();
  await expect(page).toHaveURL(/\/customer\/usage\?from=/);
  const customerPaths: Array<[string, string]> = [
    ["/customer/workbench/chat", "AI 对话"],
    ["/customer/workbench/images", "AI 生图"],
    ["/customer/workbench/tasks", "我的任务"],
    ["/customer/usage", "使用记录"],
    ["/customer/account/overview", "我的余额"],
    ["/customer/account/topup", "选择充值金额"],
    ["/customer/services/subscription", "订阅套餐"]
  ];
  for (const [path, label] of customerPaths) {
    await page.goto(path);
    await expect(page.getByText(label, { exact: true }).first()).toBeVisible();
  }
  expect(errors).toEqual([]);
});

test("tenant finance cockpit surfaces operating conclusions and action panels", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "uses deterministic tenant finance fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  await loginAs(page, roles[2], "/tenant/overview/finance");
  await expect(page).toHaveURL(url => url.pathname === "/tenant/overview/finance");

  await expect(page.getByRole("heading", { name: "经营分析" })).toBeVisible();
  await expect(page.getByText("本期经营结论", { exact: true })).toBeVisible();
  await expect(page.getByText("原扣 $86.40 · 已退 $0.40", { exact: true })).toBeVisible();
  await expect(page.getByText("原扣 $71.20 · 已退 $0.20", { exact: true })).toBeVisible();
  await expect(page.locator(".finance-hero__numbers")).toContainText("$86.00");
  await expect(page.locator(".finance-hero__numbers")).toContainText("$71.00");
  await expect(page.getByText("服务额度安全垫", { exact: true })).toBeVisible();
  await expect(page.getByText("用户资金健康", { exact: true })).toBeVisible();
  await expect(page.getByText("需要关注", { exact: true })).toBeVisible();
  await expect(page.getByText("模型成本结构", { exact: true })).toBeVisible();
  await expect(page.getByText("最近账务动作", { exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("tenant-finance.png"), fullPage: true, animations: "disabled" });
  await expectNoAccessibilityViolations(page);
  expect(errors).toEqual([]);
});

test("customer image composer preserves expanded edits and submits a task", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "uses deterministic image fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[3], "/customer/workbench/images");
  await expect(page).toHaveURL(url => url.pathname === "/customer/workbench/images");
  await expect(page.getByRole("heading", { name: "AI 生图" })).toBeVisible();
  await page.getByRole("button", { name: "展开编辑提示词" }).click();
  const editor = page.getByRole("dialog", { name: "编辑提示词" });
  await editor.getByRole("textbox").fill("一只 E2E 小猫");
  await editor.getByRole("button", { name: "完成", exact: true }).click();
  await expect(editor).toBeHidden();
  const prompt = page.locator(".composer").getByPlaceholder("描述你希望生成的画面");
  await expect(prompt).toHaveValue("一只 E2E 小猫");
  await page.getByRole("button", { name: "生成图片", exact: true }).click();
  await expect.poll(() => state.imageTaskCreated).toBe(true);
  await expect(page.locator(".task-card")).toContainText("一只 E2E 小猫");
  await expect(page.locator(".task-card")).toContainText("完成");
  await expect(prompt).toBeEmpty();
  await expect(page.getByRole("button", { name: "删除任务记录" })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("image-studio.png"), fullPage: true, animations: "disabled" });
  expect(errors).toEqual([]);
});

test("tenant finance shows full user counts and recovers unavailable sections", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "uses controlled tenant analytics failures");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[2], "/tenant/overview/finance", {
    lowBalanceUserCount: 251,
    failedPaths: ["/api/v1/tenants/analytics/overview"]
  });
  await expect(page).toHaveURL(url => url.pathname === "/tenant/overview/finance");
  const unavailable = page.getByRole("alert", { name: "用户资金健康加载失败" });
  await expect(unavailable).toContainText("暂时无法展示准确数据");
  await expect(page.getByText("低余额 0", { exact: true })).toHaveCount(0);
  await expect(page.getByText("本期经营结论", { exact: true })).toHaveCount(0);
  await expect(page.getByText("模型成本结构", { exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("finance-unavailable.png"), fullPage: true, animations: "disabled" });
  state.failedPaths = [];
  await unavailable.getByRole("button", { name: "重新加载" }).click();
  await expect(unavailable).toHaveCount(0);
  await expect(page.getByText("低余额 251", { exact: true })).toBeVisible();
  await expect(page.getByText("本期经营结论", { exact: true })).toBeVisible();
  expect(errors.filter((error) => !error.includes("503"))).toEqual([]);
});

test("customer image acceptance survives status failure without duplicate submission", async ({ page }, testInfo) => {
  test.skip(!useMockApi, "uses controlled image status failures");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[3], "/customer/workbench/images");
  await expect(page).toHaveURL(url => url.pathname === "/customer/workbench/images");
  state.failedPaths = ["/runtime/v1/images/tasks/e2e-image-task"];
  await page.getByPlaceholder("描述你希望生成的画面").fill("一只 E2E 小猫");
  await page.getByRole("button", { name: "生成图片", exact: true }).click();
  await expect.poll(() => state.imageTaskCreated).toBe(true);
  const warning = page.getByRole("alert", { name: "图片工作区更新失败" });
  await expect(warning).toContainText("请勿重复提交");
  await expect(warning).toBeInViewport();
  await expect(page.locator(".task-card")).toContainText("一只 E2E 小猫");
  await expect(page.locator(".task-card")).toContainText("已受理");
  await expect(page.locator(".task-card")).toContainText("费用待同步");
  await page.screenshot({ path: testInfo.outputPath("image-status-unavailable.png"), fullPage: true, animations: "disabled" });
  await expect(page.getByPlaceholder("描述你希望生成的画面")).toBeEmpty();
  state.failedPaths = [];
  await warning.getByRole("button", { name: "重新加载" }).click();
  await expect(page.locator(".task-card")).toContainText("已完成");
  await expect(warning).toHaveCount(0);
  expect(state.requests.filter((request) => request.method === "POST" && request.path.endsWith("/images/tasks"))).toHaveLength(1);
  expect(errors.filter((error) => !error.includes("503"))).toEqual([]);
});

test("admin billing and usage paths expose recharge/refund workflow surfaces", async ({ page }) => {
  test.skip(!useMockApi, "uses deterministic billing fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[0], "/admin/settlement/recharges");
  await expect(page).toHaveURL(url => url.pathname === "/admin/settlement/recharges");
  await expect(page.getByText("充值订单", { exact: true }).first()).toBeVisible();
  await page.goto("/admin/ai/usage");
  await expect(page.getByText("使用记录", { exact: true }).first()).toBeVisible();
  await page.goto("/admin/settlement/withdrawals");
  await expect(page.getByText("提现记录", { exact: true }).first()).toBeVisible();
  expect(state.requests.some((request) => request.path.includes("/admin/recharge-orders"))).toBe(true);
  expect(errors).toEqual([]);
});

test("refresh recovery, cross-tab logout, and permission changes are enforced by the router", async ({ page }) => {
  test.skip(!useMockApi, "uses deterministic session rotation fixtures; run with DAI_E2E_MOCK=1");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[3], "/customer/workbench", { expireNextUserInfo: true });
  await expect(page).toHaveURL(/\/customer\/workbench$/);
  expect(state.refreshCount).toBe(1);

  errors.splice(0);
  state.revoked = true;
  await page.evaluate(() => {
    localStorage.removeItem("dai:portal:userInfo");
    window.dispatchEvent(new StorageEvent("storage", { key: "dai:portal:userInfo", newValue: null, storageArea: localStorage }));
  });
  await page.reload();
  await expect(page).toHaveURL(/\/login\?redirect=%2Fcustomer%2Fworkbench$/);
  errors.splice(0);

  const permissionState = await loginAs(page, roles[2], "/tenant/overview/business");
  permissionState.permissionUserType = 4;
  await page.goto("/admin/dashboard");
  await expect(page).toHaveURL(/\/customer\/workbench$/);
  expect(errors).toEqual([]);
});

test.afterEach(async ({ page }, testInfo) => {
  await page.screenshot({ path: testInfo.outputPath("portal.png"), fullPage: true });
});

function readPostData(request: Request) {
  try {
    return request.postDataJSON?.() ?? null;
  } catch {
    return request.postData?.() ?? null;
  }
}

function userInfoFor(userType: PortalRole["userType"], username: string) {
  return {
    sub: `e2e-user-${userType}`,
    username,
    userType,
    tenantId: userType >= 3 ? "e2e-tenant" : "",
    tenantName: userType >= 3 ? "E2E Tenant" : "",
    mfaEnabled: false
  };
}

function invitationFixture() {
  return {
    code: "ABCD2345",
    tenantName: "E2E Tenant",
    customerSiteName: "示例工作区",
    description: "加入团队后即可使用 AI 服务。",
    status: "active",
    canRegister: true,
    message: "",
    legal: {
      termsUrl: "/legal/terms",
      termsVersion: "2026-07-19",
      privacyUrl: "/legal/privacy",
      privacyVersion: "2026-07-19"
    }
  };
}

function balanceFixture(state: MockState) {
  return {
    currency: "USD",
    totalUsd: state.balanceUsd,
    usedUsd: 0,
    remainingUsd: state.balanceUsd,
    availableUsd: state.balanceUsd,
    permanentUsd: state.balanceUsd,
    timedUsd: 0,
    outstandingDebtMicroUsd: 0,
    serviceState: "active",
    balanceLots: [{
      balanceLotId: "e2e-balance-lot",
      totalUsd: state.balanceUsd,
      remainingUsd: state.balanceUsd,
      createdAt: "2026-08-30T00:00:00Z",
      expiresAt: null,
      source: state.topupOrderCreated ? "微信充值" : "管理员充值"
    }]
  };
}

function topupConfigFixture() {
  return {
    enabled: true,
    currency: "USD",
    feeRateBp: 0,
    minMicroUsd: 1_000_000,
    maxMicroUsd: 100_000_000,
    validityDays: 30,
    packages: [{
      id: "e2e-package",
      name: "体验包",
      paymentAmountMinor: 500,
      paymentAmountMicroUsd: 5_000_000,
      giftAmountMicroUsd: 0,
      validityDays: 30,
      enabled: true,
      sortOrder: 1
    }]
  };
}

function topupOrderCreatedFixture() {
  return {
    orderId: "e2e-topup-order",
    codeUrl: "https://pay.example.test/e2e-topup-order",
    paymentCurrency: "USD",
    paymentAmountMinor: 500,
    grossAmountMicroUsd: 5_000_000,
    feeAmountMicroUsd: 0,
    giftAmountMicroUsd: 0,
    creditedAmountMicroUsd: 5_000_000,
    topupMode: "package",
    packageName: "体验包",
    status: "created",
    expiresAt: Date.now() + 600_000,
    balanceExpiresAt: null
  };
}

function topupOrderStatusFixture() {
  return {
    ...topupOrderCreatedFixture(),
    status: "paid",
    transactionId: "e2e-wechat-transaction",
    paidAt: Date.now()
  };
}

function tenantUserFixture(state: MockState) {
  return {
    userId: state.tenantUserCreated ? "e2e-new-user" : "e2e-end-user",
    tenantId: "e2e-tenant",
    tenantName: "E2E Tenant",
    username: state.tenantUserCreated ? "created-user" : "e2e-end-user",
    email: "user@example.com",
    phone: "",
    status: 1,
    credentialState: "active",
    balanceUsd: 3,
    createdTime: Date.parse("2026-08-30T00:00:00Z")
  };
}

function apiKeyGroupFixture() {
  return {
    id: "e2e-group",
    name: "默认分组",
    description: "E2E 可用分组",
    effective_user_multiplier: 1,
    status: "active"
  };
}

function apiKeyFixture() {
  return {
    id: "e2e-api-key",
    owner_type: "user",
    tenant_id: "e2e-tenant",
    user_id: "e2e-user-4",
    group_id: "e2e-group",
    last_four: "1234",
    name: "E2E Key",
    quota_limit_micro_usd: null,
    quota_used_micro_usd: 0,
    status: "active",
    expires_at: null,
    last_used_at: null,
    limit_policy: null,
    created_by: "e2e-user-4",
    created_at: Date.parse("2026-08-30T00:00:00Z"),
    updated_at: Date.parse("2026-08-30T00:00:00Z")
  };
}

function subscriptionPolicyFixture() {
  return {
    lifetime_max_purchases: null,
    period_type: "none",
    period_max_purchases: null,
    rolling_window_hours: null,
    calendar_unit: undefined,
    calendar_timezone: undefined,
    allow_advance_purchase: true,
    version: 1
  };
}

function subscriptionPlanFixture() {
  return {
    id: "e2e-plan",
    name: "成长套餐",
    description: "E2E 订阅套餐",
    price_micro_usd: 2_000_000,
    duration_days: 30,
    total_limit_micro_usd: 10_000_000,
    window_5h_limit_micro_usd: 5_000_000,
    window_7d_limit_micro_usd: null,
    sale_limit: null,
    sold_count: 0,
    available_count: null,
    sold_out: false,
    groups: [{ id: "e2e-group", name: "默认分组", quota_debit_multiplier: 1 }],
    purchase_policy: subscriptionPolicyFixture(),
    purchase_eligibility: { allowed: true, blocking_rules: [] }
  };
}

function subscriptionOrderFixture() {
  return {
    id: "e2e-sub-order",
    order_no: "E2E-SUB-0001",
    tenant_id: "e2e-tenant",
    user_id: "e2e-user-4",
    plan_id: "e2e-plan",
    plan_name: "成长套餐",
    price_micro_usd: 2_000_000,
    status: "paid",
    debit_reference: "e2e-debit",
    debited_at: "2026-08-30T00:00:00Z",
    subscription_id: "e2e-subscription",
    purchase_policy_version: 1,
    purchase_policy: subscriptionPolicyFixture(),
    paid_at: "2026-08-30T00:00:00Z",
    created_at: "2026-08-30T00:00:00Z",
    updated_at: "2026-08-30T00:00:00Z"
  };
}

function subscriptionFixture() {
  return {
    id: "e2e-subscription",
    tenant_id: "e2e-tenant",
    user_id: "e2e-user-4",
    plan_id: "e2e-plan",
    order_id: "e2e-sub-order",
    plan_name: "成长套餐",
    duration_days: 30,
    status: "active",
    activated_at: "2026-08-30T00:00:00Z",
    expires_at: "2026-09-29T00:00:00Z",
    total_limit_micro_usd: 10_000_000,
    total_used_micro_usd: 0,
    total_remaining_micro_usd: 10_000_000,
    window_5h: { limit_micro_usd: 5_000_000, used_micro_usd: 0, remaining_micro_usd: 5_000_000, reset_at: null },
    window_7d: { limit_micro_usd: null, used_micro_usd: 0, remaining_micro_usd: null, reset_at: null },
    groups: [{ id: "e2e-group", name: "默认分组", quota_debit_multiplier: 1 }],
    created_at: "2026-08-30T00:00:00Z",
    updated_at: "2026-08-30T00:00:00Z"
  };
}

function chatModelFixture() {
  return {
    group_id: "e2e-group",
    group_name: "默认分组",
    effective_user_multiplier: 1,
    billing_group_label: "默认分组",
    model_code: "e2e-chat-model",
    capability_type: "chat",
    default_api_format: "openai",
    available_api_formats: ["openai"],
    supports_stream: true,
    status: "active"
  };
}

function chatSessionFixture() {
  return {
    id: "e2e-chat-session",
    title: "新对话",
    model_code: "e2e-chat-model",
    group_id: "e2e-group",
    group_name: "默认分组",
    effective_user_multiplier: 1,
    billing_group_label: "默认分组",
    provider_api_format: "openai",
    selected_route_id: "e2e-route",
    status: "active",
    created_at: Date.parse("2026-08-30T00:00:00Z"),
    updated_at: Date.parse("2026-08-30T00:00:00Z")
  };
}

function imageModelFixture() {
  return {
    group_id: "e2e-group",
    group_name: "默认分组",
    effective_user_multiplier: 1,
    billing_group_label: "默认分组",
    model_code: "e2e-image-model",
    capability_type: "image",
    status: "active",
    max_output_count: 1,
    edit_max_output_count: 1
  };
}

function imageJobFixture(state: MockState) {
  return {
    id: "e2e-image-task",
    operation: "generation",
    group_id: "e2e-group",
    model_code: "e2e-image-model",
    prompt: "一只 E2E 小猫",
    status: state.imageTaskCreated ? "completed" : "pending",
    storage_policy: "temporary",
    raw_image_retained: false,
    size: "1024x1024",
    requested_output_count: 1,
    caller_charge_usd: 0.1,
    image_count: 0,
    inline_count: 0,
    url_count: 0,
    assets: [],
    created_at: Date.parse("2026-08-30T00:00:00Z"),
    completed_at: state.imageTaskCreated ? Date.parse("2026-08-30T00:00:01Z") : undefined
  };
}

function adminRechargeOrderFixture(state: MockState) {
  const refunded = state.adminRefunded;
  return {
    orderId: "e2e-refund-order",
    balanceOrderId: "e2e-balance-order",
    method: "online",
    targetType: "user",
    orderType: "online_user_topup",
    tenantId: "e2e-tenant",
    tenantName: "E2E Tenant",
    userId: "e2e-user-4",
    username: "e2e-customer",
    paidAmountMinor: 500,
    grossAmountMicroUsd: 5_000_000,
    feeAmountMicroUsd: 0,
    giftAmountMicroUsd: 0,
    creditedAmountMicroUsd: 5_000_000,
    tenantIncomeMicroUsd: 1_000_000,
    paymentStatus: "paid",
    fulfillmentStatus: refunded ? "reversed" : "credited",
    refundStatus: refunded ? "refunded" : "none",
    outTradeNo: "e2e-out-trade",
    transactionId: "e2e-wechat-tx",
    topupMode: "package",
    packageName: "体验包",
    channel: "wechat_native",
    note: "E2E 退款订单",
    createdAt: Date.parse("2026-08-30T00:00:00Z"),
    paidAt: Date.parse("2026-08-30T00:00:01Z"),
    paymentExpiresAt: null,
    balanceExpiresAt: null,
    credits: [{
      balanceOrderId: "e2e-balance-order",
      orderType: "online_user_topup",
      primary: true,
      creditAmountMicroUsd: 5_000_000,
      status: refunded ? "reversed" : "active",
      reversedAmountMicroUsd: refunded ? 5_000_000 : 0,
      lostAmountMicroUsd: 0,
      grantedAmountMicroUsd: 5_000_000,
      consumedAmountMicroUsd: 0,
      remainingAmountMicroUsd: refunded ? 0 : 5_000_000,
      lotId: "e2e-grant",
      lotStatus: refunded ? "revoked" : "available",
      refundAvailableMicroUsd: refunded ? 5_000_000 : 0,
      refundNonAvailableMicroUsd: 0,
      refundExpiredMicroUsd: 0,
      refundAccountDebitMicroUsd: refunded ? 5_000_000 : 0,
      refundBalanceAfterMicroUsd: refunded ? 0 : 5_000_000
    }, {
      balanceOrderId: "e2e-income",
      orderType: "user_topup_income",
      primary: false,
      creditAmountMicroUsd: 1_000_000,
      status: refunded ? "reversed" : "active",
      reversedAmountMicroUsd: refunded ? 1_000_000 : 0,
      lostAmountMicroUsd: 0,
      grantedAmountMicroUsd: 1_000_000,
      consumedAmountMicroUsd: 0,
      remainingAmountMicroUsd: refunded ? 0 : 1_000_000,
      lotId: "e2e-income-lot",
      lotStatus: refunded ? "revoked" : "available",
      refundAvailableMicroUsd: refunded ? 1_000_000 : 0,
      refundNonAvailableMicroUsd: 0,
      refundExpiredMicroUsd: 0,
      refundAccountDebitMicroUsd: refunded ? 1_000_000 : 0,
      refundBalanceAfterMicroUsd: refunded ? 0 : 1_000_000
    }],
    refund: refunded ? {
      refundId: "e2e-refund",
      method: "wechat",
      refundReference: "e2e-refund-reference",
      channelRefundId: "e2e-channel-refund",
      refundAmountMinor: 500,
      status: "completed",
      refundedAt: Date.parse("2026-08-30T00:01:00Z"),
      reason: "E2E 用户退款",
      note: "E2E 退款备注",
      operatorId: "e2e-super-admin",
      createdAt: Date.parse("2026-08-30T00:01:00Z")
    } : undefined
  };
}

function settlementAlerts(blocked: boolean) {
  const checkedAt = Date.now();
  const old = checkedAt - 26 * 3600_000;
  return {
    failedTransactions: [],
    settlement: {
      admissionOpen: !blocked, controlPaused: false, checkedAt,
      pendingCount: blocked ? 3 : 0, reviewCount: blocked ? 1 : 0,
      overdueCount: blocked ? 1 : 0, blockerTenants: blocked ? 2 : 0,
      oldestPendingSeconds: blocked ? 65 : 0, openTenantDueMicro: blocked ? 2000 : 0,
      openUserDueMicro: blocked ? 8500 : 0,
      blockers: blocked ? [
        { requestId: "review-old", tenantId: "org-A", status: "review", attempts: 10, createdTime: old, sealedTime: old },
        { requestId: "slow", tenantId: "org-B", status: "pending", attempts: 4, createdTime: checkedAt - 68000, sealedTime: checkedAt - 65000 }
      ] : []
    }
  };
}

test("settlement health keeps old blockers visible and distinguishes a failed check from recovery", async ({ page }, info) => {
  test.skip(!useMockApi, "Uses isolated settlement fixtures");
  const state = await loginAs(page, roles[0], "/admin/dashboard", {settlementBlocked:true});
  await expect(page).toHaveURL(/\/admin\/dashboard$/);
  await expect(page.getByText("全局暂停新请求")).toBeVisible();
  await page.getByRole("link", { name: "查看运维监控" }).click();
  const panel = page.getByRole("region", { name: "结算健康" });
  await expect(panel.getByText("1 分 5 秒")).toBeVisible();
  await expect(panel.getByText("$0.0085")).toBeVisible();
  await expect(panel.getByRole("link", { name: "review-old" })).toHaveAttribute("href", /admin\/ai\/usage\/review-old.*returnTo=/);
  await expect(panel.getByText("过账超时")).toBeVisible();
  await expect(panel).toContainText("所有租户暂时都不能发起新的计费请求");
  await panel.getByText("转交给同事",{exact:true}).click();
  await expect(panel.getByText(/可核对的请求编号/)).toContainText("review-old");
  await expect(panel.getByText(/可核对的请求编号/)).not.toContainText("org-A");
  await panel.getByText("转交给同事",{exact:true}).click();
  await page.screenshot({ path: info.outputPath("settlement-health.png"), animations: "disabled" });
  state.failedPaths = ["/api/v1/dashboard/alerts"];
  await panel.getByRole("button", { name: "检查结算" }).click();
  await expect(panel.getByText("状态未知")).toBeVisible();
  await expect(panel.getByText("允许新请求")).toHaveCount(0);
  state.failedPaths = [];
  state.settlementBlocked = false;
  await panel.getByRole("button", { name: "重试" }).click();
  await expect(panel.getByText("允许新请求")).toBeVisible();
  await expect(panel.getByText("review-old")).toHaveCount(0);
});

function overviewBucket(key: string) {
  return {
    key, requests: 120, errors: 2, token_samples: 118, avg_total_ms: 290, input_tokens: 12_000,
    output_tokens: 1_200, total_tokens: 13_200, user_charged_micro: 1_200_000, user_refunded_micro: 100_000
  };
}

test.describe("customer calendar reporting", () => {
  test.use({ timezoneId: "Asia/Shanghai" });
  test("covers all seven local days, net refunds and filtered drilldown", async ({ page }, info) => {
    test.skip(!useMockApi, "Uses an isolated calendar");
    await page.clock.setFixedTime(new Date("2026-12-27T16:00:00+08:00"));
    await loginAs(page, roles[3], "/customer/workbench");
    await expect(page).toHaveURL(/workbench$/);
    const reads: URL[] = [];
    await page.route("**/api/v2/usage-overview?*", async route => {
      reads.push(new URL(route.request().url()));
      const days = [10, 20, 15, 5, 10, 20, 40].map((n, i) => ({
        ...overviewBucket("2026-12-" + (i + 21)), requests: n, token_samples: n, input_tokens: n * 100,
        output_tokens: n * 10, total_tokens: n * 110, user_charged_micro: n * 10_000, user_refunded_micro: i === 1 ? 100_000 : 0
      }));
      const models = [400000, 200000, 140000, 120000, 80000, 50000, 40000, 30000].map((amount, i) => ({
        ...overviewBucket("model-" + (i + 1)), user_charged_micro: amount, user_refunded_micro: 0
      }));
      await fulfillJson(route, { total: overviewBucket(""), days, models, users: [], sources: [] });
    });
    await page.getByRole("button", { name: "用量与费用" }).click();
    await expect(page.getByText("其他模型", { exact: true })).toBeVisible();
    await expect(page.getByText("$1.10", { exact: true })).toBeVisible();
    await expect(page.getByText("12/27 · $0.40", { exact: true })).toBeVisible();
    expect(reads[0].searchParams.get("time_zone")).toBe("Asia/Shanghai");
    expect(reads[0].searchParams.get("from")).toBe("2026-12-20T16:00:00.000Z");
    expect(reads[0].searchParams.get("to")).toBe("2026-12-27T16:00:00.000Z");
    await page.getByRole("combobox", { name: "请求来源" }).selectOption("web_chat");
    await expect.poll(() => reads.at(-1)?.searchParams.get("source")).toBe("web_chat");
    await page.getByRole("button", { name: "Token", exact: true }).click();
    await page.getByRole("button", { name: /2026-12-22，2,200/ }).click();
    await expect(page.getByText("12/22 · $0.10")).toBeVisible();
    await page.screenshot({ path: info.outputPath("usage-overview.png"), animations: "disabled" });
    const summary = page.waitForRequest("**/api/v2/request-summary?*");
    await page.getByRole("button", { name: "当日记录" }).click();
    const params = new URL((await summary).url()).searchParams;
    expect(params.get("from")).toBe("2026-12-21T16:00:00.000Z");
    expect(params.get("to")).toBe("2026-12-22T16:00:00.000Z");
    expect(params.get("source")).toBe("web_chat");
    const filtered = page.waitForRequest(req => new URL(req.url()).pathname === "/api/v2/request-summary" && new URL(req.url()).searchParams.get("model") === "another-model");
    await page.getByLabel("模型 ID", {exact:true}).fill("another-model");
    await page.getByRole("button",{name:"查询",exact:true}).click();
    await filtered;
    await page.goBack();
    await expect(page).toHaveURL(/\/customer\/usage\/overview$/);
    await page.getByRole("combobox", { name: "请求来源" }).selectOption("web_chat");
    await page.getByRole("button", { name: "Token", exact: true }).click();
    await page.getByRole("button", { name: /2026-12-22，2,200/ }).click();
    const fresh = page.waitForRequest("**/api/v2/request-summary?*");
    await page.getByRole("button", { name: "当日记录" }).click();
    const again = new URL((await fresh).url()).searchParams;
    expect(again.get("from")).toBe(params.get("from"));
    expect(again.get("source")).toBe("web_chat");
    expect(again.has("model")).toBe(false);
    await expect(page.getByLabel("模型 ID",{exact:true})).toHaveValue("");
  });
});

function fixtureFor(path: string, method: string, state: MockState): unknown {
  if (path === "/api/v2/usage-overview") {
    const base = { ...overviewBucket(""), tenant_net_micro: 880000 };
    return {
      total: base, days: [], models: [{ ...base, key: "model-1" }],
      users: [{ ...base, user_name: "客户", key: "user-1" }], sources: [{ ...base, key: "web_chat" }]
    };
  }
  if (path === "/api/v1/dashboard/alerts") return settlementAlerts(!!state.settlementBlocked);
  if (path === "/api/v1/admin/proxy-nodes" || path === "/api/v1/admin/modules") return [];
  if (path === "/api/v1/system/status") return {
    timestamp: Date.now(), db:{status:"ok"}, redis:{status:"ok"},
    health:{total_tracked:1,open_count:0,half_open_count:0,records:[]}
  };
  if (path === "/api/v1/admin/overview/snapshot") {
    return {
      meta: { view: "dashboard", date_from: 0, date_to: 0, generated_at: 0 },
      summary: {
        total_requests: 10, successful_requests: 10, failed_requests: 0, total_tokens: 100,
        total_prompt_tokens: 80, total_completion_tokens: 20, cache_read_tokens: 0, cache_write_tokens: 0,
        active_tenants: 1, active_users: 1, active_accounts: 1, new_tenants: 0, new_users: 0,
        total_catalog_base_usd: 1, total_tenant_payable_usd: 2, total_user_charged_usd: 3,
        net_tenant_payable_usd: 2, net_user_charged_usd: 3, total_tenant_refunded_usd: 0, total_user_refunded_usd: 0,
        gross_margin_usd: 1, avg_request_total_ms: 100, p95_request_total_ms: 120,
        avg_first_response_byte_ms: 50, p95_first_response_byte_ms: 60
      },
      trends: [{
        date: "2026-09-20", request_count: 10, success_count: 10, failed_count: 0, total_tokens: 100,
        prompt_tokens: 80, completion_tokens: 20, cache_read_tokens: 0, cache_write_tokens: 0,
        catalog_base_usd: 1, tenant_payable_usd: 2, user_charged_usd: 3,
        avg_latency_ms: 100, avg_request_total_ms: 100, avg_first_response_byte_ms: 50
      }],
      accounts: [], models: [], tenants: [], users: []
    } satisfies OverviewSnapshot;
  }
  if (path === "/api/v1/customer/portal-brand") return { siteName: "D-AI", faviconPath: "" };
  if (path.includes("topup-config")) return topupConfigFixture();
  if (path === "/api/v1/tenant/balance-ledger") {
    return {
      items: [
        {
          txnId: "e2e-ledger-1",
          txnType: "topup_income",
          currency: "USD",
          amountMicroUsd: 5_000_000,
          balanceAfterMicroUsd: 15_000_000,
          note: "用户充值入账",
          createdAt: Date.parse("2026-09-05T02:20:00Z")
        },
        {
          txnId: "e2e-ledger-2",
          txnType: "consumption",
          currency: "USD",
          amountMicroUsd: -4_200_000,
          balanceAfterMicroUsd: 10_000_000,
          note: "AI 服务消费",
          createdAt: Date.parse("2026-09-05T01:55:00Z")
        }
      ],
      total: 2,
      page: 1,
      size: 8
    };
  }
  if (path.includes("balance")) return balanceFixture(state);
  if (path.endsWith("/subscriptions/current")) return null;
  if (path === "/api/v1/tenants/analytics/overview") {
    return {
      endUserCount: 12,
      inviteCodeCount: 2,
      userDeductionUsd: 86.4,
      userTotalBalanceUsd: 142.8,
      lowBalanceUserCount: state.lowBalanceUserCount ?? 0,
      activeUserCount: 9,
      userConsumptionCount: 184,
      settlementIncomeMicroUsd: 120_000_000
    };
  }
  if (path === "/api/v1/tenants/analytics/app-consumption") {
    return [
      { clientId: "api_key", clientName: "API 调用", amountUsd: 52.4, percentage: "60.6" },
      { clientId: "web_chat", clientName: "网页对话", amountUsd: 25.2, percentage: "29.2" },
      { clientId: "web_image", clientName: "网页生图", amountUsd: 8.8, percentage: "10.2" }
    ];
  }
  if (path === "/api/v1/tenants/analytics/user-consumption") {
    return [
      { userId: "e2e-end-user", username: "e2e-end-user", amountUsd: 32.8, transactionCount: 81, percentage: "38.0" },
      { userId: "e2e-user-2", username: "growth-user", amountUsd: 18.4, transactionCount: 42, percentage: "21.3" }
    ];
  }
  if (path === "/api/v1/tenants/me/dashboard/summary") {
    return {
      total_requests: 186,
      successful_requests: 181,
      failed_requests: 5,
      total_tokens: 2_840_000,
      total_prompt_tokens: 1_920_000,
      total_completion_tokens: 920_000,
      total_catalog_base_usd: 64.5,
      total_tenant_payable_usd: 71.2,
      total_retail_base_usd: 96.8,
      total_user_payable_usd: 92.1,
      total_user_charged_usd: 86.4,
      total_user_refunded_usd: 0.4, total_tenant_refunded_usd: 0.2,
      net_user_charged_usd: 86, net_tenant_payable_usd: 71,
      avg_latency_ms: 640
    };
  }
  if (path === "/api/v1/tenants/me/dashboard/top-models") {
    return {
      items: [
        { model_code: "gpt-5-mini", request_count: 92, total_tokens: 1_320_000, total_tenant_payable_usd: 38.4, net_tenant_payable_usd: 38.2 },
        { model_code: "claude-sonnet", request_count: 54, total_tokens: 940_000, total_tenant_payable_usd: 21.6, net_tenant_payable_usd: 21.6 },
        { model_code: "gemini-2.5-pro", request_count: 40, total_tokens: 580_000, total_tenant_payable_usd: 11.2, net_tenant_payable_usd: 11.2 }
      ],
      total: 3
    };
  }
  if (path === "/api/v1/tenants/me/usage-logs") {
    return {
      records: [
        {
          id: "e2e-usage-1",
          request_id: "e2e-request-1",
          tenant_id: "e2e-tenant",
          user_id: "e2e-end-user",
          username: "e2e-end-user",
          model_code: "gpt-5-mini",
          request_source: "api_key",
          request_status: "success",
          billing_status: "settled",
          billing_status_label: "已结算",
          billing_source: "payg",
          user_charged_usd: 0.42,
          tenant_payable_usd: 0.36,
          user_payable_usd: 0.42,
          retail_base_usd: 0.42,
          total_tokens: 4800,
          prompt_tokens: 3200,
          completion_tokens: 1600,
          created_at: Date.parse("2026-09-05T02:35:00Z")
        }
      ],
      stats: {
        total_requests: 186,
        success_count: 181,
        failed_count: 5,
        total_tokens: 2_840_000,
        total_catalog_base_usd: 64.5,
        total_tenant_payable_usd: 71.2,
        total_user_charged_usd: 86.4,
        avg_latency_ms: 640,
        avg_request_total_ms: 720,
        avg_first_response_byte_ms: 280
      },
      total: 186
    };
  }
  if (path.includes("dashboard/summary")) return { total_requests: 0, success_requests: 0, failed_requests: 0, total_tokens: 0, total_amount_usd: 0, avg_latency_ms: 0, total_tenant_payable_usd: 0, total_user_charged_usd: 0 };
  if (path.includes("summary") && path.includes("usage")) return { total_requests: 0, success_requests: 0, failed_requests: 0, total_tokens: 0, total_amount_usd: 0, avg_latency_ms: 0 };
  if (path.includes("public/invitations")) return invitationFixture();
  if (path.startsWith("/runtime/")) return runtimeFixture(path, method, state);
  if (path.includes("/models") || path.includes("/sessions") || path.includes("/api-keys") || path.includes("/groups") || path.includes("subscription") || path.includes("usage") || path.includes("tasks") || path.includes("users") || path.includes("tenants") || path.includes("recharge") || path.includes("orders") || path.includes("ledger") || path.includes("announcements") || path.includes("audit")) {
    return { items: [], total: 0, page: 1, size: 20, included: [], records: [], unreadCount: 0 };
  }
  if (method === "DELETE") return { deleted: true };
  return { success: true, items: [], total: 0 };
}

function runtimeFixture(path: string, method: string, state: MockState): unknown {
  if (path.includes("messages:stream")) return "event: done\ndata: [DONE]\n\n";
  if (path.endsWith("/images/models")) return { data: [imageModelFixture()] };
  if (path.endsWith("/images/tasks") && method === "POST") {
    state.imageTaskCreated = true;
    return { data: { task_id: "e2e-image-task", status: "pending" } };
  }
  if (path.endsWith("/images/tasks/e2e-image-task")) return { data: imageJobFixture(state) };
  if (path.includes("/tasks") && !path.includes("/images")) return { data: { items: [], has_more: false } };
  return { data: [] };
}

function escapeRegExp(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

for (const role of [roles[0], roles[2], roles[3]]) {
  test(`request ledger ${role.theme}: separates interruption, error and actual fees`, async ({ page }, testInfo) => {
    test.skip(!useMockApi, "Controlled billing evidence fixture; never issue production refunds");
    const errors = watchBrowserErrors(page);
    const path = role.theme === "admin" ? "/admin/ai/usage" : role.theme === "tenant" ? "/tenant/ai/usage" : "/customer/usage";
    await loginAs(page, role);
    const row = { request_id: "request-ledger-demo", created_at: "2026-09-14T08:00:00Z", tenant_id: "tenant-demo", user_id: "user-demo", model: "gpt-5.6-sol", source: "api_key", end_reason: "client_interrupted", delivery: "disconnected", stream: true, http_status: 200, first_token_ms: 1240, total_ms: 61000, tokens: { total: 61110, protocol: "openai_chat", input: 60880, output: 230, cache_read: 3330, cache_write: null, reasoning: null }, is_error: false, execution_available: true, diagnostics_available: true, charge: { state: "posted", reason: "reported_usage_before_disconnect", source: "payg", tenant_due_micro: 35559, tenant_charged_micro: 35559, user_due_micro: 44449, user_charged_micro: 44449, subscription_used_micro: 0, api_key_used_micro: 44449 } };
    Object.assign(row, {
      profile: { tenant_name: "星河科技", user_name: "张小明", requested_model: "gpt-5.6-sol", group_name_snapshot: "标准服务组", group_id: "group-demo", api_key_name: "生产应用", api_key_id: "key-demo", api_key_last_four: "3a8f", key_owner_type: "user", effective_user_multiplier_snapshot: 0.3, group_default_user_multiplier_snapshot: 0.5 },
      ...(role.theme === "admin" ? { admin_context: { upstream_account_name: "OpenAI 主账号", provider_code: "openai", upstream_model: "gpt-5.6-sol", resolved_logical_model: "gpt-5.6-sol", request_setup_ms: 16, final_attempt_header_ms: 850, first_response_byte_ms: 1240, response_tail_ms: 24 } } : {}),
      pricing: { retail_price: { TokenPriceTiers: [{ up_to_input_tokens: null, input_per_token: 0.000005, output_per_token: 0.00003, cache_read_per_token: 0.0000005, cache_write_per_token: 0.00000625 }] }, user_multiplier: 0.3, ...(role.theme !== "customer" ? { tenant_multiplier: 0.27 } : {}) }
    });
    const failed = { ...row, request_id: "request-ledger-error", is_error: true, end_reason: "request_error", error: { origin: "upstream", stage: "execute", code: "stream_idle_timeout", message: "上游流响应超时" }, charge: { ...row.charge, state: "waived", reason: "request_error_waived", user_charged_micro: 0, tenant_charged_micro: 0, user_due_micro: 0, tenant_due_micro: 0, api_key_used_micro: 0 } };
    await page.route("**/api/v2/**", route => {
      const endpoint = new URL(route.request().url()).pathname;
      if (endpoint === "/api/v2/request-summary") return fulfillJson(route, { requests: 2, errors: 1, interruptions: 1, input_tokens: 121760, output_tokens: 460, total_tokens: 122220, token_samples: 2, cache_read_tokens: 6660, cache_write_tokens: 0, avg_total_ms: 61000, avg_first_token_ms: 1240, timing_samples: 2, first_token_samples: 2, user_charged_micro: 44449, tenant_charged_micro: 35559, user_refunded_micro: 0, tenant_refunded_micro: 0 });
      if (endpoint.endsWith("/request-ledger-demo")) return fulfillJson(route, row);
      if (endpoint.endsWith("/request-ledger-error")) return fulfillJson(route, failed);
      return fulfillJson(route, { records: endpoint === "/api/v2/request-errors" ? [failed] : [row] });
    });
    await page.goto(path);
    await expect(page.getByText("gpt-5.6-sol", { exact: true })).toBeVisible();
    await expect(page.getByText("失败阶段", { exact: false })).toHaveCount(0);
    await expect(page.getByText("成功率", { exact: false })).toHaveCount(0);
    await expect(page.getByRole("columnheader", { name: "结果", exact: true })).toHaveCount(0);
    await expect(page.getByRole("tab", { name: "费用明细", exact: true })).toHaveCount(0);
    await expect(page.getByText("生产应用", { exact: true })).toBeVisible();
    if (role.theme !== "customer") {
      await expect(page.getByText("租户实际扣款", { exact: true })).toBeVisible();
      await expect(page.getByText("用户实际扣款", { exact: true })).toBeVisible();
    } else await expect(page.getByText("租户实际扣款", { exact: true })).toHaveCount(0);
    const detailAction = page.getByRole("button",{name:"查看详情",exact:true});
    const bounds = await detailAction.boundingBox();
    expect(bounds).toBeTruthy();
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(page.viewportSize()!.width);
    expect(await page.evaluate(() => document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
    await page.screenshot({ path: testInfo.outputPath(`records-${role.theme}.png`), fullPage: true, animations: "disabled" });
    if (role.theme === "admin") {
      const advanced = page.getByRole("button", {name:/高级筛选/});
      await expect(advanced).toHaveAttribute("aria-expanded","false");
      await expect(page.getByLabel("模型 ID", {exact:true})).toBeHidden();
      await advanced.click();
      await expect(page.getByLabel("模型 ID", {exact:true})).toBeVisible();
      await advanced.click();
      for (const [label,param,value] of [
        ["结算待复核","settlement_filter","review"],
        ["未发往上游","upstream_attempt","not_attempted"],
        ["退回对账","settlement_filter","refunded"],
        ["已扣款且交付中断","settlement_filter","charged_interrupted"]
      ]) {
        const list = page.waitForRequest(req => new URL(req.url()).pathname === "/api/v2/billing/settlements" && new URL(req.url()).searchParams.get(param) === value);
        const summary = page.waitForRequest(req => new URL(req.url()).pathname === "/api/v2/request-summary" && new URL(req.url()).searchParams.get(param) === value);
        await page.getByRole("tab",{name:label,exact:true}).click();
        const [listed, counted] = await Promise.all([list,summary]);
        if (value === "refunded") {
          for (const req of [listed, counted]) expect(new URL(req.url()).searchParams.get("time_basis")).toBe("refunded_at");
        }
        await expect(page.getByRole("button",{name: value === "refunded" ? "查看原请求" : "查看详情",exact:true})).toBeVisible();
      }
      await page.screenshot({path:testInfo.outputPath("records-interrupted.png"),animations:"disabled"});
      await page.getByRole("tab",{name:"请求记录",exact:true}).click();
    } else {
      await expect(page.getByRole("tab",{name:"结算待复核",exact:true})).toHaveCount(0);
    }
    await page.getByRole("button", { name: "查看详情", exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}/request-ledger-demo`));
    await expect(page.getByText("客户端连接中断，仅结算取消前已报告用量", { exact: true })).toBeVisible();
    await expect(page.locator(".ds-drawer")).toHaveCount(0);
    await page.reload();
    await expect(page.getByRole("heading", { name: "请求概览", exact: true })).toBeVisible();
    await page.screenshot({ path: testInfo.outputPath(`detail-${role.theme}.png`), fullPage: true, animations: "disabled" });
    await page.getByRole("button", { name: "返回列表", exact: true }).click();
    await page.getByRole("tab", { name: "错误请求", exact: true }).click();
    await expect(page.getByText("上游流响应超时", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "查看详情", exact: true }).click();
    await expect(page.getByRole("heading", { name: "错误与诊断", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "返回列表", exact: true }).click();
    await expect(page.getByRole("tab", { name: "错误请求", exact: true })).toHaveAttribute("aria-selected", "true");
    expect(errors).toEqual([]);
  });
}

for (const role of roles) {
  test.describe("Responsive navigation", () => {
    // Opaque content-page previews reject the worker-blocking hook. This is
    // the same harness as content-pages.spec.ts, keeping the iframe sandbox.
    if (role.userType === 4) test.use({ serviceWorkers: "allow" });
    test(`responsive page inventory for role ${role.userType}`, async ({ page, isMobile }, info) => {
      test.skip(!useMockApi, 'Responsive audit uses fixtures and never submits production operations');
      test.setTimeout(240_000);
      const { readFile, writeFile } = await import('node:fs/promises');
      const { inspectResponsiveLayout } = await import('./responsive-layout');
      const manifest = JSON.parse(await readFile('e2e/fixtures/production-responsive-routes.json', 'utf8')) as { routes: Record<string, string[]> };
      await loginAs(page, role);
      const registered = manifest.routes[String(role.userType)];
      const navigation = await page.locator('.ds-sidebar a[href]').evaluateAll(links => links.map(link => link.getAttribute('href')!));
      const paths = [...new Set([...registered, ...navigation.filter(path => !registered.some(known => known === path || known.startsWith(path + '/')))])];
      const sizes = isMobile ? [{ width: 390, height: 700 }, { width: 320, height: 568 }, { width: 844, height: 390 }] : [{ width: 1280, height: 600 }, { width: 1024, height: 600 }, { width: 1440, height: 900 }];
      const results: Array<Record<string, unknown>> = [];
      const issues: Array<Record<string, unknown>> = [];
      for (const size of sizes) {
        await page.setViewportSize(size);
        for (const path of paths) {
          const errors: string[] = [];
          const onError = (e: Error) => errors.push(e.message);
          page.on('pageerror', onError);
          try {
            await page.goto(path, { waitUntil: 'networkidle' });
            await expect(page.locator('.ds-app-shell__content')).toBeVisible();
            expect(new URL(page.url()).pathname).toBe(path);
            expect((await page.locator('.ds-app-shell__content').innerText()).trim().length).toBeGreaterThan(10);
            const geometry = await inspectResponsiveLayout(page);
            const record = { path, ...size, ...geometry, errors };
            results.push(record);
            if (size === sizes[0] && ['/admin/dashboard', '/admin/system-modules', '/customer/account/topup', '/customer/workbench/library', '/tenant/workbench/assistants'].includes(path)) {
              await page.screenshot({ path: info.outputPath(`checked-${path.replace(/\W/g, '-')}-${size.width}.png`), animations: 'disabled' });
            }
            if (geometry.horizontalOverflow || geometry.clippedControls.length || geometry.crushedScrollers.length || errors.length) {
              issues.push(record);
              await page.screenshot({ path: info.outputPath(`${path.replace(/\W/g, '-')}-${size.width}x${size.height}.png`) });
            }
          } catch (error) {
            const record = { path, ...size, error: String(error).slice(0, 300) };results.push(record);issues.push(record);
          } finally { page.off('pageerror', onError); }
        }
      }
      await writeFile(info.outputPath('responsive-audit.json'), JSON.stringify({ role: role.userType, results, issues }, null, 2));
      expect(issues, JSON.stringify(issues, null, 2)).toEqual([]);
    });
  });
}

test('responsive chat keeps history readable with a long draft', async ({ page }) => {
  test.skip(!useMockApi, 'Uses isolated chat fixtures');
  await loginAs(page, roles[3], '/customer/workbench/chat');
  await page.getByPlaceholder('输入消息，Enter 发送，Shift + Enter 换行').fill('这里是尚未发送的长消息。\n'.repeat(20));
  for (const size of [{width:1280,height:600},{width:1024,height:600},{width:390,height:700},{width:844,height:390}]) {
    await page.setViewportSize(size);
    await expect.poll(() => page.locator('.message-list').evaluate(el => el.getBoundingClientRect().height)).toBeGreaterThanOrEqual(200);
    const send = page.getByRole('button', {name:'发送消息'});
    await send.scrollIntoViewIfNeeded();
    await expect(send).toBeInViewport({ratio:1});
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true);
  }
});

test('responsive tenant form keeps its fields and footer inside the viewport', async ({ page, isMobile }, info) => {
  test.skip(!useMockApi, 'Uses isolated tenant fixtures');
  const {expectInsideViewport}=await import('./responsive-layout');
  await loginAs(page, roles[2], '/tenant/users/directory');
  await page.setViewportSize(isMobile ? {width:320,height:568} : {width:844,height:390});
  await page.getByRole('button', {name:'创建用户',exact:true}).first().click();
  const dialog = page.getByRole('dialog', {name:'创建终端用户'});
  await expectInsideViewport(page,dialog);
  await expectInsideViewport(page,dialog.getByRole('button', {name:'创建',exact:true}));
  await page.screenshot({path:info.outputPath('tenant-form-fit.png'),animations:'disabled'});
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  await dialog.getByLabel('用户名').fill('responsive-form');
  await dialog.getByRole('button', {name:'取消',exact:true}).click();
  await expect(dialog).toBeHidden();
});

test('responsive navigation restores labels on mobile and hides closed links from focus', async ({ page }) => {
  test.skip(!useMockApi, 'Uses isolated navigation fixtures');
  await page.setViewportSize({width:1280,height:600});
  await loginAs(page, roles[3]);
  await page.getByRole('button',{name:'收起侧栏',exact:true}).click();
  await page.setViewportSize({width:390,height:700});
  await expect(page.locator('.ds-app-shell__sidebar')).toHaveAttribute('inert','');
  await page.getByRole('button',{name:'打开导航',exact:true}).click();
  await expect(page.locator('.ds-sidebar.is-collapsed')).toHaveCount(0);
  await expect(page.locator('.ds-sidebar').getByText('AI 对话',{exact:true})).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.locator('.ds-app-shell__sidebar')).toHaveAttribute('inert','');
  await page.setViewportSize({width:1280,height:600});
  await expect(page.locator('.ds-sidebar.is-collapsed')).toHaveCount(1);
});

test('responsive public pages keep forms and legal navigation reachable', async ({ page, isMobile }, info) => {
  test.skip(!useMockApi, 'Uses isolated public fixtures');
  test.setTimeout(90000);
  await installMockApi(page, roles[3]);
  const {inspectResponsiveLayout}=await import('./responsive-layout');
  const paths=['/login','/register/ABCD2345','/activate#token=responsive-test-token','/legal/privacy','/legal/terms','/legal/cookies','/legal/acceptable-use'];
  const sizes=isMobile?[{width:320,height:568},{width:390,height:700}]:[{width:1280,height:600},{width:844,height:390}];
  for(const size of sizes){
    await page.setViewportSize(size);
    for(const path of paths){
      await page.goto(path,{waitUntil:'networkidle'});
      const geometry=await inspectResponsiveLayout(page);
      expect(geometry.horizontalOverflow,`${path} ${size.width}`).toBe(false);
      expect(geometry.clippedControls,`${path} ${size.width}`).toEqual([]);
    }
  }
  await page.screenshot({path:info.outputPath('public-page.png')});
});

test('responsive date range popup fits phone and landscape windows', async ({page,isMobile},info) => {
  test.skip(!useMockApi, 'Uses isolated usage fixtures');
  await loginAs(page,roles[3],'/customer/usage');
  await page.setViewportSize(isMobile?{width:320,height:568}:{width:844,height:390});
  await page.getByRole('button',{name:'自定义',exact:true}).click();
  await page.getByRole('combobox',{name:'开始时间',exact:true}).click();
  const popup=page.locator('.el-picker__popper:visible');
  await expect(popup).toBeVisible();
  const dates=popup.locator('.el-date-range-picker__content.is-left td.available:not(.prev-month):not(.next-month)');
  await dates.nth(0).click();
  await dates.nth(1).click();
  await page.screenshot({path:info.outputPath('date-range.png'),animations:'disabled'});
  await expect.poll(async () => { const r=await popup.boundingBox(); const size=page.viewportSize()!; return !!r && r.x>=-1 && r.y>=-1 && r.x+r.width<=size.width+1 && r.y+r.height<=size.height+1; }).toBe(true);
  const confirm=popup.locator('.el-picker-panel__footer button').last();
  await confirm.scrollIntoViewIfNeeded();
  await expect(confirm).toBeInViewport({ratio:1});
  await expect(confirm).toBeEnabled();
  await confirm.click();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=document.documentElement.clientWidth+1)).toBe(true);
  await page.keyboard.press('Escape');
});
test("tenant custom reporting reuses the selected interval in usage records", async ({ page }, info) => {
  test.skip(!useMockApi, "Uses scoped local reporting fixtures");
  const requests: URL[] = [];
  page.on("request", request => {
    const url = new URL(request.url());
    if (url.pathname === "/api/v2/usage-overview") requests.push(url);
  });
  await loginAs(page, roles[2], "/tenant/overview/business");
  const custom = page.getByRole("group",{name:"AI 工作台分析窗口"}).getByRole("button",{name:"自定义",exact:true});
  await expect(custom).toBeEnabled();
  await custom.click();
  await page.getByRole("combobox",{name:"开始时间",exact:true}).click();
  const popup=page.locator(".el-picker__popper:visible");
  const dates=popup.locator(".el-date-range-picker__content.is-left td.available:not(.prev-month):not(.next-month)");
  await dates.nth(0).click();
  await dates.nth(1).click();
  expect(requests).toHaveLength(1);
  const confirm=popup.locator(".el-picker-panel__footer button").last();
  await confirm.scrollIntoViewIfNeeded();
  await confirm.click();
  await expect.poll(()=>requests.length).toBe(2);
  const chosen = requests[1].searchParams;
  const records = page.getByRole("button",{name:"查看本期记录",exact:true});
  await expect(records).toBeEnabled();
  await page.screenshot({path:info.outputPath("tenant-custom.png"),animations:"disabled"});
  const pending = page.waitForRequest("**/api/v2/request-summary?*");
  await records.click();
  const summary = new URL((await pending).url()).searchParams;
  for(const key of ["from","to"]) expect(summary.get(key)).toBe(chosen.get(key));
  await expect(page).toHaveURL(/\/tenant\/ai\/usage\?from=/);
  await expect(page.getByRole("button",{name:"自定义",exact:true})).toHaveAttribute("aria-pressed","true");
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
});

// Customer support uses an ordinary read of the existing scoped record.
// No clipboard or request leaves this fixture.
for (const role of [roles[0],roles[1],roles[2]]) {
  test(`support desk checks a usage number without a date for role ${role.userType}`, async ({page},info)=>{
    test.skip(!useMockApi,"Isolated support fixtures only");
    const errors=watchBrowserErrors(page);
    await page.addInitScript(()=>{
      Object.defineProperty(navigator,"clipboard",{configurable:true,value:{
        writeText:async(text:string)=>{document.documentElement.setAttribute("data-test-clipboard",text);}
      }});
    });
    const state=await loginAs(page,role,role.defaultPath);
    const customerCase = {
      request_id:"case-891", created_at:"2026-09-14T08:00:00Z", tenant_id:"private-tenant",user_id:"private-user",
      model:"书写助手",source:"web_chat",stream:true,http_status:200,execution_available:true,diagnostics_available:true,
      is_error:false,delivery:"disconnected",end_reason:"client_interrupted",upstream_attempted:true,first_token_ms:330,total_ms:8450,
      tokens:{total:632,input:500,output:132,cache_read:0,cache_write:0,reasoning:0},
      profile:{user_name:"小蓝",tenant_name:"星河空间",api_key_name:"private-contact",requested_model:"书写助手"},
      charge:{state:"posted",reason:"reported_usage_before_disconnect",source:"payg",user_charged_micro:2572,user_due_micro:2572,
        tenant_charged_micro:1543,tenant_due_micro:1543,subscription_used_micro:0,api_key_used_micro:0,refund_reason:"private-note"}
    };
    const seen:string[] = [];
    await page.route("**/api/v2/billing/settlements/**",route=>{
      const request = route.request();
      seen.push(request.method()+" "+new URL(request.url()).pathname);
      return fulfillJson(route,customerCase);
    });
    const lookup=page.getByRole("region",{name:"客户查单"});
    await expect(lookup).toBeVisible();
    const field=lookup.getByLabel("客户提供的请求编号");
    await field.fill("sk-should-never-leave-browser");
    await lookup.getByRole("button",{name:"查询费用"}).click();
    await expect(lookup.getByRole("alert")).toContainText("请勿粘贴密钥");
    expect(seen).toEqual([]);
    await field.fill("请求编号：case-891");
    await page.screenshot({path:info.outputPath("lookup-"+role.userType+".png"),animations:"disabled"});
    await field.press("Enter");
    const summary=page.getByRole("region",{name:"本次使用结论"});
    await expect(summary).toContainText("结果传输中断");
    await expect(summary).toContainText("已扣 $0.002572");
    await expect(summary).toContainText("已扣 $0.001543");
    await summary.getByRole("button",{name:"复制回复"}).click();
    await expect(summary.getByRole("status")).toContainText("尚未发送");
    const copied=await page.locator("html").getAttribute("data-test-clipboard");
    expect(copied).toContain("传输中途断开");
    expect(copied).toContain("$0.002572");
    expect(copied).not.toMatch(/private|0\.001543|星河空间|小蓝|case-891/);
    expect(seen).toEqual(["GET /api/v2/billing/settlements/case-891"]);
    expect(state.requests.some(r=>r.path.includes("should-never-leave-browser"))).toBe(false);
    expect(state.requests.some(r=>r.path.includes("diagnostic-grants"))).toBe(false);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
    await page.screenshot({path:info.outputPath("resolution-"+role.userType+".png"),animations:"disabled"});
    customerCase.charge.state="refunded";
    await page.getByRole("button",{name:"刷新记录",exact:true}).click();
    await expect(summary).toContainText("已退回账户余额 $0.002572");
    await expect(summary.getByRole("button",{name:"复制回复"})).toBeVisible();
    expect(seen.filter(p=>p.startsWith("POST"))).toEqual([]);
    await page.getByRole("button",{name:role.userType===3?"返回业务概览":"返回仪表盘"}).click();
    await expect(lookup).toBeVisible();
    expect(errors).toEqual([]);
  });
}
test("support lookup recovers from a missing record without exposing diagnostic text", async({page})=>{
  test.skip(!useMockApi,"Fixture only");
  await loginAs(page,roles[0],"/admin/dashboard");
  await page.route("**/api/v2/billing/settlements/not-found",route=>fulfillJson(route,{detail:"private service detail",status:404},404));
  await page.getByLabel("客户提供的请求编号").fill("not-found");
  await page.getByRole("button",{name:"查询费用",exact:true}).click();
  await expect(page.getByText(/没有找到可查看的使用记录/)).toBeVisible();
  await expect(page.getByText(/private service detail/)).toHaveCount(0);
  await page.getByRole("button",{name:"按时间查找",exact:true}).click();
  await expect(page).toHaveURL(/\/admin\/ai\/usage\?lookup=1$/);
  await expect(page.getByRole("tab",{name:"客户查单"})).toHaveAttribute("aria-selected","true");
});

for(const role of [roles[0],roles[2]]) {
  test(`customer lookup by name includes failed calls and returns to the same results for role ${role.userType}`,async({page},info)=>{
    test.skip(!useMockApi,"Local support fixtures only");
    await loginAs(page,role,role.defaultPath);
    let counts=0;
    const queries:URLSearchParams[]=[];
    await page.route("**/api/v2/request-summary?*",route=>{
      counts++;
      return fulfillJson(route,{requests:5});
    });
    const record={
      request_id:"recent-case",created_at:new Date(Date.now()-3600_000).toISOString(),
      user_id:"customer-1",tenant_id:"work-group", model:"文案助手", source:"web_chat",execution_available:true,
      is_error:true,upstream_attempted:false,delivery:"complete",end_reason:"request_error",
      error:{code:"insufficient_balance",stage:"balance_gate",reason:"user_balance",message:"independent internal reason"},
      profile:{tenant_name:"星河空间",user_name:"小蓝"},tokens:{},
      charge:{state:"waived",source:"payg",user_charged_micro:0,tenant_charged_micro:0,reason:"request_error_waived"}
    };
    await page.route("**/api/v2/billing/settlements?*",route=>{
      queries.push(new URL(route.request().url()).searchParams);
      return fulfillJson(route,{records:[record,{...record,request_id:"paid-case",model:"邮件助手",is_error:false,error:undefined,
        delivery:"disconnected",end_reason:"client_interrupted", charge:{...record.charge,state:"posted",user_charged_micro:4200}}]});
    });
    await page.route("**/api/v2/billing/settlements/recent-case",route=>fulfillJson(route,record));
    await page.getByRole("link",{name:/没有编号/}).click();
    await expect(page.getByRole("tab",{name:"客户查单"})).toHaveAttribute("aria-selected","true");
    await expect(page.getByText("账户余额不足",{exact:true})).toBeVisible();
    await expect(page.getByText("已扣 $0.0042",{exact:true})).toBeVisible();
    expect(Date.parse(queries[0].get("to")!)-Date.parse(queries[0].get("from")!)).toBe(7*86400_000);
    await page.getByLabel("用户名",{exact:true}).fill("小蓝");
    await page.getByRole("button",{name:"查询",exact:true}).click();
    await expect.poll(()=>queries.at(-1)?.get("user_name")).toBe("小蓝");
    await page.getByRole("button",{name:"查看详情",exact:true}).first().click();
    const summary=page.getByRole("region",{name:"本次使用结论"});
    await expect(summary).toContainText("未扣费");
    await expect(summary).not.toContainText("independent internal reason");
    await page.getByRole("button",{name:"返回列表",exact:true}).click();
    await expect(page.getByLabel("用户名",{exact:true})).toHaveValue("小蓝");
    await expect(page.getByText("账户余额不足",{exact:true})).toBeVisible();
    expect(counts).toBe(0);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
    if (info.project.name === "mobile-chrome") {
      const results = page.getByRole("list", { name: "客户使用记录" });
      await expect(results).toContainText("结果传输中断");
      await expect(results).toContainText("已扣 $0.0042");
      expect(await results.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true);
      await results.scrollIntoViewIfNeeded();
    }
    await page.screenshot({path:info.outputPath("customer-finder-"+role.userType+".png"),animations:"disabled"});
  });
}

test("tenant account help keeps a single customer across top-ups, usage and return navigation", async ({ page }, info) => {
  test.skip(!useMockApi, "uses local tenant fixtures");
  const errors = watchBrowserErrors(page);
  const state = await loginAs(page, roles[2], "/tenant/users/directory");
  await expect(page.getByRole("button", {name:"详情", exact:true})).toBeVisible();
  const user = { ...tenantUserFixture(state), username:"小蓝", balanceUsd:12.117 };
  const usage = {
    request_id:"user-lookup-1",user_id:user.userId,tenant_id:user.tenantId,model:"文案助手",
    source:"web_chat",created_at:new Date(Date.now()-3600_000).toISOString(),
    execution_available:true,delivery:"interrupted",end_reason:"client_interrupted",
    profile:{user_name:user.username},tokens:{},stream:true,charge:{
      state:"posted",source:"payg",reason:"reported_usage_before_disconnect",
      user_charged_micro:5300,tenant_charged_micro:2700,subscription_used_micro:0,api_key_used_micro:0
    }
  };
  const queries: URLSearchParams[] = [];
  await page.route("**/api/v1/users?*",route=>{
    const params = new URL(route.request().url()).searchParams;
    queries.push(params);
    return fulfillJson(route,{items:[user],total:1,page:1,size:1});
  });
  await page.route("**/api/v1/account/recharge-records?*",route=>{
    const params = new URL(route.request().url()).searchParams;
    queries.push(params);
    const receipt = {userId:user.userId,username:user.username,orderId:"customer-credit-1",status:"active",
      orderType:"online_user_topup",amountUsd:10,paidAmountMinor:1000, createdTime:Date.now()-86400_000};
    const similar = {...receipt,userId:"unrelated-id",username:"小蓝2",orderId:"unrelated-receipt"};
    const items = params.get("userId")===user.userId ? [receipt] : [similar,receipt];
    return fulfillJson(route,{items,total:items.length,page:1,size:8});
  });
  await page.route("**/api/v2/request-summary?*",route=>{
    queries.push(new URL(route.request().url()).searchParams);
    return fulfillJson(route,{requests:8,errors:1,interruptions:1,user_charged_micro:405300,user_refunded_micro:400000});
  });
  await page.route("**/api/v2/billing/settlements?*",route=>{
    queries.push(new URL(route.request().url()).searchParams);
    return fulfillJson(route,{records:[usage]});
  });
  await page.route("**/api/v2/billing/settlements/user-lookup-1",route=>fulfillJson(route,usage));
  await page.route("**/api/v1/tenants/me/groups",route=>fulfillJson(route,{items:[
    {id:"disabled",name:"已停用分组",status:"disabled",user_default_visible:true,default_user_multiplier:1},
    {id:"active",name:"日常写作",status:"active",user_default_visible:true,default_user_multiplier:1}
  ],total:2}));
  await page.getByRole("button",{name:"详情",exact:true}).click();
  await expect(page).toHaveURL(/\/tenant\/users\/directory\/e2e-end-user$/);
  await expect(page.getByRole("heading",{name:user.username,exact:true})).toBeVisible();
  await expect(page.getByText("customer-credit-1",{exact:true})).toBeVisible();
  await expect(page.getByText("unrelated-receipt",{exact:true})).toHaveCount(0);
  expect(queries).toHaveLength(4);
  expect(queries.every(q=> (q.get("userId") ?? q.get("user_id"))===user.userId && !q.has("username"))).toBe(true);
  expect(queries.some(q=>q.get("size")==="1" && q.get("page")==="1")).toBe(true);
  await expect(page.getByText("$0.0053",{exact:true})).toBeVisible();
  await expect(page.getByText("日常写作",{exact:true})).toBeVisible();
  await expect(page.getByText("已停用分组",{exact:true})).toHaveCount(0);
  await expect(page.getByText("重置密码",{exact:true})).not.toBeVisible();
  await page.screenshot({path:info.outputPath("account-help.png"),animations:"disabled"});
  await page.getByRole("button",{name:"查充值和使用"}).click();
  await page.getByRole("link",{name:"查看使用详情"}).click();
  await expect(page.getByRole("region",{name:"本次使用结论"})).toContainText("已扣 $0.0053");
  await page.getByRole("button",{name:"返回用户详情"}).click();
  await expect(page.getByRole("heading",{name:user.username,exact:true})).toBeVisible();
  await expect(page.getByText("customer-credit-1",{exact:true})).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth <= innerWidth+1)).toBe(true);
  expect(errors).toEqual([]);
});

test("tenant account help makes unavailable checks explicit and never reports empty or healthy by default",async({page})=>{
  test.skip(!useMockApi, "uses local tenant fixtures");
  await loginAs(page,roles[2],"/tenant/users/directory");
  for(const route of ["**/api/v1/account/recharge-records?*","**/api/v2/request-summary?*","**/api/v1/tenants/me/groups"]) {
    await page.route(route,r=>fulfillJson(r,{detail:"internal unavailable"},503),{times:1});
  }
  await page.route("**/api/v1/tenants/me/users/*/limit-policies",r=>fulfillJson(r,{items:[],total:0}));
  await page.getByRole("button",{name:"详情",exact:true}).click();
  await expect(page.getByText("充值记录待核实",{exact:true})).toBeVisible();
  await expect(page.getByText("使用记录待核实",{exact:true})).toBeVisible();
  await expect(page.getByText("分组权限待核实",{exact:true}).last()).toBeVisible();
  await expect(page.getByText(/已检查的项目未见异常|暂无充值记录|internal unavailable|没有已开放的分组/)).toHaveCount(0);
  await page.route("**/api/v2/request-summary?*",r=>fulfillJson(r,{requests:0,errors:0,interruptions:0,user_charged_micro:0,user_refunded_micro:0}));
  await page.route("**/api/v2/billing/settlements?*",r=>fulfillJson(r,{records:[]}));
  await page.route("**/api/v1/account/recharge-records?*",r=>fulfillJson(r,{items:[],page:1,size:8,total:0}));
  await page.getByRole("button",{name:"刷新数据"}).click();
  await expect(page.getByText("暂无充值记录",{exact:true}).last()).toBeVisible();
  await expect(page.getByText("没有已开放的分组",{exact:true}).first()).toBeVisible();
  await expect(page.getByText("充值记录待核实",{exact:true})).toHaveCount(0);
});

test("tenant group review explains default access and exact pricing before saving and rechecking", async ({page}, info) => {
  test.skip(!useMockApi, "Uses simulated groups only");
  const errors=watchBrowserErrors(page);
  await loginAs(page,roles[2],"/tenant/users/directory");
  const group={id:"group-1",name:"日常写作",status:"active",user_default_visible:true,default_user_multiplier:1.5};
  let bound=true;
  let rate:number | undefined=2;
  const writes:string[]=[];
  const path="**/api/v1/tenants/me/users/e2e-end-user/groups";
  await page.route("**/api/v1/tenants/me/groups",r=>fulfillJson(r,{items:[group],total:1}));
  await page.route(path,r=>fulfillJson(r,{items:bound ? [{group_id:group.id,multiplier_override:rate}] : [],total:bound ? 1:0}));
  await page.route(path+"/group-1",r=>{
    const method=r.request().method();
    writes.push(method);
    bound=method==="PUT";
    rate=bound ? r.request().postDataJSON().multiplier_override : undefined;
    return fulfillJson(r,{deleted:true});
  });
  await page.getByRole("button",{name:"详情",exact:true}).click();
  await page.getByRole("region",{name:"用户核对"}).getByRole("button",{name:"分组策略"}).click();
  const dialog=page.getByRole("dialog",{name:/分组策略 · e2e-end-user/});
  const edit=dialog.getByRole("button",{name:"调整日常写作"});
  await edit.click();
  const save=dialog.getByRole("button",{name:"确认保存"});
  await expect(save).toBeDisabled();
  await dialog.getByRole("radio",{name:/跟随分组默认设置/}).check();
  await expect(dialog).toContainText("仍可使用该分组");
  await expect(dialog).toContainText("原来的专属倍率 ×2 会一并清除");
  await expect(dialog).toContainText("保存后 · 已开放 · ×1.5");
  await dialog.getByRole("button",{name:"取消修改"}).click();
  expect(writes).toEqual([]);
  await edit.click();
  const input=dialog.getByLabel("用户扣费倍率");
  await input.fill("0.00001");
  await expect(save).toBeDisabled();
  await expect(dialog).toContainText("最多四位小数");
  await input.fill("0");
  await expect(dialog).toContainText("租户仍可能承担费用");
  await input.fill("1.25");
  await expect(dialog).toContainText("按此倍率计算为 $1.25");
  expect(writes).toEqual([]);
  await page.screenshot({path:info.outputPath("group-effect.png"),animations:"disabled"});
  await save.click();
  await expect(edit).toBeVisible();
  expect(writes).toEqual(["PUT"]);
  expect(rate).toBe(1.25);
  await expect(dialog).toContainText("已开放 · ×1.25");
  await edit.click();
  await dialog.getByRole("radio",{name:/跟随分组默认设置/}).check();
  await save.click();
  await expect(edit).toBeVisible();
  expect(writes).toEqual(["PUT","DELETE"]);
  await expect(dialog).toContainText("跟随默认");
  await dialog.getByRole("button",{name:"关闭",exact:true}).click();
  await expect(dialog).not.toBeVisible();
  await expect(page.getByText(/默认策略 · 用户扣费倍率 ×1.5/)).toBeVisible();
  expect(errors).toEqual([]);
});

test("tenant group review blocks stale permissions and only re-reads after an uncertain save",async({page})=>{
  test.skip(!useMockApi,"Uses simulated group permissions only");
  await loginAs(page,roles[2],"/tenant/users/directory");
  const group={id:"demo",name:"翻译",status:"active",user_default_visible:false,default_user_multiplier:1};
  let bound=false;
  let writes=0;
  const path="**/api/v1/tenants/me/users/e2e-end-user/groups";
  await page.route("**/api/v1/tenants/me/groups",r=>fulfillJson(r,{items:[group],total:1}));
  await page.route(path,r=>fulfillJson(r,{items:bound ? [{group_id:"demo"}]:[],total:bound?1:0}));
  await page.route(path+"/demo",r=>{
    writes++;
    bound=true;
    return r.abort("failed");
  });
  await page.getByRole("button",{name:"分组策略",exact:true}).click();
  const dialog=page.getByRole("dialog",{name:/分组策略 · e2e-end-user/});
  const edit=dialog.getByRole("button",{name:"调整翻译"});
  const save=dialog.getByRole("button",{name:"确认保存"});
  const bind=dialog.getByRole("radio",{name:/单独开放，跟随默认倍率/});
  await edit.click();
  await expect(dialog).toContainText("用户将无法通过该分组使用模型");
  await bind.check();
  group.default_user_multiplier=1.2;
  await save.click();
  await expect(dialog).toContainText("本次没有提交");
  expect(writes).toBe(0);
  await dialog.getByRole("button",{name:"重新读取"}).click();
  await edit.click();
  await bind.check();
  await expect(dialog).toContainText("保存后 · 已开放 · ×1.2");
  await save.click();
  await expect(dialog).toContainText("暂时无法确认保存结果");
  await expect(save).toHaveCount(0);
  await dialog.getByRole("button",{name:"重新读取"}).click();
  await expect(dialog).toContainText("已开放 · ×1.2");
  expect(writes).toBe(1);
});

test("tenant profile edit only patches the note after a failed limit read",async({page})=>{
  test.skip(!useMockApi,"Simulated account only");
  await loginAs(page,roles[2],"/tenant/users/directory");
  const writes: unknown[]=[];
  let broken=false;
  await page.route("**/api/v1/tenants/me/users/e2e-end-user/limit-policies",r=>{
    if (r.request().method()==="PUT") writes.push("unexpected policy change");
    return broken ? fulfillJson(r,{detail:"database exception"},503) : fulfillJson(r,{items:[],total:0});
  });
  await page.route("**/api/v1/users/e2e-end-user",r=>{
    writes.push(r.request().postDataJSON());
    return fulfillJson(r,{message:"ok"});
  });
  await page.getByRole("button",{name:"详情",exact:true}).click();
  await page.getByText("账号资料与管理",{exact:true}).click();
  broken=true;
  await page.getByRole("button",{name:"编辑用户"}).click();
  const dialog=page.getByRole("dialog",{name:/编辑用户 · e2e-end-user/});
  await expect(dialog).toContainText("原有上限会保留");
  await expect(dialog).not.toContainText("database exception");
  await dialog.getByLabel("内部备注").fill("只改备注");
  broken=false;
  await dialog.getByRole("button",{name:"仅保存资料"}).click();
  await expect(dialog).not.toBeVisible();
  expect(writes).toEqual([{internalNote:"只改备注"}]);
});

test("operator returns usage credit only after reviewing a fresh charge and entering a reason",async({page},info)=>{
  test.skip(!useMockApi,"Never issue a real refund");
  await loginAs(page,roles[0],roles[0].defaultPath);
  let reads=0;
  const actions:unknown[]=[];
  const receipt={
    request_id:"fee-1",model:"表格分析",source:"web_chat",created_at:new Date(Date.now()-60000).toISOString(),
    user_id:"user",tenant_id:"tenant",profile:{user_name:"小蓝",tenant_name:"星河空间"},
    delivery:"disconnected",tokens:{},execution_available:true,is_error:false,
    charge:{state:"posted",source:"payg",reason:"reported_usage_before_disconnect",
      user_charged_micro:5500,user_due_micro:5500,tenant_charged_micro:1500,tenant_due_micro:1500,subscription_used_micro:0,api_key_used_micro:5500}
  };
  await page.route("**/api/v2/billing/settlements/fee-1",route=>{
    reads++;
    return fulfillJson(route,actions.length?{...receipt,charge:{...receipt.charge,state:"refunded",refunded_at:new Date().toISOString(),refund_reason:"已与用户核实中断",refund_operator:"operator"}}:receipt);
  });
  await page.route("**/api/v2/billing/settlements/fee-1/refund",route=>{
    actions.push(route.request().postDataJSON());
    return fulfillJson(route,{refunded:true});
  });
  await page.goto("/admin/ai/usage/fee-1");
  const start=page.getByRole("button",{name:"核对退回金额"});
  await start.click();
  const dialog=page.getByRole("dialog",{name:"核对本次使用费"});
  const confirm=dialog.getByRole("button",{name:"确认整笔退回"});
  await expect(confirm).toBeDisabled();
  await expect(dialog).toContainText("用户 · 小蓝");
  await expect(dialog).toContainText("$0.0055");
  await expect(dialog).toContainText("租户 · 星河空间");
  await expect(dialog).toContainText("$0.0015");
  await expect(dialog).toContainText("不会向支付渠道打款");
  await expect(dialog).toContainText("退回原因会显示在退款记录里");
  await dialog.getByRole("button",{name:"取消"}).click();
  await expect(dialog).toBeHidden();
  expect(actions).toHaveLength(0);
  await start.click();
  await dialog.getByLabel("退回原因").fill(" 已与用户核实中断 ");
  await expect(confirm).toBeEnabled();
  await page.screenshot({path:info.outputPath("usage-credit-check.png"),animations:"disabled"});
  await confirm.click();
  await expect(page.getByRole("region",{name:"本次使用结论"})).toContainText("已退回账户余额");
  await expect(start).toHaveCount(0);
  await expect(page.getByRole("heading",{name:"退款记录",exact:true})).toBeVisible();
  expect(actions).toEqual([{reason:"已与用户核实中断"}]);
  expect(reads).toBe(3);
});

test("customer usage lists pending fees without claiming a zero charge", async ({page})=>{
  test.skip(!useMockApi,"Simulated customer usage only");
  await loginAs(page,roles[3],roles[3].defaultPath);
  await page.route("**/api/v2/requests?*",route=>fulfillJson(route,{records:[{
    request_id:"not-final",created_at:new Date().toISOString(),model:"试用模型",profile:{},tokens:{},
    charge:{state:"pending",source:"payg",user_charged_micro:0,user_due_micro:5300}
  }]}));
  await page.goto("/customer/usage");
  const table=page.getByRole("table",{name:"数据表格"});
  await expect(table).toContainText("结算处理中");
  await expect(table).toContainText("扣款待确认");
  await expect(table).not.toContainText("实扣 $0");
  await expect(table.getByRole("button",{name:"复制请求编号"})).toBeVisible();
});

test("usage fee with conflicting due and debit amounts is non-actionable until rechecked", async ({page}) => {
  test.skip(!useMockApi,"Never issue a real refund");
  await loginAs(page,roles[0],roles[0].defaultPath);
  let reads=0;
  await page.route("**/api/v2/billing/settlements/fee-review",route=>{
    reads++;
    const amount=reads===1?20:0;
    return fulfillJson(route,{request_id:"fee-review",created_at:"2026-12-23T00:00:00Z",tenant_id:"t",user_id:"u",
      model:"文案助手",profile:{},tokens:{},delivery:"complete",execution_available:true,is_error:false,
      charge:{state:"posted",source:"payg",user_charged_micro:0,user_due_micro:amount,
        tenant_due_micro:0,tenant_charged_micro:0,subscription_used_micro:0,api_key_used_micro:0}});
  });
  await page.goto("/admin/ai/usage/fee-review");
  await expect(page.getByText(/金额不一致，请先刷新核对/)).toBeVisible();
  await expect(page.getByRole("region",{name:"本次使用结论"})).toContainText("金额待核实");
  await expect(page.getByRole("button",{name:"核对退回金额"})).toHaveCount(0);
  await page.getByRole("button",{name:"核对最新状态"}).click();
  await expect.poll(()=>reads).toBe(2);
  await expect(page.getByRole("region",{name:"本次使用结论"})).toBeVisible();
  await expect(page.getByRole("region",{name:"使用费退回"})).toHaveCount(0);
});

for (const mode of ["stale","uncertain"] as const) {
  test(`usage credit recovery never blindly retries an operation after ${mode} state`,async({page})=>{
    test.skip(!useMockApi,"Never issue a real refund");
    await loginAs(page,roles[0],roles[0].defaultPath);
    let reads=0,posts=0;
    await page.route("**/api/v2/billing/settlements/fee-check",route=>{
      reads++;
      const state=(mode==="stale"?reads>1:posts>0)?"refunded":"posted";
      return fulfillJson(route,{request_id:"fee-check",created_at:"2026-12-23T00:00:00Z",tenant_id:"t",user_id:"u",
        model:"文案助手",profile:{},tokens:{},delivery:"complete",execution_available:true,is_error:false,
        charge:{state,source:"subscription",user_due_micro:0,user_charged_micro:0,tenant_due_micro:30,tenant_charged_micro:30,subscription_used_micro:50,api_key_used_micro:50}});
    });
    await page.route("**/api/v2/billing/settlements/fee-check/refund",route=>{
      posts++;
      return route.abort("failed");
    });
    await page.goto("/admin/ai/usage/fee-check");
    await page.getByRole("button",{name:"核对退回金额"}).click();
    const dialog=page.getByRole("dialog",{name:"核对本次使用费"});
    await expect(dialog).toContainText("已结束的订阅限额周期不会重开");
    await dialog.getByLabel("退回原因").fill("核对使用费");
    await dialog.getByRole("button",{name:"确认整笔退回"}).click();
    await expect(dialog.getByRole("alert")).toContainText(mode==="stale"?"无需重复操作":"暂时无法确认");
    await expect(dialog.getByRole("button",{name:"确认整笔退回"})).toHaveCount(0);
    await dialog.getByRole("button",{name:"核对最新状态"}).click();
    await expect(page.getByRole("region",{name:"本次使用结论"})).toContainText("订阅用量已退回");
    expect(posts).toBe(mode==="stale"?0:1);
    expect(reads).toBe(3);
  });
}

test("refund reconciliation keeps the same window across ledgers and opens only the original records", async ({ page }, info) => {
  test.skip(!useMockApi, "Simulated historical refunds only");
  const state = await loginAs(page, roles[1], roles[1].defaultPath);
  state.adminRefunded = true;
  const original = new Date();
  original.setDate(original.getDate()-2);
  const returned = new Date(original);
  returned.setDate(original.getDate()+1);
  const charge = {
    state: "refunded", source: "payg", reason: "reported_usage", user_charged_micro: 5500, user_due_micro: 5500,
    tenant_charged_micro: 1700, tenant_due_micro: 1700, subscription_used_micro: 0, api_key_used_micro: 5500,
    posted_at: original.toISOString(), refunded_at: returned.toISOString(), refund_reason: "已核对原请求",
  };
  const usage = {
    request_id: "demo-refund-id-83", created_at: original.toISOString(), model: "表格分析", charge,
    user_id: "user", tenant_id: "tenant", profile: { user_name: "小蓝", tenant_name: "星河空间" },
    delivery: "complete", tokens: {}, execution_available: false, is_error: false, source: "web_chat",
  };
  let usageWindow: URLSearchParams | undefined;
  const mutations: string[] = [];
  page.on("request", req => {
    if (req.method() !== "GET" && /billing\/settlements|admin\/recharge/.test(req.url())) mutations.push(req.url());
  });
  await page.route("**/api/v2/requests?*", r => fulfillJson(r,{records:[]}));
  await page.route("**/api/v2/request-summary?*", r => fulfillJson(r, {
    requests: 1, tenant_refunded_micro: 1700, user_refunded_micro: 5500, subscription_refunded_micro: 0, key_refunded_micro: 5500,
  }));
  await page.route("**/api/v2/billing/settlements?*", r => {
    usageWindow = new URL(r.request().url()).searchParams;
    return fulfillJson(r,{records: usageWindow.get("time_basis") === "refunded_at" ? [usage] : []});
  });
  await page.route("**/api/v2/billing/settlements/demo-refund-id-83", r => fulfillJson(r,usage));
  let window: URLSearchParams | undefined;
  let fail = false;
  const receipt = {
    orderId: "e2e-refund-order", refundId: "e2e-refund", method: "wechat", refundAmountMinor: 500,
    refundReference: "e2e-refund-reference", channelRefundId: "e2e-channel-refund",
    targetType: "user", username: "小蓝", tenantName: "星河空间", paidAt: original.getTime(),
    recordedAt: Date.now(), refundedAt: returned.getTime()
  };
  await page.route("**/api/v1/admin/recharge-refunds?*", r => {
    window = new URL(r.request().url()).searchParams;
    if (fail) return fulfillJson(r, { detail: "private" }, 503);
    return fulfillJson(r,{ total: 1, totalMinor: 500, wechatMinor: 500, offlineMinor: 0, items: [receipt] });
  });
  await page.route("**/api/v1/admin/recharge-orders/e2e-refund-order", r => {
    const order = adminRechargeOrderFixture(state);
    return fulfillJson(r,{...order, paidAt: receipt.paidAt, refund: {...order.refund, refundedAt: receipt.refundedAt, createdAt: receipt.recordedAt}});
  });
  await page.goto("/admin/ai/usage");
  await page.getByRole("tab",{name:"退回对账"}).click();
  await page.getByRole("button",{name:"昨天",exact:true}).click();
  await page.getByRole("button",{name:"按原请求时间"}).click();
  await expect(page.getByText("当前范围没有使用费退回")).toBeVisible();
  await page.getByRole("button",{name:"按退回时间"}).click();
  const open = page.getByRole("button",{name:"查看原请求",exact:true});
  await expect(open).toBeVisible();
  await expect(page.getByText("用户余额 $0.005500",{exact:true})).toBeVisible();
  await expect(page.getByText("租户余额 $0.001700",{exact:true})).toBeVisible();
  await expect(page.getByText("密钥额度 $0.005500",{exact:true})).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath("refund-usage.png"),fullPage:true,animations:"disabled"});
  await open.click();
  await expect(page.getByText("已核对原请求",{exact:true})).toBeVisible();
  await page.getByRole("button",{name:"返回列表",exact:true}).click();
  await expect(open).toBeVisible();
  await expect(page.getByRole("button",{name:"昨天",exact:true})).toHaveAttribute("aria-pressed","true");
  await page.getByRole("link",{name:"核对同期充值退款"}).click();
  const orderButton = page.getByRole("button",{name:"查看原单",exact:true});
  await expect(orderButton).toBeVisible();
  expect(Number(window!.get("timeFrom"))).toBe(Date.parse(usageWindow!.get("from")!));
  expect(Number(window!.get("timeTo"))).toBe(Date.parse(usageWindow!.get("to")!));
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath("refund-recharge.png"),fullPage:true,animations:"disabled"});
  await orderButton.click();
  const drawer = page.getByRole("dialog",{name:"充值订单详情"});
  await expect(drawer.getByText("登记时间",{exact:true})).toBeVisible();
  await expect(drawer).toContainText("e2e-refund-reference");
  await expect(drawer.getByRole("button",{name:"登记已完成退款"})).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(drawer).toBeHidden();
  fail = true;
  await page.getByLabel("搜索退款凭证或原单").fill("e2e-refund-reference");
  await page.getByLabel("搜索退款凭证或原单").press("Enter");
  await expect(page.getByText("暂时无法读取退款明细", {exact:false})).toBeVisible();
  await expect(orderButton).toHaveCount(0);
  fail = false;
  await page.getByRole("button",{ name: "重试", exact:true }).click();
  await expect(orderButton).toBeVisible();
  expect(window!.get("keyword")).toBe("e2e-refund-reference");
  await page.getByRole("link",{name:"核对同期使用费退回"}).click();
  await expect(open).toBeVisible();
  expect(mutations).toEqual([]);
});

for (const role of [roles[1], roles[2]]) {
  test("read-only user access check for " + role.theme, async ({ page }, info) => {
    test.skip(!useMockApi, "controlled operator and model fixtures only");
    const errors = watchBrowserErrors(page);
    const admin = role.userType === 2;
    const state = await loginAs(page, role, role.defaultPath);
    const user = { ...tenantUserFixture(state), username: "小蓝", tenantName: "星河空间", balanceUsd: 0 };
    if (!admin) {
      await page.route("**/api/v1/tenants/me/groups", r => fulfillJson(r, {items:["日常写作","专业团队"].map((name,i) => ({id:"g"+(i+1),name,status:"active",user_default_visible:true,default_user_multiplier:1})),total:2}));
      await page.route("**/api/v2/request-summary?*",r=>fulfillJson(r,{requests:0,errors:0,interruptions:0,user_charged_micro:0,user_refunded_micro:0}));
      await page.route("**/api/v2/billing/settlements?*",r=>fulfillJson(r,{records:[]}));
    }
    await page.route("**/api/v1/users?*", route => fulfillJson(route, { items: [user], total: 1, page: 1, size: 20 }));
    const path = admin ? "/api/v1/admin/tenants/e2e-tenant/users/e2e-end-user/access-check" : "/api/v1/tenants/me/users/e2e-end-user/access-check";
    const methods: string[] = [];
    let failed = false;
    await page.route("**" + path + "?*", route => {
      methods.push(route.request().method());
      const query = new URL(route.request().url()).searchParams;
      const kind = query.get("kind");
      const model = query.get("model") || (kind === "image" ? "画图模型" : "写作助手");
      const group = query.get("group_id") || "g1";
      if (failed) return fulfillJson(route, { detail: "private-sql-error" }, 503);
      const priceMissing = model === "未定价模型";
      return fulfillJson(route, {
        tenant_id: user.tenantId, user_id: user.userId, checked_at: new Date().toISOString(),
        kind, model, group_id: group, models: ["写作助手", "翻译助手"],
        groups: [{id:"g1",name:"日常写作"},{id:"g2",name:"专业团队"}],
        checks: [
          {key:"tenant",state:"ok",message:"已启用，未发现访问限制。"},
          {key:"account",state:"ok",message:"已启用，未发现访问限制。"},
          {key:"activation",state:"ok",message:"已完成激活。"},
          {key:"billing",state:"ok",message:"平台结算正在接收新请求。"},
          {key:"tenant_balance",state:"ok",message:"租户有可用余额。"},
          {key:"plan",state:"ok",message:kind==="chat" ? "当前分组在套餐内，总额度和限额周期均有余量。" : "异步生图按余额计费，不占用订阅额度。"},
          {key:"user_balance",state:kind==="chat"?"ok":"action",message:kind==="chat" ? "个人余额为零，当前分组可用订阅额度。" : "当前需按余额计费，个人余额为零。请核对充值或套餐覆盖。"},
          {key:"groups",state:"ok",message:group === "g1" ? "可使用分组「日常写作」。" : "可使用分组「专业团队」。"},
          {key:"model",state:priceMissing?"action":"ok",message:priceMissing?"工作台没有列出此模型，请核对分组、模型名称与价格。":"工作台可见，已匹配模型和接入方式。"},
          {key:"price",state:priceMissing?"action":"ok",message:priceMissing?"缺少完整的销售或结算价格。请核对该分组绑定的价格表。":"存在同时配置销售价和结算价的线路。"},
          ...(priceMissing ? [] : [{key:"line",state:group==="g1"?"ok":"unknown",message:group==="g1"?"至少一条已定价线路当前未发现限制。":"暂时查不到，请稍后重新检查。"}]),
        ]
      });
    });
    await page.goto(admin ? "/admin/organization/users" : "/tenant/users/directory/e2e-end-user");
    await page.getByRole("button", {name:"开通检查", exact:true}).click();
    const panel = page.getByRole("dialog", {name:"开通检查"});
    await expect(panel).toContainText("当前分组可用订阅额度");
    await expect(panel).toContainText("当前配置未发现异常");
    await panel.getByLabel("用户分组").selectOption("g2");
    await expect(panel).toContainText("1 项暂时查不到");
    await expect(panel).toContainText("专业团队");
    const model = panel.getByLabel("检查模型");
    await model.selectOption("翻译助手");
    await expect(panel).toContainText("1 项暂时查不到");
    await panel.getByRole("button", {name:"手动输入"}).click();
    await model.fill("未定价模型");
    await expect(panel).not.toContainText("1 项暂时查不到");
    await model.press("Enter");
    await expect(panel).toContainText("缺少完整的销售或结算价格");
    await expect(panel.getByRole("link", {name:admin?"检查平台价格":"检查模型价格"})).toHaveAttribute("href",admin?"/admin/ai/upstreams/pricing":"/tenant/ai/models/prices");
    expect(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBe(true);
    await page.screenshot({path:info.outputPath("access-price.png"),animations:"disabled",scale:"css"});
    await panel.getByRole("tab",{name:"工作台生图"}).click();
    await expect(panel).toContainText("个人余额为零。请核对充值");
    await expect(model).toHaveValue("画图模型");
    failed = true;
    await panel.getByRole("button",{name:"重新检查"}).click();
    await expect(panel).toContainText("暂时无法核对这位用户");
    await expect(panel).not.toContainText("private-sql-error");
    await expect(panel).not.toContainText("个人余额为零");
    failed = false;
    await panel.getByRole("button",{name:"重试"}).click();
    await expect(panel).toContainText("不占用订阅额度");
    await panel.getByRole("button",{name:"关闭",exact:true}).click();
    expect(methods).toEqual(Array(7).fill("GET"));
    expect(state.requests.filter(item => /^\/(v1|runtime)\//.test(item.path) && item.method === "POST")).toEqual([]);
    expect(errors.filter(error => !error.startsWith("console: Failed to load resource: the server responded with a status of 503"))).toEqual([]);
  });
}
