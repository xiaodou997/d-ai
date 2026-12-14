# 蓝喵演示文稿参考项目分析

核对日期：2026-10-20。用途：为浏览器在线编辑、真实 AI 生成和可积累风格库确定技术与产品路线。

建议保留已经验证的 PPTist 编辑器，新增内容规划、风格版式、页面调节和质量检查。重点吸收 Dashi 的参数化页面、PPT Master 的设计规范和结构化生成、Huashu 的视觉方向探索、CyberPPT 的证据追溯。各项目的生成器不直接串联为产品后端。

本次依据官方仓库、关键格式、导出代码与许可文件进行分析，未将所有项目运行同一套素材做效果和耗时排名。截图中的等级是观点，不能证明可编辑性、集成成本或实际交付质量。图中的 `bayu-slide-deck` 暂按 `baoyu-slide-deck` 对照；`md-slides` 存在多个同名项目，分别记录候选，不声称仅凭图片确定了唯一来源。

## 项目比较

下表“借鉴”是针对蓝喵的工程判断。项目提供的能力与蓝喵计划实现的能力分开列出。

| 项目与官方来源 | 当前主要路径 | 蓝喵借鉴内容 | 采用边界 |
| --- | --- | --- | --- |
| [Dashi PPT](https://github.com/chuspeeism/dashi-ppt-skill) | Agent 生成结构化目标与页面，React 网页编辑；本机浏览器配合导出工具生成 PPTX/PDF | 主题与版式目录、页面角色、同内容多版式、有限调节控件、内容字段绑定 | 最贴近产品交互；当前导出子包为专有许可，不作为蓝喵依赖。现有 Vue/PPTist 用自己的版式编译实现相同产品机制 |
| [PPT Master](https://github.com/hugohe3/ppt-master) | 设计规划和 SVG 作者流程，经转换器生成原生 PowerPoint；支持多类模板与原生对象语义 | 固定设计规范、逐页表达任务、复杂图示、稳定元素标识、导出对象语义 | 借鉴规划和表达方法；其 Python/SVG/OOXML 链路不直接等同于当前在线编辑器的数据模型 |
| [Huashu Design](https://github.com/alchaincyf/huashu-design) | 多方向视觉探索、HTML 设计与调参；另有可编辑 PPTX 转换路径 | 先看真实样页再选方向、构图差异、品牌约束、少量有效调参、渲染检查 | 适合作为设计流程参考；HTML 到 PPTX 仍需处理结构与字体约束，不替换现有编辑器 |
| [Guizang PPT Skill](https://github.com/op7418/guizang-ppt-skill) | 杂志、瑞士两类视觉系统的 HTML 演示，配图与演讲者模式 | 字体分工、信息层级、页面节奏、演讲备注、不同内容密度 | 网页动画和演讲运行时不能视为 PowerPoint 导出兼容保证 |
| [Frontend Slides](https://github.com/zarazhangrui/frontend-slides) | 单文件 HTML 演示，风格预览、渐进加载模板、PPT 转网页 | 先生成候选视觉方向、只加载选中风格资料、明确舞台尺寸 | 这里分析原作者仓库，不混入同名 fork 的在线编辑特性；HTML 产物不等于原生可编辑 PPTX |
| [Anthropic pptx](https://github.com/anthropics/skills/tree/main/skills/pptx) | PptxGenJS 新建、OOXML 编辑、内容与文件检查、渲染检查 | 将内容、文件结构、视觉结果分别验收的工程原则 | 子目录明确为专有许可；不复制其脚本、提示词或素材进蓝喵，相关通用检查自行实现 |
| [GordenPPTSkill](https://github.com/GordenSun/GordenPPTSkill) | 对现有 PPTX 模板建立槽位元数据，再按位置、段落、文字 run 修改 | 槽位用途、文本容量、可编辑标记、精确局部修改、授权品牌模板适配 | 脚本与元数据和模板资产的许可不同；内置模板与预览不纳入蓝喵商用风格库 |
| [HTML PPT Skill](https://github.com/lewislulu/html-ppt-skill) | 静态 HTML/CSS/JS，主题、页型、动画与演讲运行时分离 | 风格 token 与版式解耦、页型目录、图片容器、备注与展示内容分离 | 主题切换只解决一部分视觉问题；HTML/CSS 动效不列为首版 PPTX 能力 |
| [MiniMax pptx-generator](https://github.com/MiniMax-AI/skills/tree/main/skills/pptx-generator) | PptxGenJS 原生生成，模板 XML 编辑，包含页型和设计规范 | 原生图表、文字/形状/表格输出、页型规划、导出回归样本 | 比较接近现有 PptxGenJS 导出路线；作为规则和测试参考，不额外引入一套在线编辑源 |
| [Baoyu slide deck](https://github.com/JimLiu/baoyu-skills/tree/main/skills/baoyu-slide-deck) | 逐页生成图片，再合并 PDF/PPTX | 风格的材质、情绪、字体气质和密度维度；配图提示与参考图管理 | 当前 `merge-to-pptx.ts` 对每页调用整页 `addImage`；适合作为配图/视觉方向参考，不能满足逐项编辑正文的核心路径 |
| [CyberPPT](https://github.com/crazyykhllc-bit/CyberPPT) | 证据分析、故事线、逐页视觉蓝图，再混合还原为 PPTX | 事实与来源绑定、复杂关系图、容器内溢出、关键文字可编辑、图表语义检查 | 更适合阅读型、咨询型报告；逐页生图再重建的成本和误差不作为默认路径 |
| [md-slides 候选](https://github.com/zl190/md-slides) | Markdown 内容，经 Marp、Beamer、python-pptx 或 reveal.js 输出 | 文本导入、受众与语言约束、稳定结构、快速内容草稿 | 截图名称不唯一；可编辑性取决于实际输出工具。另一候选是 [claude-office-skills/md-slides](https://github.com/claude-office-skills/skills/tree/main/md-slides)，主要为 Marp 工作流 |

## 最值得吸收的具体机制

### 参数化页面与自由编辑共存

Dashi 的 `layout-manifest.json` 把页面角色、字段、控件范围和内容数量关联起来；本次快照包含 1020 个布局项。`goal-spec.schema.json` 区分共用内容与多个版式变体，同时提供受限的定制构图描述。价值在于“内容不变时可以更换表达方式”和“控件知道哪些值可以调整”，不是模板数量本身。[页面目录](https://github.com/chuspeeism/dashi-ppt-skill/blob/main/skills/dashi-ppt/project/layout-manifest.json)、[目标格式](https://github.com/chuspeeism/dashi-ppt-skill/blob/main/skills/dashi-ppt/references/goal-spec.schema.json)

蓝喵应先实现布局类型、图文比例、内容密度、重点内容、图片裁剪等少量控件，内部编译为 PPTist 的可编辑对象。用户自由移动对象后，必须保留手动覆盖并标记相关参数绑定状态；不能下一次调参时整页重建，悄悄丢掉人工调整。减少模块数量时也不能静默删正文。

### 风格规范先于整稿生成

Huashu 和 Frontend Slides 都强调让用户看到可比较的真实视觉方向；PPT Master 将表达和导出语义落实到设计规范与作者流程。这支持我们已经做出的三方向验证，但正式版本的样页必须使用本次用户内容，并由同一套版式与编辑器渲染。[Huashu 方向流程](https://github.com/alchaincyf/huashu-design/blob/master/references/directions.md)、[Frontend Slides](https://github.com/zarazhangrui/frontend-slides/blob/main/SKILL.md)、[PPT Master 语义标记](https://github.com/hugohe3/ppt-master/blob/main/skills/ppt-master/references/semantic-svg.md)

蓝喵首版按需推荐三个方向，用户已选品牌风格时直接复用该版本。首次只生成少量代表页，确认后生成整稿；单页替代版式按需生成，控制模型调用与等待时间。

### 复杂度来自信息表达

演讲型和阅读汇报型文稿需要不同密度。Guizang 的杂志与瑞士排版适合建立表达节奏；CyberPPT 的证据表与图表检查更适合复杂报告。蓝喵要把结论、证据、关系、数据和行动映射到相应页型，避免所有内容都变成卡片，或者所有主题都用高密度咨询页。[Guizang](https://github.com/op7418/guizang-ppt-skill)、[CyberPPT](https://github.com/crazyykhllc-bit/CyberPPT)

关键数字应关联原始数据和来源。缺资料时显示待补充内容；产品示例与用户真实数据分开。图片负责摄影、插画和纹理，主要文字和业务图示保持可编辑。

## 许可与采用决策

许可必须核对具体文件及版本，不能只看仓库顶部标识。

- **Dashi**：根仓库为 AGPL-3.0；当前 `html-deck-to-pptx` 子包明确为专有许可，限制用于其他产品及单独提取。说明提到历史 v0.2.7 及以前曾采用 MIT，但本次未评估该历史实现的功能与维护成本，不据此规划绕回旧版本。蓝喵继续使用现有导出链路。[子包许可](https://github.com/chuspeeism/dashi-ppt-skill/blob/main/skills/dashi-ppt/project/packages/html-deck-to-pptx/LICENSE)
- **GordenPPTSkill**：`LICENSE` 和 `NOTICE` 区分代码/元数据与模板视觉资产；模板及其预览被限定为非商业用途。README 又使用更宽泛的非商用表述，因此直接采用具体代码前还应按文件确认授权范围；现阶段只借鉴槽位方法，自建或使用用户授权的模板。[许可](https://github.com/GordenSun/GordenPPTSkill/blob/main/LICENSE)、[模板通知](https://github.com/GordenSun/GordenPPTSkill/blob/main/NOTICE.md)
- **Anthropic pptx**：当前子目录明确为 Proprietary，并对复制、衍生和分发列出限制，不能把公开可读当成可自由集成。蓝喵不引入其代码、提示词或校验脚本。[该技能许可](https://github.com/anthropics/skills/blob/main/skills/pptx/LICENSE.txt)
- **其他项目**：PPT Master、Huashu、Frontend Slides、HTML PPT、MiniMax skills、Baoyu skills、CyberPPT 的所查根许可为 MIT；Guizang 为 AGPL-3.0。许可仍需下钻到被采用的图片、字体、品牌示例和依赖。`zl190/md-slides` README 声明 MIT，但所查文件树没有独立 LICENSE，直接复制前需补确认。这里只做研究，不增加这些项目的运行依赖。

## 与 D-AI 当前实现的对应

| 当前事实 | 对真实接入的影响 |
| --- | --- |
| [文稿验证器](../apps/portal/src/features/ai/presentations/document.ts) 只接收文字、图片、基础形状，并删除备注/动画 | 需要工程 v2、受控迁移与按能力扩展；上游有图表工具，不代表当前产品已接入 |
| [AI 内容解析](../apps/portal/src/features/ai/presentations/ai.ts) 主要是固定五页标题/正文和定点改字 | 需要通用大纲、每页表达任务、内容字段、版式计划和编辑动作格式 |
| [三套视觉样稿](../apps/presentation-editor/samples/README.md) 是固定内容的作者脚本 | 需要抽出可复用的版式、容量约束、控件和素材规则，才能稳定处理新内容 |
| [当前风格操作](../apps/portal/src/features/ai/presentations/styles.ts) 主要改配色、字体与背景 | 必须补 token 到实际对象/富文本的绑定、布局变更预览与手动覆盖保护 |
| [素材库](../internal/ai/workspace/application/assets.go) 当前接收文本和图片 | 工程快照、文稿素材引用、presentation 成果、官方风格资产需要专门契约 |
| [异步任务](../internal/ai/asynctask/registry.go) 和 [助手运行](../internal/ai/console/assistant_task.go) 已有身份、计费与不盲目重试规则 | 复用底层执行路径，新增演示文稿阶段编排；不把整套 Skill 的 shell 任务直接暴露给在线用户 |

## 技术路线取舍

| 路线 | 主要收益 | 代价 | 决策 |
| --- | --- | --- | --- |
| PPTist 原生场景加声明式版式 | 复用已验证编辑、撤销、预览、导出；适合当前 Vue Portal | 需建设自己的版式和内容容量系统 | 首选 |
| Dashi 整套网页生成器 | 页面调节产品形态成熟，已有大量布局 | React/HTML 与 PPTist 双模型、导出专有许可、服务化改造 | 作为交互与格式研究对象 |
| PPT Master SVG 生成链路 | 复杂矢量及原生 PPTX 表达丰富 | Python 工具链与在线编辑模型适配成本 | 后续独立高级生成/导入能力候选，先做兼容验证 |
| 每页生图再合并或还原 | 容易探索强视觉方向 | 文本难改、还原误差、多次模型成本 | 配图与可选视觉草图用途 |
| Markdown 直接转演示 | 输入稳定、适合技术内容和快速草稿 | 自由版式和逐元素编辑能力随工具变化 | 导入与内容层参考 |

推荐架构、风格格式、云端保存、任务恢复、阶段交付和验收条件见 [完整开发方案](LANMIAO_PRESENTATIONS_DESIGN.md)。

## 本次核对版本

记录版本用于复查，不表示已安装或引入依赖。文件级结论应连同该版本的许可一起复核。

| 仓库 | 核对提交 |
| --- | --- |
| chuspeeism/dashi-ppt-skill | `21dc7e5fc8c3a0d7f6a94948153dd1ee954f4e64` |
| hugohe3/ppt-master | `c350bc31e6d43b7bcf5234183d650ba8f9f4c9d7` |
| alchaincyf/huashu-design | `798c4235ebff03d5c45e3c8affdf5e9d18f9dfa7` |
| op7418/guizang-ppt-skill | `c91369c449d34755d320a8b81d0734000d99d1ab` |
| zarazhangrui/frontend-slides | `9906a34d640d2111f724544cbc50f7f130569ae1` |
| GordenSun/GordenPPTSkill | `7d4a61cbd8363b92e4a30784f8ca460a0a2b0a33` |
| lewislulu/html-ppt-skill | `fd1629067909ff55b36b905476de4e5f26062a1f` |
| MiniMax-AI/skills | `60aaae52bb2af8162732751a4332f62a5fef518b` |
| JimLiu/baoyu-skills | `1567581c26ec29f4216c6e6835415bf30343b0e3` |
| crazyykhllc-bit/CyberPPT | `980e5576565f0673c67ee41b01d20ed66cb8417c` |
| zl190/md-slides | `e5d3f55f3e94cc1c28e6a6cd3a75af219c5a0086` |
| anthropics/skills | `dbd4588f9e1033efb41dad4bef2f7947c8993d44` |

`claude-office-skills/skills/md-slides` 作为同名候选补充读取，不用于定位截图的唯一来源，也不作为直接代码采用依据。
