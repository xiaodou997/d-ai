import { test, expect, type Page } from "@playwright/test";
import { readFile } from "node:fs/promises";

async function start(page:Page){
 await page.goto("/presentation-validation.html?studio=1");
 await expect(page.getByRole("heading",{name:"确认你的内容大纲",exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"确认大纲，规划页面",exact:true})).toBeEnabled();
}
async function design(page:Page){
 const outline=page.getByRole("button",{name:"确认大纲，规划页面",exact:true});if(await outline.isVisible())await outline.click();
 await page.getByRole("button",{name:"确认设计，选择风格",exact:true}).click();
 await expect(page.getByRole("button",{name:"进入十页编辑",exact:true})).toBeEnabled();
}
async function downloadJSON(page:Page,button:string){
 const pending=page.waitForEvent("download");await page.getByRole("button",{name:button,exact:true}).click();const file=await pending;
 return {file,data:JSON.parse(await readFile((await file.path())!,"utf8"))};
}
test("reviewed outline, page intent and immutable personal styles survive refresh and reach the editable project",async({page,isMobile},info)=>{
 test.skip(isMobile,"Desktop creation");test.setTimeout(90000);await page.setViewportSize({width:1440,height:1100});
 const errors:string[]=[],calls:string[]=[];page.on("pageerror",e=>errors.push(e.message));page.on("request",r=>{if(/^\/(api|runtime)\//.test(new URL(r.url()).pathname))calls.push(r.url());});
 await start(page);
 await page.getByLabel("目标听众",{exact:true}).fill("产品团队与设计团队");await page.getByLabel("演示目的",{exact:true}).fill("确认创作流程，并积累可复用的风格");
 await page.getByLabel("页面标题",{exact:true}).fill("一起打磨\n好内容与好设计");
 await page.screenshot({path:info.outputPath("outline.png"),fullPage:true});
 await page.getByRole("button",{name:"确认大纲，规划页面",exact:true}).click();
 await page.getByRole("tab").nth(1).click();
 await page.getByLabel("本页表达目标",{exact:true}).fill("说明内容、结构和设计需要一起规划");
 await page.getByLabel("本页配图需求",{exact:true}).fill("设计师整理纸张的近景，暖色自然光");
 await page.getByLabel("本页画面表达",{exact:true}).selectOption("text");
 await expect(page.getByLabel("本页版式",{exact:true})).toHaveValue("focus");
 await page.screenshot({path:info.outputPath("planning.png"),fullPage:true});
 await page.getByRole("button",{name:"确认设计，选择风格",exact:true}).click();
 const thumbnail=page.locator(".creation-style-library .thumbnail-text").first();
 // Card captions must not override the rendered slide's own text palette.
 await expect(thumbnail.locator("p").first()).toHaveCSS("color",await thumbnail.evaluate(el=>getComputedStyle(el).color));
 await page.getByRole("button",{name:"收藏杂志图文",exact:true}).click();
 await expect(page.getByRole("button",{name:"取消收藏杂志图文",exact:true})).toBeVisible();
 await page.getByRole("button",{name:"复制为我的风格",exact:true}).click();
 const modal=page.getByRole("dialog");
 await modal.getByLabel("风格名称",{exact:true}).fill("策划团队 · 叙事");
 await modal.getByLabel("版本名称",{exact:true}).fill("文字版");
 await modal.getByLabel("风格配图规则",{exact:true}).selectOption("none");
 await modal.getByRole("button",{name:"保存风格",exact:true}).click();
 await expect(page.getByRole("button",{name:"使用风格 策划团队 · 叙事",exact:true})).toHaveAttribute("aria-pressed","true");
 const first=(await downloadJSON(page,"导出此风格")).data;
 expect(first.style.versions).toHaveLength(1);expect(first.style.versions[0].definition.imagePolicy).toBe("none");
 expect(JSON.stringify(first)).not.toContain("产品团队与设计团队");
 await page.getByRole("button",{name:"保存为新版本",exact:true}).click();
 await modal.getByLabel("版本名称",{exact:true}).fill("图文版");
 await modal.getByLabel("风格配图规则",{exact:true}).selectOption("artwork");
 await modal.getByLabel("风格标题字体",{exact:true}).selectOption("PingFang SC");
 await modal.getByRole("button",{name:"保存风格",exact:true}).click();
 await expect(page.getByLabel("风格版本",{exact:true}).locator("option:checked")).toHaveText("图文版");
 const second=(await downloadJSON(page,"导出此风格")).data;
 expect(second.style.versions).toHaveLength(2);expect(second.style.versions[0]).toEqual(first.style.versions[0]);
 const current=second.style.versions[1];
 expect(current.definition.fonts.title).toBe("PingFang SC");
 await expect(page.getByText("创作规划已保存到当前浏览器",{exact:true})).toBeVisible();
 await page.reload();
 await expect(page.getByLabel("风格版本",{exact:true})).toHaveValue(current.id);
 await page.getByLabel("风格版本",{exact:true}).selectOption(first.style.versions[0].id);
 const workflow=await downloadJSON(page,"导出创作规划");expect(workflow.data.draft.pages[1].imageBrief).toContain("设计师");
 expect(workflow.data.draft.audience).toBe("产品团队与设计团队");await workflow.file.saveAs(info.outputPath("creation-workflow.json"));
 await page.screenshot({path:info.outputPath("style-library.png"),fullPage:true});
 await page.getByRole("button",{name:"进入十页编辑",exact:true}).click();
 await expect(page.getByLabel("元素文字",{exact:true})).toHaveValue("一起打磨\n好内容与好设计");
 const exported=await downloadJSON(page,"下载工程");await exported.file.saveAs(info.outputPath("creation-project.json"));
 expect(exported.data.design.creation.pages[1].goal).toBe("说明内容、结构和设计需要一起规划");
 expect(exported.data.design.creation.preset.revision.id).toBe(first.style.versions[0].id);
 expect(exported.data.slides.every((s:any)=>s.elements.every((e:any)=>e.type!=="image"))).toBe(true);
 expect(errors).toEqual([]);expect(calls).toEqual([]);
});

test("outline structure edits retain copy and invalid content cannot pass confirmation",async({page,isMobile},info)=>{
 test.skip(isMobile,"Desktop creation");await start(page);
 await page.getByRole("navigation",{name:"大纲页面列表"}).getByRole("button",{name:/^04 /}).click();
 const original=(await downloadJSON(page,"导出创作规划")).data.draft;
 await page.getByRole("button",{name:"拆为两页",exact:true}).click();
 await expect(page.getByText("11 / 30 页",{exact:true})).toBeVisible();
 let current=(await downloadJSON(page,"导出创作规划")).data.draft;
 expect(current.plan.pages[3].points.concat(current.plan.pages[4].points)).toEqual(original.plan.pages[3].points);
 expect(current.pages[5].id).toBe(original.pages[4].id);
 await page.getByRole("button",{name:"撤销结构调整",exact:true}).click();
 await expect(page.getByText("10 / 30 页",{exact:true})).toBeVisible();
 await page.getByLabel("页面引导正文",{exact:true}).fill("需要完整保留的长内容".repeat(20));
 await expect(page.getByRole("button",{name:"确认大纲，规划页面",exact:true})).toBeDisabled();
 await expect(page.getByRole("alert")).toContainText("正文超过 120 字");
 await expect(page.getByLabel("页面引导正文",{exact:true})).toHaveValue("需要完整保留的长内容".repeat(20));
 await page.getByLabel("页面引导正文",{exact:true}).fill(original.plan.pages[3].body);
 await page.getByRole("button",{name:"拆为两页",exact:true}).click();
 await page.getByRole("button",{name:"下移页面",exact:true}).click();
 current=(await downloadJSON(page,"导出创作规划")).data.draft;
 await page.getByRole("button",{name:"确认大纲，规划页面",exact:true}).click();
 await expect(page.getByRole("tab")).toHaveCount(11);
 await page.getByRole("button",{name:"确认设计，选择风格",exact:true}).click();
 await page.getByRole("button",{name:"进入 11 页编辑",exact:true}).click();
 await expect(page.getByLabel("元素文字",{exact:true})).toBeVisible();
 const exported=await downloadJSON(page,"下载工程");await exported.file.saveAs(info.outputPath("eleven-page-project.json"));
 expect(exported.data.slides).toHaveLength(11);expect(exported.data.design.plan).toEqual(current.plan);
 expect(exported.data.design.creation.pages.map((p:any)=>p.goal)).toEqual(current.pages.map((p:any)=>p.goal));
});

test("competing planning windows preserve the first save and expose a recoverable conflict",async({page,context,isMobile})=>{
 test.skip(isMobile,"Desktop creation");await start(page);
 await page.getByLabel("目标听众",{exact:true}).fill("初始听众");await expect(page.getByText("创作规划已保存到当前浏览器",{exact:true})).toBeVisible();
 const second=await context.newPage();await start(second);await expect(second.getByLabel("目标听众",{exact:true})).toHaveValue("初始听众");
 await page.getByLabel("目标听众",{exact:true}).fill("第一个窗口的听众");await expect(page.getByText("创作规划已保存到当前浏览器",{exact:true})).toBeVisible();
 await second.getByLabel("目标听众",{exact:true}).fill("第二个窗口尚未同步的听众");
 await expect(second.getByRole("alert")).toContainText("另一个窗口已更新此规划");
 expect((await downloadJSON(second,"导出创作规划")).data.draft.audience).toBe("第二个窗口尚未同步的听众");
 await second.getByRole("button",{name:"载入已保存规划",exact:true}).click();await expect(second.getByLabel("目标听众",{exact:true})).toHaveValue("第一个窗口的听众");
 await second.close();
});

test("brand and business examples pass through planning, restore and export complete native scenes",async({page,isMobile},info)=>{
 test.skip(isMobile,"Desktop creation");test.setTimeout(90000);await page.setViewportSize({width:1440,height:1050});await start(page);
 for(const [id,name] of [["brand","品牌故事"],["report","业务汇报"]]){
  await page.getByRole("button",{name:"我的文稿",exact:true}).click();
  await page.getByRole("button",{name:"使用"+name+"示例",exact:true}).click();
  await expect(page.getByRole("heading",{name:"确认你的内容大纲",exact:true})).toBeVisible();
  await design(page);
  const preview=page.frameLocator('iframe[title="当前内容的风格预览"]');
  const workflow=(await downloadJSON(page,"导出创作规划")).data.draft;
  for(let index=0;index<10;index++){
   await page.getByRole("tab").nth(index).click();
   await expect(preview.getByText(workflow.plan.pages[index].title.replaceAll("\n",""),{exact:true})).toBeVisible();
   const text=preview.locator(".base-element-text");expect(await text.count()).toBeGreaterThan(0);
   const overflow=await text.evaluateAll(nodes=>nodes.filter(n=>{const t=n.querySelector(".text"),c=n.querySelector(".element-content");return t&&c&&(t.scrollHeight>c.clientHeight+2||t.scrollWidth>c.clientWidth+2);}).map(n=>n.textContent));
   expect(overflow,`${id} page ${index+1}`).toEqual([]);
   if([0,2,5].includes(index))await page.locator(".design-preview").screenshot({path:info.outputPath(`${id}-page-${index+1}.png`)});
  }
  await page.getByRole("button",{name:"进入十页编辑",exact:true}).click();await expect(page.getByLabel("元素文字",{exact:true})).toBeVisible();
  const project=await downloadJSON(page,"下载工程");expect(project.data.design.plan).toEqual(workflow.plan);await project.file.saveAs(info.outputPath(id+".json"));
  const pptx=page.waitForEvent("download");await page.getByRole("button",{name:"导出 PPTX",exact:true}).click();await(await pptx).saveAs(info.outputPath(id+".pptx"));
 }
});

test("portable planning and style files restore safely without exposing another account's style catalogue",async({page,isMobile})=>{
 test.skip(isMobile,"Desktop creation");await start(page);
 await page.getByLabel("目标听众",{exact:true}).fill("需要恢复的听众");
 const backup=(await downloadJSON(page,"导出创作规划")).data;
 await page.getByLabel("目标听众",{exact:true}).fill("临时调整的听众");
 await page.getByLabel("导入创作规划",{exact:true}).setInputFiles({name:"workflow.json",mimeType:"application/json",buffer:Buffer.from(JSON.stringify(backup))});
 await expect(page.getByLabel("目标听众",{exact:true})).toHaveValue("需要恢复的听众");
 const packs=JSON.parse(await readFile("apps/portal/src/features/ai/presentations/style-packs.json","utf8")),pack=packs.find((p:any)=>p.id==="business");
 const style={id:"portable-style",name:"导入的商务风格",description:"风格文件导入验证",versions:[{id:"portable-v1",name:"初版",createdAt:"2026-10-20T00:00:00.000Z",definition:{baseStyleId:"business",baseVersion:"1.1.0",colors:pack.colors,fonts:pack.fonts,imagePolicy:"none",layouts:{}}}]};
 await page.evaluate(async style=>{await new Promise<void>((resolve,reject)=>{const r=indexedDB.open("dai-presentation-studio",1);r.onsuccess=()=>{const db=r.result,tx=db.transaction("records","readwrite");tx.objectStore("records").put({revision:1,value:{version:1,favorites:[],styles:[{...style,name:"其他账号的私有风格"}]}},JSON.stringify(["4:other-tenant:other-user:false","styles"]));tx.oncomplete=()=>{db.close();resolve();};tx.onerror=()=>reject(tx.error);};r.onerror=()=>reject(r.error);});},style);
 await design(page);
 await expect(page.getByRole("button",{name:"使用风格 其他账号的私有风格",exact:true})).toHaveCount(0);
 const invalid=structuredClone(style);invalid.versions[0].definition.colors.bg="url(https://invalid.test)";
 await page.getByLabel("导入风格",{exact:true}).setInputFiles({name:"invalid.json",mimeType:"application/json",buffer:Buffer.from(JSON.stringify({format:"dai.presentation.style",version:1,style:invalid}))});
 await expect(page.getByRole("alert")).toContainText("格式不正确");
 await page.getByLabel("导入风格",{exact:true}).setInputFiles({name:"style.json",mimeType:"application/json",buffer:Buffer.from(JSON.stringify({format:"dai.presentation.style",version:1,style}))});
 await expect(page.getByRole("button",{name:"使用风格 导入的商务风格",exact:true})).toHaveAttribute("aria-pressed","true");
 const exported=(await downloadJSON(page,"导出此风格")).data;
 expect(exported.style.id).not.toBe(style.id);expect(exported.style.versions).toEqual(style.versions);
 await expect(page.getByRole("alert")).toHaveCount(0);
});
