import { expect, type Locator, type Page } from '@playwright/test';

export async function inspectResponsiveLayout(page: Page) {
  return page.evaluate(() => {
    const label = (el: Element) => `${el.tagName.toLowerCase()}.${el.className.toString().split(/\s+/).slice(0, 2).join('.')} ${el.getAttribute('aria-label') || el.textContent?.trim().slice(0, 30) || ''}`;
    const visible = (el: Element) => {
      const r = el.getBoundingClientRect(), s = getComputedStyle(el);
      return r.width > 10 && r.height > 10 && s.visibility !== 'hidden' && s.display !== 'none' && s.opacity !== '0';
    };
    const clippedControls: string[] = [];
    for (const el of document.querySelectorAll('main button, main input, main textarea, main select, main a[href], main [role=button]')) {
      if (!visible(el)) continue;
      const r = el.getBoundingClientRect();
      let scrollX = false, scrollY = false;
      for (let parent = el.parentElement; parent && parent !== document.body; parent = parent.parentElement) {
        const s = getComputedStyle(parent), box = parent.getBoundingClientRect();
        if (/auto|scroll/.test(s.overflowX) && parent.scrollWidth > parent.clientWidth + 2) scrollX = true;
        if (/auto|scroll/.test(s.overflowY) && parent.scrollHeight > parent.clientHeight + 2) scrollY = true;
        if ((!scrollX && /hidden|clip/.test(s.overflowX) && (r.right > box.right + 3 || r.left < box.left - 3)) ||
            (!scrollY && /hidden|clip/.test(s.overflowY) && (r.bottom > box.bottom + 3 || r.top < box.top - 3))) {
          clippedControls.push(`${label(el)} clipped by ${label(parent)}`); break;
        }
      }
    }
    const crushedScrollers = [...document.querySelectorAll('.ds-app-shell__content *')].filter(el => {
      const s = getComputedStyle(el), r = el.getBoundingClientRect();
      return /auto|scroll/.test(s.overflowY) && r.width > 120 && r.height < 100 && el.scrollHeight > el.clientHeight + 40 &&
        !!el.querySelector('article, .message-row, .session-item, .task-card, .empty-state');
    }).map(el => `${label(el)} height=${Math.round(el.getBoundingClientRect().height)}`);
    return { width: document.documentElement.clientWidth, height: innerHeight, documentWidth: document.documentElement.scrollWidth,
      horizontalOverflow: document.documentElement.scrollWidth > document.documentElement.clientWidth + 2,
      clippedControls: [...new Set(clippedControls)].slice(0, 8), crushedScrollers };
  });
}

export async function expectInsideViewport(page: Page, locator: Locator) {
  await expect.poll(async () => {
    const r = await locator.boundingBox(), size = page.viewportSize();
    return !!r && !!size && r.x >= -1 && r.y >= -1 && r.x + r.width <= size.width + 1 && r.y + r.height <= size.height + 1;
  }).toBe(true);
}
