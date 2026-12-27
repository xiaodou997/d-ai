import {test,expect,type Page,type Route} from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
const aid='11111111-1111-4111-8111-111111111111',sid='22222222-2222-4222-8222-222222222222',pid='33333333-3333-4333-8333-333333333333',tid='44444444-4444-4444-8444-444444444444',fid='55555555-5555-4555-8555-555555555555',rid='66666666-6666-4666-8666-666666666666';
const input={name:'content',label:'需要处理的内容',type:'long_text',required:true};
const names=['写作润色','翻译助手','学习讲解','周报整理','资料总结','生图提示词'];
const assistants=names.map((name,i)=>({id:i?`${i+1}1111111-1111-4111-8111-111111111111`:aid,name,description:['让表达更清楚，保留你的原意','自然、准确地理解与表达','把复杂问题一步步讲明白','把零散记录整理成清晰周报','抓住重点，保留值得追溯的细节','把画面想法变成可编辑的提示词'][i],example_input:'',inputs:[input],source:i<2?'platform':i<4?'tenant':'user',output_mode:i===5?'image_prompt':'chat',version_id:'77777777-7777-4777-8777-777777777777',version_number:1,can_copy:true,allow_copy:true,state:'active',revision:1}));
const project={id:pid,title:'我的学习计划',state:'active',revision:1,created_at:new Date().toISOString()};
const session={id:sid,title:'写作润色',model_code:'daily-model',group_id:'group',status:'active',assistant_bound:true,assistant_id:aid,assistant_version_id:assistants[0].version_id,created_at:Date.now(),updated_at:Date.now(),provider_api_format:'openai_chat',selected_route_id:''};
const file={id:fid,name:'写作成果.txt',bytes:42,content_type:'text/plain',state:'ready',created_at:new Date().toISOString(),checksum:''};
async function json(route:Route,data:unknown,status=200){await route.fulfill({status,contentType:status>=400?'application/problem+json':'application/json',body:JSON.stringify(data)});}
async function setup(page:Page,userType=4,uncertain=false){
 const state={hasThread:false,detailReads:0,taskLists:0,submitKeys:[] as string[],submitBodies:[] as Record<string,unknown>[],projectKinds:[] as string[],saveKeys:[] as string[],completed:false,polls:0,created:false,revoked:false,uploads:0};
 await page.route('**/*',async route=>{const req=route.request(),path=new URL(req.url()).pathname,method=req.method();if(!path.startsWith('/api/')&&!path.startsWith('/runtime/'))return route.continue();
 if(path==='/api/auth/login'||path==='/api/auth/refresh')return json(route,{accessToken:'test-session',expiresIn:900,refreshExpiresIn:604800});
 if(path==='/api/auth/me')return json(route,{sub:rid,username:'小蓝',userType,tenantId:pid,tenantName:'蓝喵空间',mfaEnabled:false});
 if(path==='/api/v1/customer/portal-brand')return json(route,{siteName:'蓝喵',faviconPath:''});
 if(path.endsWith('/assistant-catalog'))return json(route,{items:assistants,next_cursor:''});
 if(path.endsWith('/assistants')&&method==='GET')return json(route,{items:assistants.filter(a=>a.source===(userType<=2?'platform':userType===3?'tenant':'user')),next_cursor:''});
 if(path.endsWith('/official-assistants'))return json(route,{items:[{...assistants[0],enabled:true,usable:true,latest_version_id:assistants[0].version_id,accepted_version_id:'old-version',update_available:true,latest_version_revoked:false}],next_cursor:''});
 if(path.endsWith('/assistant-submissions'))return json(route,{items:[],next_cursor:''});
 if(path.endsWith('/settings')&&method==='PUT')return json(route,{...assistants[0],enabled:false});
 if(path.endsWith('/draft'))return json(route,{assistant_id:aid,revision:1,draft_revision:1,definition:{name:'写作润色',description:'',category:'日常',icon:'sparkles',instructions:'请润色 {{content}}',inputs:[input],output_mode:'chat',example_input:'',model_preference:''}});
 if(path.endsWith('/projects')&&method==='GET')return json(route,{items:[project],next_cursor:''});
 if(path.endsWith(`/projects/${pid}`))return json(route,project);
 if(path.endsWith(`/projects/${pid}/items`)){
  if(method==='POST'){
    state.projectKinds.push(req.postDataJSON().kind);
    if(req.postDataJSON().kind==='thread')state.hasThread=true;
  }
  const item=state.hasThread?{id:rid,kind:'thread',resource_id:sid,assistant_bound:true,title:'写作润色'}:{id:rid,kind:'artifact',resource_id:rid,assistant_bound:false,title:file.name};
  return json(route,method==='GET'?{items:[item],next_cursor:''}:project);
 }
 if(path.endsWith('/chat/models'))return json(route,{items:[{model_code:'daily-model',group_id:'group',status:'active'}],total:1});
 if(path.endsWith('/chat/sessions')&&method==='POST'){state.created=true;return json(route,session,201);}
 if(path.endsWith('/chat/sessions'))return json(route,{items:[session],total:1});
 if(path.endsWith(`/chat/sessions/${sid}`)){
  state.detailReads++;
  const active=state.submitKeys.length>0&&!state.completed;
  return json(route,{session,resume:{active_task_id:active?tid:undefined,
   active_project_id:active?state.submitBodies.at(-1)?.project_id:undefined,projects:state.hasThread?[{id:pid,title:project.title}]:[]},
   messages:state.completed?[{id:fid,role:'user',content:'请润色这段介绍',created_at:Date.now()},{id:rid,role:'assistant',content:'这是整理后的清晰介绍，保留了你的原意。',created_at:Date.now()}]:[]});
 }
 if(path==='/runtime/v1/tasks'){state.taskLists++;return json(route,{data:{items:[],has_more:false}});}
 if(path===`/runtime/v1/chat/sessions/${sid}/tasks`){state.submitKeys.push(req.headers()['idempotency-key']);state.submitBodies.push(req.postDataJSON());if(uncertain&&state.submitKeys.length===1)return route.abort('failed');return json(route,{id:tid,duplicate:state.submitKeys.length>1},202);}
 if(path===`/runtime/v1/chat/sessions/${sid}/tasks/${tid}`){state.polls++;state.completed=state.polls>1;return json(route,{data:{task:{id:tid,status:state.completed?'completed':'running'},run:{assistant_message_id:rid,user_message_id:fid,status:state.completed?'completed':'running',content:'这是整理后的清晰介绍，保留了你的原意。',caller_charge_micro:120,assistant_version_id:assistants[0].version_id}}});}
 if(path.endsWith('/artifacts')&&method==='POST'){state.saveKeys.push(req.headers()['idempotency-key']);if(uncertain&&state.saveKeys.length===1)return json(route,{detail:'保存暂时失败'},503);return json(route,{id:rid,file,kind:'text',source_id:rid,source_kind:'message',output_index:0,created_at:new Date().toISOString()},201);}
 if(path.endsWith('/artifacts'))return json(route,{items:[{id:rid,file,kind:'text',source_id:rid,source_kind:'message',output_index:0}],next_cursor:''});
 if(path.endsWith(`/artifacts/${rid}`))return json(route,{id:rid,file,kind:'text',source_id:rid,source_kind:'message',output_index:0});
 if(path.endsWith('/files')&&method==='POST'){state.uploads++;return json(route,file,202);}
 if(path.endsWith('/files'))return json(route,{items:[file],next_cursor:''});
 if(path.endsWith(`/files/${fid}`))return state.revoked?json(route,{detail:'not found'},404):json(route,file);
 if(path.endsWith(`/files/${fid}/content`))return route.fulfill({status:200,contentType:'text/plain',body:'只属于当前用户的资料正文'});
 return json(route,{items:[],total:0,next_cursor:'',has_more:false,unreadCount:0});
 });
 const root=userType<=2?'/admin/ai/assistants':userType===3?'/tenant/workbench/assistants':'/customer/workbench';
 await page.goto(`/login?redirect=${encodeURIComponent(root)}`);await page.locator('input[name="username"]').fill('test-user');await page.locator('input[name="password"]').fill('Correct-Horse-47');await page.getByRole('button',{name:'登录',exact:true}).click();await expect(page).toHaveURL(new RegExp(root+'$'));return state;
}
async function noOverflow(page:Page){expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1)).toBe(true);}
test('sidebar keeps its version visible while menus and the long page scroll', async ({page, isMobile}, info) => {
 await setup(page);
 await expect(page.getByRole('heading', {name:'小蓝，今天想做点什么？'})).toBeVisible();
 if (isMobile) await page.getByRole('button', {name:'打开导航', exact:true}).click();
 const sidebar = page.locator('.ds-sidebar');
 const version = sidebar.locator('.ds-sidebar__version');
 await expect.poll(() => sidebar.evaluate(el => Math.abs(el.getBoundingClientRect().bottom - innerHeight))).toBeLessThan(1);
 await expect(version).toBeInViewport({ratio:1});
 const versionBounds = await version.boundingBox();
 await sidebar.getByRole('link', {name:'账户中心', exact:true}).scrollIntoViewIfNeeded();
 await expect(sidebar.getByRole('link', {name:'账户中心', exact:true})).toBeInViewport({ratio:1});
 await expect(version).toBeInViewport({ratio:1});
 expect((await version.boundingBox())?.y).toBe(versionBounds?.y);
 await page.screenshot({path:info.outputPath('lanmiao-sidebar.png')});
 if (!isMobile) {
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await expect(version).toBeInViewport({ratio:1});
  expect((await version.boundingBox())?.y).toBe(versionBounds?.y);
  await page.getByRole('button', {name:'收起侧栏', exact:true}).click();
  await expect.poll(() => sidebar.evaluate(el => el.getBoundingClientRect().width)).toBe(64);
  await expect(version).toBeInViewport({ratio:1});
  await expect.poll(() => sidebar.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await page.screenshot({path:info.outputPath('lanmiao-sidebar-collapsed.png')});
  await page.getByRole('button', {name:'展开侧栏', exact:true}).click();
  await expect.poll(() => sidebar.evaluate(el => el.getBoundingClientRect().width)).toBe(232);
  await page.setViewportSize({width:1440,height:900});
  await page.evaluate(() => {
   window.scrollTo(0, 0);
   document.querySelector('.ds-sidebar__menu')?.scrollTo(0, 0);
  });
  await page.screenshot({path:info.outputPath('lanmiao-sidebar.png')});
 }
 await noOverflow(page);
});
test("workbench opens a fresh unsent chat without assistants or waiting for projects", async ({page}, info) => {
 const state = await setup(page);
 const limits: Record<string, string | null> = {};
 const writes: string[] = [];
 page.on("request", request => {
   const url = new URL(request.url());
   if (request.method() === "POST" && /workspace|runtime/.test(url.pathname)) writes.push(url.pathname);
   if (url.searchParams.has("limit") && !limits[url.pathname]) limits[url.pathname] = url.searchParams.get("limit");
 });
 let finish!: () => void;
 const slow = new Promise<void>(resolve => { finish = resolve; });
 await page.route("**/workspace/projects?*", async route => {
   await slow;
   await json(route,{items:[]});
 });
 await page.route("**/workspace/assistant-catalog?*", route => json(route,{items:[]}));
 await page.route("**/workspace/chat/sessions?*", route => json(route,{items:[{...session,title:"旧对话",assistant_bound:false}],total:1}));
 await page.reload();
 try {
   await expect(page.getByRole("button",{name:"创建助手",exact:true})).toBeVisible();
   await expect(page.getByText("旧对话",{exact:true})).toBeVisible();
   const base = "/api/v1/users/me/workspace/";
   expect(limits[base+"projects"]).toBe("4");
   expect(limits[base+"chat/sessions"]).toBe("4");
   expect(limits[base+"assistant-catalog"]).toBe("6");
   await expect(page.getByRole("combobox",{name:"选择任务方式"})).toHaveValue("chat");
   const prompt = "仅供自己阅读的任务草稿";
   await page.getByLabel("任务描述").fill(prompt);
   await page.getByRole("button",{name:"开始任务",exact:true}).click();
   await expect(page).toHaveURL(/\/customer\/workbench\/chat$/);
   const input = page.getByPlaceholder("输入消息，Enter 发送，Shift + Enter 换行");
   await expect(input).toHaveValue(prompt);
   await expect(page.getByRole("button",{name:"发送消息"})).toBeEnabled();
   expect(await page.evaluate((secret) => [JSON.stringify(localStorage),JSON.stringify(sessionStorage),location.href].some(value=>value.includes(secret)),prompt)).toBe(false);
   expect(state.detailReads).toBe(0);
   expect(writes).toEqual([]);
   await noOverflow(page);
   await page.screenshot({path:info.outputPath("workbench-chat.png")});
 } finally { finish(); }
});

test("workbench preserves image prompts across a failed assistant catalogue without submitting",async({page})=>{
 await setup(page);
 let attempts = 0;
 const writes:string[] = [];
 await page.route("**/workspace/assistant-catalog?*", route => {
   attempts++;
   return json(route,{detail:"offline"},503);
 });
 await page.reload();
 await expect(page.getByRole("button",{name:"重试助手"})).toBeVisible();
 const text = "初冬的北方森林，深蓝的夜空";
 await page.getByLabel("任务描述").fill(text);
 const before = attempts;
 await page.getByRole("button",{name:"重试助手"}).click();
 await expect.poll(()=>attempts).toBeGreaterThan(before);
 await expect(page.getByLabel("任务描述")).toHaveValue(text);
 page.on("request", request => {
  if(request.method()==="POST" && /workspace|runtime/.test(request.url())) writes.push(request.url());
 });
 await page.getByRole("button",{name:"生成图片",exact:true}).click();
 await expect(page).toHaveURL(/\/customer\/workbench\/images$/);
 await expect(page.getByLabel("生图提示词",{exact:true})).toHaveValue(text);
 expect(writes).toEqual([]);
 await page.reload();
 await expect(page.getByLabel("生图提示词",{exact:true})).toHaveValue("");
 await noOverflow(page);
});

test("workbench carries an editable draft through the full assistant catalogue", async ({page}) => {
 const state = await setup(page);
 await page.getByLabel("任务描述").fill("帮我润色这个标题");
 await page.getByRole("button",{name:"全部助手",exact:true}).click();
 await expect(page.getByText(/选择助手后将带入工作台草稿/)).toBeVisible();
 await page.getByRole("button",{name:"使用助手"}).first().click();
 await expect(page.getByLabel("需要处理的内容")).toHaveValue("帮我润色这个标题");
 expect(state.created).toBe(false);
 expect(state.submitKeys).toHaveLength(0);
});

test('workbench preview and primary flow survive uncertain submission and save',async({page},info)=>{
 const errors:string[]=[];page.on('pageerror',e=>errors.push(e.message));const state=await setup(page,4,true);
 await expect(page.getByRole('heading',{name:'小蓝，今天想做点什么？'})).toBeVisible();await noOverflow(page);
 await page.screenshot({path:info.outputPath('lanmiao-workbench.png'),fullPage:true});
 const a11y=await new AxeBuilder({page}).analyze();expect(a11y.violations.map(v=>({id:v.id,nodes:v.nodes.map(n=>n.target)}))).toEqual([]);
 await page.getByLabel('任务描述').fill('请润色这段介绍');await page.getByRole('combobox',{name:'选择任务方式'}).selectOption(aid);await page.getByRole('button',{name:'开始任务',exact:true}).click();await expect(page).toHaveURL(new RegExp('/assistants/'+aid+'/run'));
 await expect(page.getByLabel('需要处理的内容')).toHaveValue('请润色这段介绍');
 await page.getByText('添加自己的文本资料（可选）',{exact:true}).click();await page.getByRole('button',{name:'选择 TXT / Markdown'}).click();await page.getByRole('checkbox',{name:'写作成果.txt'}).check();await page.getByRole('combobox',{name:'关联项目'}).selectOption(pid);
 await page.getByRole('button',{name:'发送',exact:true}).click();await expect(page.getByRole('alert')).toContainText('可重试本次提交');
 await page.getByRole('button',{name:'发送',exact:true}).click();await expect(page.getByRole('button',{name:'保存成果',exact:true})).toBeVisible();
 expect(state.submitBodies[1].file_ids).toEqual([fid]);expect(state.submitKeys).toHaveLength(2);expect(state.submitKeys[0]).toBe(state.submitKeys[1]);
 await page.getByRole('button',{name:'保存成果',exact:true}).click();await expect(page.getByRole('alert')).toContainText('可重试保存');await page.getByRole('button',{name:'保存成果',exact:true}).click();await expect(page.getByRole('status')).toContainText('加入当前项目');expect(state.projectKinds).toContain('thread');expect(state.projectKinds).toContain('artifact');expect(state.saveKeys[0]).toBe(state.saveKeys[1]);expect(state.submitKeys).toHaveLength(2);await noOverflow(page);
 await page.screenshot({path:info.outputPath('lanmiao-assistant-result.png'),fullPage:true});expect(errors).toEqual([]);
});
test("project follow-up keeps attribution without fetching all tasks or relinking the thread", async ({ page }, info) => {
 const state = await setup(page);
 state.hasThread = true;
 await page.goto(`/customer/workbench/projects/${pid}`);
 await page.getByRole("button", { name:"打开", exact:true }).click();
 await expect(page).toHaveURL(new RegExp(`/sessions/${sid}\\?project=${pid}`));
 const select = page.getByRole("combobox", { name:"关联项目" });
 await expect(select).toHaveValue(pid);
 expect(state.detailReads).toBe(1);
 expect(state.taskLists).toBe(0);
 await page.locator(".run-composer textarea").fill("请继续润色");
 await page.getByRole("button", { name:"发送",exact:true }).click();
 await page.getByRole("button", { name:"保存成果",exact:true }).click();
 await expect(page.getByRole("status")).toContainText("加入当前项目");
 expect(state.submitBodies).toEqual([{ content:"请继续润色", project_id:pid }]);
 expect(state.projectKinds).toEqual(["artifact"]);
 await page.reload();
 await expect(select).toHaveValue(pid);
 expect(state.submitKeys).toHaveLength(1);
 expect(state.taskLists).toBe(0);
 await noOverflow(page);
 await page.screenshot({path: info.outputPath("project-resume.png"), animations:"disabled"});
});

test("pending artifacts are linked only after processing without paying again", async ({ page }) => {
 const state=await setup(page);
 state.hasThread=true;
 const artifact={id:rid,file:{...file,state:"pending"},kind:"text",source_id:rid,source_kind:"message",output_index:0};
 let saved=0, checks=0;
 await page.route("**/workspace/artifacts",route=>{
   saved++;
   return json(route,artifact,201);
 });
 await page.route("**/workspace/artifacts/"+rid,route=>{
   checks++;
   return json(route,{...artifact,file:{...file,state:checks===1?"processing":"ready"}});
 });
 await page.goto(`/customer/workbench/sessions/${sid}?project=${pid}`);
 await page.locator(".run-composer textarea").fill("提炼要点");
 await page.getByRole("button",{name:"发送",exact:true}).click();
 await page.getByRole("button",{name:"保存成果",exact:true}).click();
 await expect(page.getByRole("status")).toContainText("正在处理成果");
 expect(state.projectKinds).toEqual([]);
 await expect(page.getByRole("status")).toContainText("并加入当前项目");
 expect(state.projectKinds).toEqual(["artifact"]);
 expect(saved).toBe(1);
 expect(checks).toBe(2);
 expect(state.submitKeys).toHaveLength(1);
});

test("a removed project must not be silently relinked on resume", async ({page}) => {
 const state=await setup(page);
 await page.goto(`/customer/workbench/sessions/${sid}?project=${pid}`);
 await expect(page.getByRole("alert")).toContainText("原项目已归档");
 await page.locator(".run-composer textarea").fill("不关联项目");
 const send=page.getByRole("button",{name:"发送",exact:true});
 await expect(send).toBeDisabled();
 await page.getByRole("button",{name:"不关联项目继续"}).click();
 await send.click();
 await expect(page.getByRole("button",{name:"保存成果",exact:true})).toBeVisible();
 expect(state.submitBodies).toEqual([{content:"不关联项目"}]);
 expect(state.projectKinds).toEqual([]);
});

test("a project can start an assistant with a single initial link", async ({page}) => {
 const state=await setup(page);
 await page.goto(`/customer/workbench/projects/${pid}`);
 await page.getByRole("button",{name:"使用助手",exact:true}).click();
 await page.getByRole("button",{name:"使用助手"}).first().click();
 await expect(page.getByRole("combobox",{name:"关联项目"})).toHaveValue(pid);
 await page.getByLabel("需要处理的内容").fill("帮我整理这个项目");
 await page.getByRole("button",{name:"发送",exact:true}).click();
 await expect(page.getByRole("button",{name:"保存成果",exact:true})).toBeVisible();
 expect(state.submitBodies[0].project_id).toBe(pid);
 expect(state.projectKinds).toEqual(["thread"]);
});

test('files, project navigation and revocation clear private preview',async({page})=>{
 const state=await setup(page);await page.goto(`/customer/workbench/projects/${pid}`);await page.getByRole('button',{name:'打开',exact:true}).click();await expect(page.getByText('只属于当前用户的资料正文',{exact:true})).toBeVisible();state.revoked=true;await expect(page.getByText('只属于当前用户的资料正文',{exact:true})).toBeHidden({timeout:10000});await expect(page.getByRole('alert')).toContainText('权限已撤回');
 state.revoked=false;await page.locator('input[type=file]').setInputFiles({name:'notes.txt',mimeType:'text/plain',buffer:Buffer.from('my notes')});await expect(page.getByRole('status')).toContainText('上传已受理');expect(state.uploads).toBe(1);await noOverflow(page);
});
for(const role of [1,2,3])test(`role ${role} gets scoped assistant management`,async({page},info)=>{
 const errors:string[]=[];page.on('pageerror',e=>errors.push(e.message));await setup(page,role);await expect(page.getByRole('button',{name:'创建助手',exact:true})).toBeVisible();
 if(role===3){await page.getByRole('tab',{name:'官方启用'}).click();await expect(page.getByRole('button',{name:'接受更新',exact:true})).toBeVisible();await page.getByRole('button',{name:'停用',exact:true}).click();await page.getByRole('button',{name:'确认',exact:true}).click();}
 else{await expect(page.getByRole('tablist')).toHaveCount(0);await expect(page.getByRole('button',{name:'授权范围'}).first()).toBeVisible();await page.getByRole('button',{name:'编辑',exact:true}).first().click();await expect(page.getByRole('checkbox',{name:'允许获准使用者复制提示词配置'})).toBeChecked();await page.getByRole('button',{name:'关闭',exact:true}).last().click();await expect(page.getByLabel('助手名称')).toBeHidden();}
 await noOverflow(page);await page.screenshot({path:info.outputPath(`lanmiao-role-${role}.png`),fullPage:true});expect(errors).toEqual([]);
});
test('device dark appearance stays readable and responsive',async({page},info)=>{
 await page.emulateMedia({colorScheme:'dark'});await setup(page);await expect(page.getByRole('heading',{name:'小蓝，今天想做点什么？'})).toBeVisible();await noOverflow(page);await page.screenshot({path:info.outputPath('lanmiao-dark.png'),fullPage:true});
 const a11y=await new AxeBuilder({page}).analyze();expect(a11y.violations.map(v=>({id:v.id,nodes:v.nodes.map(n=>n.target)}))).toEqual([]);
});
test('assistant editor preserves input on version conflict and reuses draft retry key',async({page})=>{
 await setup(page);const keys:string[]=[];let definition:unknown;
 await page.route('**/api/v1/users/me/workspace/assistants',async route=>{
  if(route.request().method()!=='POST')return route.fallback();keys.push(route.request().headers()['idempotency-key']);definition=route.request().postDataJSON();if(keys.length===1)return json(route,{detail:'暂时无法保存'},503);return json(route,{assistant_id:aid,revision:1,draft_revision:1,definition},201);
 });
 await page.route(`**/assistants/${aid}/save`,route=>json(route,{detail:'草稿版本已更新，请重新载入'},409));
 await page.goto('/customer/workbench/assistants');await page.getByRole('button',{name:'写作润色',exact:true}).click();await page.getByLabel('助手名称').fill('我的写作习惯');
 await page.getByRole('button',{name:'保存草稿',exact:true}).click();await expect(page.getByRole('alert')).toContainText('暂时无法保存');await page.getByRole('button',{name:'保存草稿',exact:true}).click();await expect(page.getByRole('button',{name:'查看历史版本'})).toBeVisible();expect(keys[0]).toBe(keys[1]);
 await page.getByRole('button',{name:'保存可用版本',exact:true}).click();await expect(page.getByRole('alert')).toContainText('草稿版本已更新');await expect(page.getByLabel('助手名称')).toHaveValue('我的写作习惯');await expect(page.getByLabel('助手指令')).toHaveValue(/\{\{content\}\}/);await noOverflow(page);
});
test('refresh after an uncertain paid submission recovers its durable session without resubmitting',async({page})=>{
 const state=await setup(page,4,true);
 await page.getByLabel('任务描述').fill('刷新后仍然只执行一次');await page.getByRole('combobox',{name:'选择任务方式'}).selectOption(aid);await page.getByRole('button',{name:'开始任务',exact:true}).click();await page.getByRole('button',{name:'发送',exact:true}).click();await expect(page.getByRole('alert')).toContainText('可重试本次提交');await expect(page).toHaveURL(new RegExp(`session=${sid}`));
 await page.reload();await expect(page.getByRole('button',{name:'保存成果',exact:true})).toBeVisible();expect(state.submitKeys).toHaveLength(1);expect(state.taskLists).toBe(0);
});
test('retrying a failed project association reuses the saved artifact without another model call',async({page})=>{
 const state=await setup(page);const linkKeys:string[]=[];
 await page.route(`**/projects/${pid}/items`,async route=>{if(route.request().method()!=='POST'||route.request().postDataJSON().kind!=='artifact')return route.fallback();linkKeys.push(route.request().headers()['idempotency-key']);return json(route,linkKeys.length===1?{detail:'项目暂时不可写'}:project,linkKeys.length===1?503:200);});
 await page.getByLabel('任务描述').fill('保存并归入项目');await page.getByRole('combobox',{name:'选择任务方式'}).selectOption(aid);await page.getByRole('button',{name:'开始任务',exact:true}).click();await page.getByRole('combobox',{name:'关联项目'}).selectOption(pid);await page.getByRole('button',{name:'发送',exact:true}).click();await page.getByRole('button',{name:'保存成果',exact:true}).click();
 await expect(page.getByRole('status')).toContainText('成果已保存，');await page.getByRole('button',{name:'重试加入项目',exact:true}).click();await expect(page.getByRole('status')).toContainText('加入当前项目');expect(linkKeys[0]).toBe(linkKeys[1]);expect(state.saveKeys).toHaveLength(1);expect(state.submitKeys).toHaveLength(1);
});

test('responsive content preview and assistant drawer keep actions reachable', async ({page,isMobile},info) => {
 const {expectInsideViewport}=await import('./responsive-layout');
 await setup(page);
 await page.setViewportSize(isMobile?{width:320,height:568}:{width:844,height:390});
 const name='资料-'+ 'A'.repeat(100)+'.txt';
 await page.route(url => url.pathname.startsWith('/api/v1/users/me/workspace/files'), async route => {
  const path=new URL(route.request().url()).pathname;
  if(path.endsWith('/content'))return route.fulfill({contentType:'text/plain',body:'很长的资料正文\n'.repeat(300)});
  return json(route,path.endsWith('/files')?{items:[{...file,name}],next_cursor:''}:{...file,name});
 });
 await page.goto('/customer/workbench/library');
 await page.getByRole('button',{name:'查看 / 下载',exact:true}).click();
 const preview=page.getByRole('dialog',{name});
 await expectInsideViewport(page,preview);
 await expectInsideViewport(page,preview.getByRole('button',{name:'下载原件'}));
 await page.screenshot({path:info.outputPath('content-preview-fit.png'),animations:'disabled'});
 expect(await preview.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBe(true);
 await preview.getByRole('button',{name:'关闭',exact:true}).click();
 await page.goto('/customer/workbench/assistants');
 await page.getByRole('button',{name:'创建助手',exact:true}).click();
 const editor=page.getByRole('dialog',{name:'创建助手'});
 await expectInsideViewport(page,editor);
 await expectInsideViewport(page,editor.getByRole('button',{name:'保存可用版本'}));
 await page.screenshot({path:info.outputPath('assistant-editor-fit.png'),animations:'disabled'});
 await editor.getByLabel('助手名称',{exact:true}).fill('可编辑的小屏助手');
 await editor.getByLabel('助手指令',{exact:true}).fill('请整理以下内容：{{content}}');
 await editor.getByRole('button',{name:'关闭',exact:true}).last().click();
 await expect(editor).toBeHidden();
});
test.describe("local artifact documents", () => {
 // Match content-pages.spec.ts. The worker blocking hook reads navigator.serviceWorker
 // inside opaque sandbox frames. The app has no worker and the preview stays sandboxed.
 test.use({ serviceWorkers: "allow" });

test("project text artifact becomes an editable local page with an original version", async ({ page }, info) => {
  const state = await setup(page);
  const errors:string[] = [];
  page.on("pageerror", e => errors.push(e.message));
  const text = "## 本季进展\n复盘核心指标\n## 后续计划\n优化团队协作";
  await page.route("**/files/*/content?*", route => route.fulfill({contentType:"text/plain",body:text}));
  await page.goto("/customer/workbench/projects/"+pid);
  await expect(page.getByRole("button",{ name:"继续编辑本机内容页" })).toHaveCount(0);
  await page.getByRole("button",{name:"打开",exact:true}).click();
  await page.getByRole("button",{name:"转为内容页",exact:true}).click();
  await expect(page.getByText(/删除原成果后，本机副本仍保留/)).toBeVisible();
  await page.getByLabel("内容页标题",{exact:true}).fill("季度复盘");
  await page.getByRole("button",{name:"确认创建本机副本",exact:true}).click();
  await expect(page).toHaveURL(/\/customer\/workbench\/content-pages$/);
  await expect(page.getByRole("heading",{name:"季度复盘",exact:true})).toBeVisible();
  await expect(page.getByText("图文报告 / 2 个章节",{exact:true})).toBeVisible();
  await expect(page.getByLabel("正文 1",{exact:true})).toHaveValue("复盘核心指标");
  await noOverflow(page);
  await page.screenshot({path:info.outputPath("artifact-page.png"), animations:"disabled"});
  await page.getByLabel("正文 1",{exact:true}).fill("补充人工校对后的本季指标");
  await page.getByRole("button",{name:"应用内容修改", exact:true}).click();
  await expect(page.getByText("已保存到当前浏览器",{exact:true})).toBeVisible();
  await page.getByRole("button",{name:"版本",exact:true}).click();
  await expect(page.getByText("导入原稿",{exact:true})).toBeVisible();
  await page.getByLabel("版本名称",{exact:true}).fill("本季校对稿");
  await page.getByRole("button",{name:"保存版本",exact:true}).click();
  await expect(page.getByText("命名版本已保存在当前浏览器。")).toBeVisible();
  await page.goto("/customer/workbench/projects/"+pid);
  await page.getByRole("button",{name:"继续编辑本机内容页"}).click();
  await expect(page.getByLabel("正文 1",{exact:true})).toHaveValue("补充人工校对后的本季指标");
  await page.getByRole("button",{name:"版本",exact:true}).click();
  await expect(page.getByText("本季校对稿",{exact:true})).toBeVisible();
  await expect(page.getByText("导入原稿",{exact:true})).toBeVisible();
  await page.goto("/customer/workbench/library?artifact="+rid);
  await expect(page.getByRole("button",{name:"继续编辑本机内容页"})).toBeVisible();
  await expect(page.getByRole("button",{name:"转为内容页",exact:true})).toHaveCount(0);
  await page.route("**/api/auth/me",route=>json(route,{sub:aid,username:"另一用户",userType:4,tenantId:pid,tenantName:"蓝喵空间",mfaEnabled:false}));
  await page.goto("/customer/workbench/projects/"+pid);
  await expect(page.getByRole("button",{name:"打开",exact:true})).toBeVisible();
  await expect(page.getByRole("button",{name:"继续编辑本机内容页"})).toHaveCount(0);
  await page.goto("/customer/workbench/library?artifact="+rid);
  await expect(page.getByRole("button",{name:"转为内容页",exact:true})).toBeVisible();
  expect(state.submitBodies).toEqual([]);
  expect(state.saveKeys).toEqual([]);
  expect(errors).toEqual([]);
});

test("expired or unconfirmed artifacts are never imported from the preview",async({page})=>{
  const state=await setup(page);
  await page.goto("/customer/workbench/library?artifact="+rid);
  await page.getByRole("button",{name:"转为内容页",exact:true}).click();
  await page.route("**/workspace/artifacts/"+rid,route=>json(route,{...file,id:rid,kind:"text",file:{...file,state:"failed"}}));
  await page.getByRole("button",{name:"确认创建本机副本",exact:true}).click();
  await expect(page.getByRole("alert")).toContainText("原成果已变更或不可用");
  await page.goto("/customer/workbench/projects/"+pid);
  await expect(page.getByRole("button",{name:"打开",exact:true})).toBeVisible();
  await expect(page.getByRole("button",{name:"继续编辑本机内容页"})).toHaveCount(0);
  expect(state.submitKeys).toHaveLength(0);
});

test("two tabs importing the same full artifact converge on one draft without truncation", async ({page})=>{
 const second = await page.context().newPage();
 try {
   const body = "分段文字".repeat(13000) + "完整原文的末尾";
   for (const sheet of [page,second]) {
     await setup(sheet);
     await sheet.route("**/files/*/content?*", route => route.fulfill({contentType:"text/plain",body}));
     await sheet.goto("/customer/workbench/library?artifact="+rid);
     await expect(sheet.getByText(/仅预览前 50,000/)).toBeVisible();
     await sheet.getByRole("button",{name:"转为内容页",exact:true}).click();
   }
   await Promise.all([page,second].map(sheet=>sheet.getByRole("button",{name:"确认创建本机副本",exact:true}).click()));
   for (const sheet of [page,second]) {
     await expect(sheet.getByLabel("正文 4",{exact:true})).toHaveValue(/完整原文的末尾$/);
     await sheet.getByRole("button",{name:"我的内容页",exact:true}).click();
     await expect(sheet.locator(".cp-saved-list > button")).toHaveCount(1);
   }
 } finally { await second.close(); }
});
});
