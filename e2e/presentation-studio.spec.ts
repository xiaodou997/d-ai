import { test, expect, type Page } from "@playwright/test";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
const coverTitle="让想法\n成为好演示";
const fixture=resolve("docs/fixtures/presentations/conversation-ten-slides.json");
async function toDesign(page:Page){
 await expect(page.getByRole("navigation",{name:"创作步骤"})).toBeVisible();
 await expect(page.getByText("正在读取创作规划…",{exact:true})).toHaveCount(0);
 const outline=page.getByRole("button",{name:"确认大纲，规划页面",exact:true});
 if(await outline.isVisible())await outline.click();
 const planning=page.getByRole("button",{name:"确认设计，选择风格",exact:true});
 if(await planning.isVisible())await planning.click();
 await expect(page.getByRole("button",{name:/^(进入十页编辑|采用此风格并保存工程)$/})).toBeVisible();
}

test("conversation supplied ten-slide plan compiles, edits, undoes, restores and exports all styles",async({page,isMobile},info)=>{
 test.skip(isMobile,"Desktop editing");test.setTimeout(90000);await page.setViewportSize({width:1600,height:1100});
 const errors:string[]=[],calls:string[]=[];page.on("pageerror",e=>errors.push(e.message));page.on("request",r=>{if(/^\/(api|runtime)\//.test(new URL(r.url()).pathname))calls.push(r.url());});
 for(const [style,name] of [["blueprint","科技蓝图"],["editorial","杂志图文"],["business","商务数据"]]){
  await page.goto("/presentation-validation.html?studio=1");await toDesign(page);
  await page.getByRole("button",{name:new RegExp(`^${name} `)}).click();
  await expect(page.getByRole("tab")).toHaveCount(10);
  await expect(page.getByRole("button",{name:"进入十页编辑",exact:true})).toBeEnabled();
  await expect(page.getByText(/有 \d+ 处文字容量提示/)).toHaveCount(0);
  const preview=page.frameLocator('iframe[title="当前内容的风格预览"]');
  await expect(preview.getByText(coverTitle.replaceAll("\n",""),{exact:true})).toBeVisible();
  const plan=JSON.parse(await readFile(fixture,"utf8")).plan;
  for(let index=0;index<10;index++){
   await page.getByRole("tab").nth(index).click();await expect(preview.getByText(plan.pages[index].title.replaceAll("\n",""),{exact:true})).toBeVisible();
   const overflowing=await preview.locator(".base-element-text").evaluateAll(nodes=>nodes.flatMap(node=>{const text=node.querySelector(".text"),content=node.querySelector(".element-content");if(!text||!content)return [];return (text.scrollHeight>content.clientHeight+2||text.scrollWidth>content.clientWidth+2)?[{text:text.textContent,height:text.scrollHeight,available:content.clientHeight}]:[];}));
   expect(overflowing,`${style} page ${index+1}`).toEqual([]);
   if(style==="editorial"&&index>0){
    const stranded=await preview.locator(".base-element-text .text").evaluateAll(nodes=>nodes.flatMap(node=>{
     const width=node.getBoundingClientRect().width;
     return Array.from(node.querySelectorAll("p > span")).flatMap(span=>{
      const range=document.createRange();range.selectNodeContents(span);const lines=Array.from(range.getClientRects());
      return lines.length>1&&lines.at(-1)!.width<width*.26?[span.textContent]:[];
     });
    }));
    expect(stranded,`editorial page ${index+1} short final lines`).toEqual([]);
   }
   await page.locator(".design-preview").screenshot({path:info.outputPath(`${style}-page-${index+1}.png`)});
  }

  await page.getByRole("tab",{name:/^06 /}).click();await expect(preview.getByText("明确人与 AI 的协作边界",{exact:true})).toBeVisible();
  expect(await page.locator("body").evaluate(el=>el.scrollWidth<=window.innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath(`${style}-comparison.png`),fullPage:true});
  await page.getByRole("button",{name:"进入十页编辑",exact:true}).click();
  const text=page.getByLabel("元素文字");await expect(text).toHaveValue(coverTitle,{timeout:30000});
  await text.fill("保留风格，也保留每一次修改");await page.getByRole("button",{name:"更新文字",exact:true}).click();
  await page.getByRole("button",{name:"撤销",exact:true}).click();await expect(text).toHaveValue(coverTitle);
  const targetDownload=page.waitForEvent("download");await page.getByRole("button",{name:"导出选中文字给 AI",exact:true}).click();
  const target=JSON.parse(await readFile((await (await targetDownload).path())!,"utf8"));
  const change={...target.change,text:"由当前对话提供的局部改写"};
  await page.getByLabel("导入对话 AI 结果").setInputFiles({name:"rewrite.json",mimeType:"application/json",buffer:Buffer.from(JSON.stringify({format:"dai.presentation.ai",version:1,source:"conversation",change}))});
  await expect(text).toHaveValue(coverTitle);await page.getByRole("button",{name:"应用这处修改",exact:true}).click();await expect(text).toHaveValue(change.text);
  await page.getByRole("button",{name:"撤销",exact:true}).click();await expect(text).toHaveValue(coverTitle);
  await expect(page.getByText("已保存到当前浏览器",{exact:true})).toBeVisible();
  const projectDownload=page.waitForEvent("download");await page.getByRole("button",{name:"下载工程",exact:true}).click();const project=await projectDownload;await project.saveAs(info.outputPath(`${style}.dai-presentation.json`));
  const doc=JSON.parse(await readFile((await project.path())!,"utf8"));expect(doc.version).toBe(2);expect(doc.design.styleId).toBe(style);expect(doc.slides).toHaveLength(10);expect(doc.design.plan.pages[0].title).toBe(coverTitle);
  expect(doc.design.styleVersion).toBe(style==="editorial"?"1.2.0":"1.1.0");
  expect(doc.design.compilerVersion).toBe("1.2.0");
  const images=doc.slides.flatMap((s:any)=>s.elements.filter((e:any)=>e.type==="image"));
  expect(images.length).toBe(style==="editorial"?8:1);expect(images.every((e:any)=>e.src.startsWith("data:image/jpeg;base64,"))).toBe(true);
  const pptDownload=page.waitForEvent("download");await page.getByRole("button",{name:"导出 PPTX",exact:true}).click();await(await pptDownload).saveAs(info.outputPath(`${style}.pptx`));
 }
 expect(errors).toEqual([]);expect(calls).toEqual([]);
});
async function authenticatedStudio(page:Page){
 const plan=JSON.parse(await readFile(fixture,"utf8")).plan,documents=new Map<string,any>(),versions=new Map<string,any[]>();let next=0,submissions=0,saves=0;
 const prefix="/api/v1/users/me/workspace/presentations",time="2026-10-20T10:00:00Z";
 await page.route("**/*",async route=>{
  const req=route.request(),p=new URL(req.url()).pathname;if(!p.startsWith("/api/")&&!p.startsWith("/runtime/"))return route.continue();
  let data:any={items:[],total:0,unreadCount:0};const body=req.postData()?JSON.parse(req.postData()!):undefined;
  if(p==="/api/auth/login"||p==="/api/auth/refresh")data={accessToken:"presentation-test",expiresIn:900,refreshExpiresIn:604800};
  if(p==="/api/auth/me")data={sub:"ppt-cloud-user",username:"演示验证",userType:4,tenantId:"ppt-cloud-tenant",tenantName:"验证空间",mfaEnabled:false};
  if(p.endsWith("/portal-brand"))data={siteName:"蓝喵",faviconPath:""};
  if(p.endsWith("/chat/models"))data={items:[{model_code:"test-model",group_id:"test-group",status:"active",supports_stream:true,capability_type:"chat",available_api_formats:["openai_chat"],default_api_format:"openai_chat"}]};
  if(p==="/runtime/v1/presentations/tasks"&&req.method()==="POST"){submissions++;data={id:"55000000-0000-4000-8000-000000000001",duplicate:false};}
  if(p==="/runtime/v1/presentations/tasks"&&req.method()==="GET")data={items:[],has_more:false};
  if(p.startsWith("/runtime/v1/presentations/tasks/"))data={id:p.split("/").at(-1),status:"completed",model:"test-model",created_at:1,usage:{cost_usd:.002},result:{state:"design_ready",style_id:"business",plan}};
  if(p===prefix){if(req.method()==="POST"){next++;const doc=JSON.parse(body.document);const id=`55000000-0000-4000-8000-${String(next).padStart(12,"0")}`;data={id,title:doc.title,revision:1,pages:doc.slides.length,style_id:doc.design.styleId,created_at:time,updated_at:time,document:body.document};documents.set(id,data);versions.set(id,[data]);}else data={items:[...documents.values()],next_cursor:""};}
  else if(p.startsWith(prefix+"/")){const id=p.slice(prefix.length+1).split("/")[0],doc=documents.get(id);if(p.endsWith("/versions"))data=versions.get(id)||[];else if(req.method()==="PUT"){saves++;if(Number(req.headers()["x-expected-revision"])!==doc.revision)return route.fulfill({status:409,contentType:"application/problem+json",body:JSON.stringify({status:409,title:"Conflict",detail:"文稿已变化"})});data={...doc,revision:doc.revision+1,document:body.document};documents.set(id,data);versions.get(id)!.unshift(data);}else{const rev=Number(new URL(req.url()).searchParams.get("revision"));data=rev?versions.get(id)?.find(v=>v.revision===rev):doc;}}
  return route.fulfill({contentType:"application/json",body:JSON.stringify(data)});
 });
 await page.goto("/login?redirect="+encodeURIComponent("/customer/workbench/presentations"));await page.locator('input[name="username"]').fill("ppt-test");await page.locator('input[name="password"]').fill("Presentation-Test-47");await page.getByRole("button",{name:"登录",exact:true}).click();
 await expect(page.getByLabel("文稿生成模型")).toHaveValue("test-group|test-model");
 return {submissions:()=>submissions,saves:()=>saves,documents};
}
test("model task candidate becomes cloud document with editable history and reload",async({page,isMobile})=>{
 test.skip(isMobile,"Desktop editing");const mock=await authenticatedStudio(page);
 await page.getByLabel("演示主题与材料").fill("介绍蓝喵演示文稿的产品规划");await page.getByRole("button",{name:"生成十页内容",exact:true}).click();await toDesign(page);
 await page.getByRole("button",{name:"采用此风格并保存工程",exact:true}).click();
 const text=page.getByLabel("元素文字");await expect(text).toHaveValue(coverTitle,{timeout:30000});
 await text.fill("保存到云端的人工编辑");await page.getByRole("button",{name:"更新文字",exact:true}).click();await page.getByRole("button",{name:"保存到云端",exact:true}).click();
 await expect(page.getByText("已保存到云端 · 版本 2",{exact:true})).toBeVisible();
 await page.getByLabel("云端历史版本").selectOption("1");await page.getByRole("button",{name:"载入历史版本",exact:true}).click();await expect(text).toHaveValue(coverTitle);
 await page.getByRole("button",{name:"撤销",exact:true}).click();await expect(text).toHaveValue("保存到云端的人工编辑");
 await page.reload();await page.getByRole("button",{name:/蓝喵演示文稿：从想法到可编辑交付.*10 页/}).click();await expect(text).toHaveValue("保存到云端的人工编辑",{timeout:30000});
 expect(mock.submissions()).toBe(1);expect(mock.saves()).toBe(1);expect(mock.documents.size).toBe(1);
});

test("cloud conflicts preserve edits and allow a separate copy",async({page,isMobile})=>{
 test.skip(isMobile,"Desktop editing");const mock=await authenticatedStudio(page);
 await page.getByLabel("导入对话 AI 结果").setInputFiles(fixture);await toDesign(page);await page.getByRole("button",{name:"采用此风格并保存工程",exact:true}).click();
 const text=page.getByLabel("元素文字");await expect(text).toHaveValue(coverTitle,{timeout:30000});
 await text.fill("本机独有的修改");await page.getByRole("button",{name:"更新文字",exact:true}).click();
 const original=[...mock.documents.values()][0];mock.documents.set(original.id,{...original,revision:2});
 await page.getByRole("button",{name:"保存到云端",exact:true}).click();await expect(page.getByRole("alert")).toContainText("文稿已变化");await expect(text).toHaveValue("本机独有的修改");
 await expect(page.getByRole("button",{name:"保存到云端",exact:true})).toBeDisabled();
 await page.getByRole("button",{name:"另存副本",exact:true}).click();await expect(text).toHaveValue("本机独有的修改");
 await expect(page.getByText("已保存到云端 · 版本 1",{exact:true})).toBeVisible();expect(mock.documents.size).toBe(2);expect(mock.documents.get(original.id).document).toBe(original.document);expect(mock.submissions()).toBe(0);
});
test("an uncertain model submission retains its idempotency key across reload",async({page,isMobile})=>{
 test.skip(isMobile,"Desktop editing");await authenticatedStudio(page);const keys:string[]=[];let first=true;
 await page.route("**/runtime/v1/presentations/tasks",async route=>{if(route.request().method()!=="POST")return route.fallback();keys.push(route.request().headers()["idempotency-key"]);if(first){first=false;return route.abort("failed");}return route.fulfill({status:202,contentType:"application/json",body:JSON.stringify({id:"55000000-0000-4000-8000-000000000001",duplicate:true})});});
 await page.getByLabel("演示主题与材料").fill("请生成十页产品规划");await page.getByRole("button",{name:"生成十页内容",exact:true}).click();await expect(page.getByRole("alert")).toBeVisible();
 await page.reload();await page.getByRole("button",{name:"恢复上次请求",exact:true}).click();await toDesign(page);await expect(page.getByRole("button",{name:"采用此风格并保存工程",exact:true})).toBeVisible();expect(keys).toHaveLength(2);expect(keys[0]).toBe(keys[1]);
});

test("five representative pages can change layout without changing content",async({page,isMobile})=>{
 test.skip(isMobile,"Desktop design");test.setTimeout(60000);
 await page.setViewportSize({width:1036,height:1000});await page.goto("/presentation-validation.html?studio=1");await toDesign(page);
 await expect(page.getByRole("button",{name:"进入十页编辑",exact:true})).toBeEnabled();
 const preview=page.frameLocator('iframe[title="当前内容的风格预览"]'),plan=JSON.parse(await readFile(fixture,"utf8")).plan;
 for(const [index,layout] of [[0,"type-cover"],[2,"columns"],[3,"steps"],[5,"matrix"],[7,"timeline"]] as const){
  await page.getByRole("tab").nth(index).click();await page.getByLabel("本页版式",{exact:true}).selectOption(layout);
  await expect(preview.getByText(plan.pages[index].title.replaceAll("\n",""),{exact:true})).toBeVisible();
  await expect(preview.getByText(plan.pages[index].body,{exact:true})).toBeVisible();
  for(const p of plan.pages[index].points){await expect(preview.getByText(p.title,{exact:true})).toBeVisible();await expect(preview.getByText(p.body,{exact:true})).toBeVisible();}
  const overflow=await preview.locator(".base-element-text").evaluateAll(nodes=>nodes.filter(n=>{const t=n.querySelector(".text"),c=n.querySelector(".element-content");return t&&c&&(t.scrollHeight>c.clientHeight+2||t.scrollWidth>c.clientWidth+2);}).map(n=>n.textContent));
  expect(overflow).toEqual([]);
 }
 expect(await page.locator("body").evaluate(el=>el.scrollWidth<=window.innerWidth+1)).toBe(true);
 // A manual layout is owned by its style; comparing another direction must not replace it.
 await page.getByRole("button",{name:/^科技蓝图 /}).click();
 await expect(page.getByLabel("本页版式",{exact:true})).toHaveValue("steps");
 await expect(page.getByLabel("本页版式",{exact:true}).locator("option[value^='editorial-']")).toHaveCount(0);
 await page.getByRole("button",{name:/^杂志图文 /}).click();
 await expect(page.getByLabel("本页版式",{exact:true})).toHaveValue("timeline");
 await page.getByRole("tab").nth(7).press("ArrowRight");await expect(page.getByRole("tab").nth(8)).toHaveAttribute("aria-selected","true");
 await page.getByRole("button",{name:"专注预览",exact:true}).click();await expect(page.locator(".creation-style-library")).toBeHidden();
 await page.getByRole("button",{name:"进入十页编辑",exact:true}).click();
 await expect(page.getByLabel("元素文字")).toHaveValue(coverTitle);
 const download=page.waitForEvent("download");await page.getByRole("button",{name:"下载工程",exact:true}).click();
 const doc=JSON.parse(await readFile((await(await download).path())!,"utf8"));
 expect(doc.design.plan).toEqual(plan);expect(doc.design.layouts[3]).toBe("steps");expect(doc.design.layouts[5]).toBe("matrix");
});

test("new visual candidates preserve and expose previous local drafts",async({page,isMobile})=>{
 test.skip(isMobile,"Desktop editing");const old=JSON.parse(await readFile(resolve("docs/fixtures/presentations/compiled-v2.json"),"utf8"));
 old.title="上一版未完成的文稿";old.design.styleId="editorial";
 await page.goto("/presentation-validation.html?studio=1");
 await page.evaluate(async document=>{await new Promise<void>((resolve,reject)=>{const request=indexedDB.open("dai-presentation-drafts",1);request.onupgradeneeded=()=>request.result.createObjectStore("drafts");request.onsuccess=()=>{const db=request.result,tx=db.transaction("drafts","readwrite");tx.objectStore("drafts").put({version:1,document},"local-presentation-validation:compiled-v2:editorial");tx.oncomplete=()=>{db.close();resolve();};tx.onerror=()=>reject(tx.error);};request.onerror=()=>reject(request.error);});},old);
 await page.reload();await page.getByRole("button",{name:"继续本地草稿",exact:true}).click();
 await expect(page.getByLabel("文稿名称")).toHaveValue(old.title);
 const previous=JSON.parse(await readFile(resolve("docs/fixtures/presentations/compiled-design-1.1.json"),"utf8"));
 previous.title="上一轮 1.1 的人工修改";
 await page.evaluate(async document=>{
  const scope="compiled-v2:1.1.0:editorial:previous-round";
  await new Promise<void>((resolve,reject)=>{const r=indexedDB.open("dai-presentation-drafts",1);r.onsuccess=()=>{const db=r.result,tx=db.transaction("drafts","readwrite");tx.objectStore("drafts").put({version:1,document},"local-presentation-validation:"+scope);tx.oncomplete=()=>{db.close();resolve();};tx.onerror=()=>reject(tx.error);};r.onerror=()=>reject(r.error);});
  localStorage.setItem("presentation-demo-latest:editorial",scope);
 },previous);
 await page.reload();await page.getByRole("button",{name:"继续本地草稿",exact:true}).click();await expect(page.getByLabel("文稿名称")).toHaveValue(previous.title);
 await page.reload();await toDesign(page);await page.getByRole("button",{name:"进入十页编辑",exact:true}).click();
 await expect(page.getByLabel("元素文字")).toHaveValue(coverTitle);
 await page.getByLabel("元素文字").fill("新版草稿中的人工编辑");await page.getByRole("button",{name:"更新文字",exact:true}).click();
 await expect(page.getByText("已保存到当前浏览器",{exact:true})).toBeVisible();
 await page.reload();await page.getByRole("button",{name:"继续本地草稿",exact:true}).click();await expect(page.getByLabel("元素文字")).toHaveValue("新版草稿中的人工编辑");
 const preserved=await page.evaluate(()=>new Promise<any>((resolve,reject)=>{const r=indexedDB.open("dai-presentation-drafts",1);r.onsuccess=()=>{const db=r.result,q=db.transaction("drafts").objectStore("drafts").get("local-presentation-validation:compiled-v2:editorial");q.onsuccess=()=>{resolve(q.result);db.close();};q.onerror=()=>reject(q.error);};r.onerror=()=>reject(r.error);}));
 expect(preserved.document).toEqual(old);
});

test("unavailable artwork falls back to a complete editable text layout",async({page,isMobile})=>{
 test.skip(isMobile,"Desktop editing");
 await page.route("**/presentation-design/assets/*.jpg",r=>r.fulfill({status:503,body:"unavailable"}));
 await page.goto("/presentation-validation.html?studio=1");await toDesign(page);
 await expect(page.getByText(/当前使用文字版式，内容仍然完整/)).toBeVisible();
 await page.getByRole("button",{name:"进入十页编辑",exact:true}).click();await expect(page.getByLabel("元素文字")).toHaveValue(coverTitle);
});
