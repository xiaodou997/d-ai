import { chromium } from "@playwright/test";
import { resolve } from "node:path";

// Capture the actual PPTist thumbnail renderer, not a second slide renderer.
const baseURL = process.env.DAI_E2E_BASE_URL || "http://127.0.0.1:6902";
const browser = await chromium.launch({ ...(process.env.DAI_E2E_BROWSER_PATH ? { executablePath: process.env.DAI_E2E_BROWSER_PATH } : {}) });
try {
  const page = await browser.newPage({viewport:{width:1360,height:900},deviceScaleFactor:1});
  for (const name of ["blueprint","editorial","business"]) {
    await page.goto(`${baseURL}/presentation-validation.html?render=${name}`);
    await page.locator('[data-render-ready="true"]').waitFor();
    const frame = page.frameLocator('iframe[title="样页渲染"]');
    await frame.locator('.thumbnail-slide').last().waitFor();
    for (let index=0;index<3;index++) {
      const slide=frame.locator('.thumbnail-slide').nth(index);
      await slide.locator('img').evaluateAll(images=>Promise.all(images.map(image=>image.decode())));
      await slide.screenshot({path:resolve(import.meta.dirname,`../../portal/public/presentation-samples/${name}-${index+1}.png`)});
    }
    console.log(`Rendered ${name}: 3 pages`);
  }
} finally { await browser.close(); }
