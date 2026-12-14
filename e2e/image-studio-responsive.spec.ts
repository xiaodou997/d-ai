import { expect, test, type Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';

const taskID = '11111111-1111-4111-8111-111111111111';
const imagePath = `/runtime/v1/images/tasks/${taskID}/assets/0`;
const imageBytes = await readFile('apps/portal/public/brand/lanmiao-cat.webp');

async function openStudio(page: Page, role: number) {
  const originalRequests: string[] = [];
  const errors: string[] = [];
  page.on('pageerror', error => errors.push(error.message));
  const completed = {
    id: taskID, operation: 'edit', group_id: 'images', model_code: 'gpt-image-long-model-name',
    prompt: '用于小屏测试的完整图片，保留参考图构图与颜色。'.repeat(8), status: 'completed',
    storage_policy: 'temporary', raw_image_retained: true, size: '1536x1024',
    requested_output_count: 1, caller_charge_usd: 0.1, image_count: 1, inline_count: 0, url_count: 1,
    assets: [{ index: 0, preview_url: `${imagePath}/preview`, original_url: `${imagePath}/original` }],
    created_at: Date.now(), completed_at: Date.now(), expires_at: new Date(Date.now() + 86400000).toISOString()
  };
  await page.addInitScript(() => localStorage.setItem('ds-sidebar-collapsed', '1'));
  await page.route('**/*', async route => {
    const path = new URL(route.request().url()).pathname;
    if (!path.startsWith('/api/') && !path.startsWith('/runtime/')) return route.continue();
    const json = (body: unknown) => route.fulfill({ contentType: 'application/json', body: JSON.stringify(body) });
    if (path === '/api/auth/login' || path === '/api/auth/refresh') return json({ accessToken: 'image-test-session', expiresIn: 900, refreshExpiresIn: 604800 });
    if (path === '/api/auth/me') return json({ sub: 'image-user', username: '小蓝', userType: role, tenantId: 'image-tenant', mfaEnabled: false });
    if (path.endsWith('/portal-brand')) return json({ siteName: '蓝喵', faviconPath: '' });
    if (path.endsWith('/images/models')) return json({ data: [{ group_id: 'images', model_code: completed.model_code, capability_type: 'image', status: 'active', max_output_count: 1, edit_max_output_count: 1 }] });
    if (path.endsWith('/workspace/image/jobs')) return json({ items: [{ ...completed, id: 'failed-image', status: 'failed', assets: [], image_count: 0, created_at: Date.now() - 60000, error_message: '上一次任务失败，可重新编辑提示词。' }, completed], total: 2 });
    if (path.startsWith(imagePath)) {
      expect(route.request().headers().authorization).toBe('Bearer image-test-session');
      if (path.endsWith('/original')) originalRequests.push(path);
      return route.fulfill({ contentType: 'image/webp', body: imageBytes });
    }
    return json({ items: [], total: 0, unreadCount: 0 });
  });
  const root = `/${role === 3 ? 'tenant' : 'customer'}/workbench/images`;
  await page.goto(`/login?redirect=${encodeURIComponent(root)}`);
  await page.locator('input[name="username"]').fill('image-test');
  await page.locator('input[name="password"]').fill('image-test-password');
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`${root}$`));
  return { originalRequests, errors };
}

for (const role of [3, 4]) {
  test(`role ${role}: image downloads stay reachable in short and narrow windows`, async ({ page, isMobile }, info) => {
    const state = await openStudio(page, role);
    const sizes = isMobile ? [{ width: 390, height: 700 }, { width: 320, height: 568 }, { width: 844, height: 390 }] : [{ width: 1280, height: 600 }, { width: 1024, height: 600 }, { width: 1440, height: 900 }];
    const card = page.locator('.task-card').filter({ has: page.getByRole('button', { name: '预览生成图片 1' }) });
    const prompt = '请保留 @图片1 的构图。\n'.repeat(16);
    await page.getByLabel('添加参考图', { exact: true }).first().setInputFiles({ name: 'reference.webp', mimeType: 'image/webp', buffer: imageBytes });
    await page.getByLabel('生图提示词', { exact: true }).fill(prompt);
    for (const size of sizes) {
      await page.setViewportSize(size);
      const button = card.getByRole('button', { name: '下载原图', exact: true });
      await expect(button).toBeEnabled();
      await button.scrollIntoViewIfNeeded();
      await expect(button).toBeInViewport({ ratio: 1 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true);
      const downloadEvent = page.waitForEvent('download');
      await button.click();
      const download = await downloadEvent;
      expect(await download.failure()).toBeNull();
      expect(await readFile((await download.path())!)).toEqual(imageBytes);
      await page.screenshot({ path: info.outputPath(`image-studio-${size.width}x${size.height}.png`) });
      await card.getByRole('button', { name: '预览生成图片 1' }).click();
      const dialog = page.getByRole('dialog', { name: '图片预览' });
      const previewDownload = dialog.getByRole('button', { name: '下载原图' });
      await expect(previewDownload).toBeInViewport({ ratio: 1 });
      const previewDownloadEvent = page.waitForEvent('download');
      await previewDownload.click();
      expect(await (await previewDownloadEvent).failure()).toBeNull();
      await dialog.getByRole('button', { name: '关闭', exact: true }).click();
    }
    await page.getByRole('button', { name: '收起输入区' }).click();
    await expect(page.getByLabel('生图提示词', { exact: true })).toBeHidden();
    await page.getByRole('button', { name: '展开输入区' }).click();
    await expect(page.getByLabel('生图提示词', { exact: true })).toHaveValue(prompt);
    await expect(page.getByRole('button', { name: '预览图片 1', exact: true })).toBeVisible();
    expect(state.originalRequests).toHaveLength(sizes.length * 2);
    expect(state.errors).toEqual([]);
  });
}
