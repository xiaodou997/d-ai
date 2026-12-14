# 蓝喵演示文稿验证编辑器

演示文稿的隔离适配层。主 Portal 使用 `PortalPagePanel` 和 DsUI，PPTist 的全局样式、快捷键及 Pinia store 运行在同源 iframe 内。正式试用入口是 `/customer/workbench/presentations`，沿用现有身份和 `customer.workbench` 权限；旧的 `/customer/workbench/presentations/validation` 继续保留。

## 本地体验

在仓库根目录运行：

```sh
bun install --frozen-lockfile
bun run build:presentation-preview
DAI_PORTAL_OUT_DIR=../../release/presentation-preview bunx vite preview --config apps/portal/vite.config.ts --host 127.0.0.1 --port 6902
```

打开 `http://127.0.0.1:6902/presentation-validation.html`。此入口只处理本地样稿，不需要账号或后端，也不会请求项目 AI。首页比较科技蓝图、杂志图文、商务数据三个方向，每套包含封面、内容页和复杂图示；进入编辑后优先恢复该方向的独立草稿。原五页工程通过顶部按钮或 `?sample=legacy` 打开，原草稿不变。正常 `build:frontend` 不包含这个独立 HTML 入口，正式 Portal 路由仍要求登录。

三套样稿的生成、实际渲染器截图、字体与原创配图来源见 [样稿说明](samples/README.md)。返回视觉方向前会等待最新编辑状态保存，避免切换时丢失刚完成的文字修改。

`docs/fixtures/presentations/codex-outline.json` 是五页内容，`codex-changes.json` 是两条带原文检查的修改建议。在侧栏“AI 内容”导入 JSON、预览并应用；可一次撤销。后续可把下载的工程交给 Codex，继续生成同格式的修改建议。当前会话不是常驻模型服务，文件导入负责连接这两个步骤。

## 上游与来源

- PPTist：`pipipi-pikachu/PPTist@04e06cb397b7f146c6e3e4f62ccddc0b72c041d2`，通过 `@dai/pptist` 安装，依赖锁定在 `bun.lock`。许可证为 AGPL-3.0，构建附带上游 `LICENSE.txt`，源仓库为 <https://github.com/pipipi-pikachu/PPTist/tree/04e06cb397b7f146c6e3e4f62ccddc0b72c041d2>。
- 不直接修改 `node_modules`，也不复制上游源码；升级必须同时核对工程版本、适配器和导出结果。
- Vue、Pinia 与主仓库共用已安装版本；第三方源码在单独 Vite 构建中编译，Portal 路由加载后才载入 iframe 包。
- 图标来自 IconPark（Apache-2.0）及 PPTist 自带图标；许可证登记见根目录 `THIRD-PARTY-LICENSES.md`。
- 不打包上游字体和演示素材。原五页样稿指定 `PingFang SC`；新增视觉样稿还使用 `Songti SC` 与 `Menlo`。均使用操作系统字体，不嵌入字体文件。其他系统可能替换字体，中文换行和字重需另验。
- 原五页图片来自仓库已有 `apps/portal/public/brand/dai-icon.png`，嵌入工程并带矩形裁剪。杂志样稿配图通过内置 imagegen 生成；三套视觉方向的文案、版式与形状为本次原创。

## 适配边界

- `snapshot.ts` 替换上游全局 IndexedDB 撤销库，用实例内历史保存页面、主题、标题、尺寸和 v2 风格元数据。父页面负责按身份保存浏览器草稿，两个窗口的保存使用版本检查。
- `services.ts` 禁用上游演示 AI、在线图库和模板服务。CSP 限制 iframe 网络资源。账号和模型凭据不传入 iframe；可选项目 AI 通过父页面现有调用路径执行。
- `useExport.ts` 的构建适配将上游异步下载改为可等待、可返回错误的 Promise。适配依赖精确匹配的源码片段，升级不匹配时构建失败。
- 图标自动导入明确允许处理 `node_modules` 中的 Vue 源码，否则上游工具栏会缺少图标。
- `dai.pptist.v1` 消息校验来源窗口、同源地址和随机通道。命令串行执行，AI 修改比较基准修订；风格预览期间禁止编辑和保存，确认后进入同一撤销历史。
- 工程格式是 `dai.presentation` v1/v2，最多 30 页、每页 100 元素、整体 8 MiB，只接受文字、嵌入的 PNG/JPEG/WebP 图片及基础形状。此验证器不接收任意 PPTX 导入。
- 原五页的两种风格操作调整配色、字体和背景，保留布局与对象 ID。新增三套视觉样稿具有独立构图和复杂图示，供比较、另存和编辑；十页编排器已支持有容量约束的结构化内容，编译生成独立对象；不会自动重排用户已修改的工程。参考截图提炼、个人/租户/官方风格库属于后续任务。
- PPTist 的其他工具可能仍可见；超出上述范围的内容不能通过当前工程校验。应在产品化阶段裁剪工具菜单或扩展相应模型，不能依靠验证版承诺完整编辑能力。

## 验证

```sh
bun run typecheck
bunx vitest run apps/portal/src/features/ai/presentations/document.test.ts apps/portal/src/modules/portalModules.test.ts
bun run build:presentation-preview
# 保持上方 6902 预览服务运行；无系统 Chrome 时先安装 Playwright Chromium。
DAI_E2E_BASE_URL=http://127.0.0.1:6902 DAI_E2E_BROWSER_PATH='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' bunx playwright test --config=e2e/playwright.config.ts e2e/presentations.spec.ts e2e/presentation-visuals.spec.ts e2e/presentation-studio.spec.ts --project=chromium --workers=1
bun run build:frontend
```

浏览器测试覆盖编辑、图标、风格预览、撤销重做、本地恢复、双窗口冲突、工程/PPTX 下载、AI 建议的修订检查，以及 Codex 内容导入时无后端请求。项目 AI 的两项测试使用模拟 SSE，只验证集成行为；真实模型和计费尚未联调。兼容性与实际结果见 `docs/implementation/lanmiao-presentations.md`。

## 十页编排与真实接入

当前风格/编译器为 1.1.0。候选阶段可选择十二种版式方案，主预览与导出继续使用原生 PPTist 场景；图片单独嵌入工程。风格缩略图和十页导航反映当前内容；支持专注预览。1.0.0 工程恢复时保留已有布局。新建本地文稿使用独立草稿，“继续本地草稿”兼容上一轮保存内容。

原创配图保存于 apps/portal/public/presentation-design/assets/，完整生成提示词及来源在同目录上一级 provenance.json。图片使用内置 imagegen 制作并静态发布，本功能没有后台实时生图调用。素材加载失败时使用完整文字版式。

本地打开 `http://127.0.0.1:6902/presentation-validation.html?studio=1`：选择风格、查看十页样页、进入编辑、导出选中文字、导入对话修改并应用。内容由当前对话提供，无后台模型请求。`docs/fixtures/presentations/conversation-ten-slides.json` 可直接导入；`compiled-v2.json` 用于前后端工程契约回归。

登录后的文稿页接入 `/api/v1/users/me/workspace/presentations` 云端工程接口和 `/runtime/v1/presentations/tasks` 异步生成接口。必须先按现有数据库流程应用 schema 55 并运行新后端。模型选项来自本人权限；不向 iframe 传账号凭据。

`metadata.ts` 与实例撤销库共同保存风格元数据。浏览器草稿包含 cloudRevision；云端保存使用 X-Expected-Revision 和 Idempotency-Key，保留最近 20 次云端版本。任务返回候选内容，不直接覆盖画布。当前图片仍在工程内嵌，素材 ID/图表表格/参考图提炼在后续阶段实现。

不要将受限编辑器工具重新暴露给用户而不扩展验证及导出验收：构建适配目前隐藏表格、图表、线条、公式、音视频和动画/批注。旧工程兼容不等于任意 PowerPoint 文件的往返兼容。
