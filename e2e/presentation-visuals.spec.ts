import { test, expect } from "@playwright/test";
import { readFile } from "node:fs/promises";

test("compare all nine visual samples and export three editable documents",async({page,isMobile},info)=>{
  test.skip(isMobile,"Desktop editing verification");
  await page.setViewportSize({width:1600,height:1100});
  const errors:string[]=[], apiCalls:string[]=[];
  page.on("pageerror",error=>errors.push(error.message));
  page.on("request",request=>{if(/^\/(api|runtime)\//.test(new URL(request.url()).pathname))apiCalls.push(request.url());});
  await page.goto("/presentation-validation.html");
  await expect(page.getByRole("heading",{name:/同一个想法，\s*三种设计表达。/})).toBeVisible();
  for(const [id,name] of [["blueprint","科技蓝图"],["editorial","杂志图文"],["business","商务数据"]]){
    await page.getByRole("button",{name:`比较${name}`,exact:true}).click();
    for(const type of ["封面","内容页","复杂图示"]){
      await page.getByRole("tab",{name:type,exact:true}).click();
      const img=page.getByRole("img",{name:`${name} · ${type}`,exact:true});
      await expect(img).toBeVisible();
      await expect.poll(()=>img.evaluate((image:HTMLImageElement)=>image.complete&&image.naturalWidth)).toBe(1280);
    }
    await page.getByRole("button",{name:`用${name}开始编辑`,exact:true}).click();
    const text=page.getByLabel("元素文字");
    await expect(text).toHaveValue("让想法\n成为好演示",{timeout:30000});
    expect(await page.locator(".presentation-tools").evaluate(element=>element.scrollWidth<=element.clientWidth+1)).toBe(true);
    await text.fill(`${name}：继续打磨\n每一份好演示`);
    await page.getByRole("button",{name:"更新文字",exact:true}).click();
    await page.getByRole("button",{name:"撤销",exact:true}).click();
    await expect(text).toHaveValue("让想法\n成为好演示");
    await page.screenshot({path:info.outputPath(`${id}-editor.png`),fullPage:true});
    const projectReady=page.waitForEvent("download");
    await page.getByRole("button",{name:"下载工程",exact:true}).click();
    const project=await projectReady;
    await project.saveAs(info.outputPath(`${id}.dai-presentation.json`));
    const document=JSON.parse(await readFile((await project.path())!,"utf8"));
    expect(document.slides).toHaveLength(3);
    const pptReady=page.waitForEvent("download");
    await page.getByRole("button",{name:"导出 PPTX",exact:true}).click();
    await (await pptReady).saveAs(info.outputPath(`${id}.pptx`));
    await page.getByRole("button",{name:"返回视觉方向",exact:true}).click();
  }
  await page.getByRole("button",{name:"比较杂志图文",exact:true}).click();
  await page.getByRole("tab",{name:"复杂图示",exact:true}).click();
  await page.screenshot({path:info.outputPath("visual-directions.png"),fullPage:true});
  expect(errors).toEqual([]);expect(apiCalls).toEqual([]);
});

test("returning to the gallery saves edits and keeps legacy and visual drafts separate",async({page,isMobile})=>{
  test.skip(isMobile,"Desktop editing verification");
  await page.goto("/presentation-validation.html?sample=legacy");
  const text=page.getByLabel("元素文字");
  await expect(text).toBeEnabled({timeout:30000});
  await text.fill("原五页工程的独立修改");
  await page.getByRole("button",{name:"更新文字",exact:true}).click();
  await page.getByRole("button",{name:"返回视觉方向",exact:true}).click();
  await page.getByRole("button",{name:"用科技蓝图开始编辑",exact:true}).click();
  await expect(text).toHaveValue("让想法\n成为好演示");
  await text.fill("科技蓝图的独立修改");
  await page.getByRole("button",{name:"更新文字",exact:true}).click();
  await page.getByRole("button",{name:"返回视觉方向",exact:true}).click();
  await page.getByRole("button",{name:"打开原五页验证稿",exact:true}).click();
  await expect(text).toHaveValue("原五页工程的独立修改");
  await page.getByRole("button",{name:"返回视觉方向",exact:true}).click();
  await page.getByRole("button",{name:"用科技蓝图开始编辑",exact:true}).click();
  await expect(text).toHaveValue("科技蓝图的独立修改");
});
