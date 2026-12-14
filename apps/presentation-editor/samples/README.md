# 蓝喵视觉样稿

2026-10-20 为演示文稿验证页制作的三组原创样稿。采用相同产品规划内容，每组包含封面、内容页和复杂图示页，用于比较构图、字体、图文关系与信息组织。它们是风格库的视觉验证素材，不是已完成的云端风格资源或通用内容自动排版器。

## 三个方向

| 方向 | 设计规则 | 复杂页 |
| --- | --- | --- |
| 科技蓝图 | 深色网格、青色细线、大字标题、分层几何结构 | 素材输入、叙事、排版、编辑与风格库反馈关系图 |
| 杂志图文 | 暖纸色、衬线标题、原创摄影、不对称分栏 | 内容与风格汇合后进入叙事、设计、交付的流程 |
| 商务数据 | 白底与森林绿、强数字层级、细分隔线、紧凑信息网格 | 人、AI 与阶段产出的协作矩阵 |

文案为蓝喵产品构想，页脚有明确标识。商务方向的 04 / 02 / 02 分别表示四个创作阶段、两种参与角色、两类保存交付格式，不是虚构的经营业绩。矩阵由独立文字与形状构成，不是 PowerPoint 原生表格。

文字、背景之外的几何形状和图示均保留为 PPTist 对象。杂志封面的摄影是独立图片，标题未烧录在图片中。样稿采用系统 `PingFang SC`、`Songti SC`、`Menlo`，不打包或嵌入字体，跨系统需检查替代字体。每页不超过 53 个对象，单份工程不超过 8 MiB。

## 生成与预览

在仓库根目录运行：

```sh
node apps/presentation-editor/samples/build.mjs
bun run build:presentation-preview
DAI_PORTAL_OUT_DIR=../../release/presentation-preview bunx vite preview --config apps/portal/vite.config.ts --host 127.0.0.1 --port 6902
```

保持预览服务运行，在另一个终端生成缩略图：

```sh
node apps/presentation-editor/samples/render.mjs
# 将新缩略图纳入预览构建
bun run build:presentation-preview
```

`render.mjs` 使用系统 Chrome；可用 `DAI_E2E_BROWSER_PATH` 覆盖可执行文件路径，用 `DAI_E2E_BASE_URL` 覆盖预览地址。它通过实际 PPTist `ThumbnailSlide` 渲染器截图，预览和编辑不使用两套布局实现。

生成文件位于 `apps/portal/public/presentation-samples/`：三份 JSON 工程、九张 PNG 预览。打开 `/presentation-validation.html` 比较样页；`?sample=blueprint`、`?sample=editorial`、`?sample=business` 直接进入对应编辑器。每个方向使用独立的本地草稿键。旧五页工程保留在 `?sample=legacy`，其草稿键不变。

## 参考与素材来源

- 参考 [PPT Master](https://github.com/hugohe3/ppt-master) 的设计规范、页型组织及复杂图示表达方法；本轮没有复制其模板、图片或源代码，也没有将其命令行生成工具作为运行依赖。
- 页面内容、版式和原生形状由当前 Codex 对话编写，生成器保存在 `build.mjs`。
- 杂志封面图片：`assets/editorial-still-life.png`，1122 × 1402。2026-10-20 通过内置 `imagegen` 工具生成，无外部参考图片。使用模式为 `builtin`，未触发 D-AI 项目模型调用。
- 字体由运行设备提供；字体替换、PPTX 在 PowerPoint 中的实际编辑和跨平台布局仍需单独验收。

图片生成时使用的完整提示词：

> Use case: photorealistic-natural. Create one premium editorial photograph as a supporting image for a Chinese presentation about turning ideas into designed slides. Portrait 4:5 composition. A considered still life on a warm ivory architect's worktable: several blank heavyweight paper sheets and a small folded paper maquette creating a confident architectural rhythm; one translucent cobalt-blue glass prism and a terracotta pencil as restrained accents. Rich paper grain, soft directional daylight from the upper left, warm limestone background, elegant deep shadows, quiet luxury, tactile and real, art-directed magazine photography. Keep the important objects within the middle 70% for flexible vertical cropping. Background must be coherent edge to edge. This is an illustration of the creative process, not a screenshot or an interface. No letters, no numbers, no logos, no watermarks, no pseudo-text, no people, no computers. Deliver a single photographic scene, not a collage or slide; all titles will be editable text added separately.

浏览器验证与导出记录见 [实施与验收清单](../../../docs/implementation/lanmiao-presentations.md)。
