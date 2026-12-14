# 本地 AI PPT 产品路线与候选

更新日期：2026-10-21

独立 PPT 项目以本地编辑为主要使用方式，AI 辅助生成、理解和修改。建议优先复用成熟桌面编辑器或通过插件操作已打开的 PowerPoint；网页可用于产品介绍、模板浏览和可选分享。D-AI 的网页内容页规划见 [功能方案](LANMIAO_CONTENT_PAGES_DESIGN.md)。

## 本地的三个层次

| 层次 | 含义 | 本项目取向 |
| --- | --- | --- |
| 本地文件 | PPTX、素材、恢复副本保存在用户电脑 | 作为基础要求，支持明确的另存和备份 |
| 本地编辑 | 排版、编辑、预览、保存和放映在本机 | 作为基础要求，基本编辑不依赖 AI 或云端 |
| 本地 AI | 推理使用本机模型，选中内容不发送到云端 | 可选模式，同时允许用户主动选择远程模型 |

本地编辑软件可以采用 Web 技术制作界面，但需要成熟的文档处理内核。把简化网页编辑器装进 Electron 或 Tauri，不会自动获得 PPTX 动画、母版或字体兼容能力。

完全离线模式还要求模型、字体、模板和图片来源都可离线使用。连接本地文本模型后若仍启用在线搜图、联网检索或远程生图，就不能描述为全部离线。具体模型规模由目标电脑与测试结果决定，不预设所有用户都能运行同一模型。

## 商用与开源候选

以下核对的是当前官方文档和仓库声明；没有据此认定已通过用户的复杂教学课件测试。

| 候选 | 已核实的能力 | AI 与文件位置 | 适合借鉴的部分 | 需要验证的边界 |
| --- | --- | --- | --- | --- |
| PowerPoint 与 Copilot | 在 PowerPoint 中生成、理解和改写内容；官方明确需要网络连接 | 桌面编辑，Copilot 为在线服务 | 原生编辑体验和 AI 工作流 | 具体账号与功能要求，复杂动画修改能力；不属于离线 AI |
| Claude for PowerPoint | PowerPoint 插件，支持具体幻灯片修改、模板感知、原生图表和生成文稿；支持 Mac 与 Windows 的指定版本 | 在 PowerPoint 内操作，使用 Claude 或其受支持云端平台 | 局部改稿、直接操作现有文稿、保留工作上下文 | 这些功能说明不等于复杂动画保真承诺，课件修改后必须另验；不是本地推理 |
| ONLYOFFICE Desktop Editors 与 AI 插件 | 开源桌面编辑器可离线编辑 PPTX；AI 插件支持演示文稿及 Ollama 本地模型 | 文件在本机，模型可选择本地或远程 | 独立桌面应用、可切换模型、成熟文档内核 | 对真实课件的往返兼容；AI 能操作哪些对象和动画；版本与插件能力 |
| Presenton | 开源生成与编辑工具，提供桌面版及本地 Docker，支持 Ollama/LM Studio 和 PPTX/PDF 导出 | 可本地部署；完全本地取决于文本、图像和搜索提供方配置 | 生成工作流、网页排版、模板、桌面包装 | 任意已有 PPTX 的复杂动画无损编辑未由这些能力证明 |
| kzarzycki/powerpoint-mcp | MIT；通过 Office.js 操作已打开的 PowerPoint；Mac 为主要平台 | 本地桥接，模型由所连接的 AI 客户端决定 | Mac 上连接已有 PowerPoint，获取选择与局部修改 | README 明确稳定 API 不提供动画操作；Windows 标为未测试 |
| GongRzhe/Office-PowerPoint-MCP-Server | 基于 python-pptx 的本地文件创建、读取和编辑工具 | 本地处理文件，推理位置由 AI 客户端决定 | 批量文件操作和结构化工具设计 | 不是完整桌面可视化编辑器；动画与复杂文件保真需源码及样本验证 |

来源：

- [Microsoft Copilot in PowerPoint FAQ](https://support.microsoft.com/en-gb/powerpoint/frequently-asked-questions-about-copilot-in-powerpoint?nochrome=true)。
- [Claude for PowerPoint 官方文档](https://claude.com/docs/office-agents/powerpoint)；[Microsoft Marketplace](https://marketplace.microsoft.com/en-us/product/WA200010001?tab=Overview) 明示该插件可读取和修改文稿，并通过互联网发送数据。
- [ONLYOFFICE Desktop Editors 仓库](https://github.com/ONLYOFFICE/DesktopEditors)、[AI FAQ](https://api.onlyoffice.com/docs/ai/more-information/faq)、[Ollama 桌面接入指南](https://www.onlyoffice.com/blog/2025/02/how-to-connect-ollama-to-onlyoffice)。旧接入指南中的版本与功能列表按当前 FAQ 补充，不将其历史限制当作当前全部能力。
- [Presenton 仓库](https://github.com/presenton/presenton)、[官方网站](https://presenton.ai/)、[本地 Ollama 配置说明](https://presenton.ai/blogs/generating-ai-presentations-locally-with-ollama-a-complete-developer-guide)。
- [PowerPoint MCP](https://github.com/kzarzycki/powerpoint-mcp)，尤其是 Platform Support 和 Limitations。
- [Office PowerPoint MCP Server](https://github.com/GongRzhe/Office-PowerPoint-MCP-Server)。

采用源码前按具体版本和被使用文件核对许可：ONLYOFFICE Desktop Editors 根项目声明 AGPL-3.0，Presenton 声明 Apache-2.0，kzarzycki 的项目声明 MIT。字体、模板、第三方资产及商业接口另行核对。此处没有购买、安装或接入任何候选。

## 路线选择

### 已有 PowerPoint 用户

优先验证“本地 AI 助手或插件加现有 PowerPoint”。用户继续使用熟悉的编辑、动画和放映界面；AI 通过有能力约束的接口执行局部修改。这样可减少将文件来回转换到另一编辑模型的次数，但仍必须验证每一种修改是否影响原有动画或对象。

当前 Mac 可从 Office.js 插件或上述本地桥接方案入手。涉及动画时不能推断“界面有此功能”就等于插件 API 可以控制。若动画自动编排是硬要求，必须先证明 Mac 上有稳定可维护的实现路径；不能拿 Windows 专有自动化当作跨平台方案。

### 需要独立桌面软件

优先验证 ONLYOFFICE Desktop Editors 与本地 AI 的组合。先测原始 PPTX 的打开、修改、另存和放映，再验证插件能否完成目标动作。通过后决定采用插件扩展还是做自己的应用分发与定制。

Presenton 适合单独测试“按资料生成新 PPT”这一方向，并学习桌面生成器的产品流程。选型时分别评估新稿生成和已有复杂课件修改，不能用生成样稿的视觉效果替代兼容验收。

### 当前建议

产品形态采用本地优先，不把完整 PPT 编辑功能重新并回 D-AI。技术路线先比较“PowerPoint 插件”和“ONLYOFFICE 桌面扩展”；Presenton 作为生成能力对照。暂不自行建设全部编辑、动画与导出内核。

模型接入设计成可替换提供方：本机模型、本地网络内模型、用户明确选择的在线模型。默认只向选定提供方发送完成当前动作所需的内容；切换提供方时清楚展示本次处理位置。

## 独立项目首轮验证

| 验证项 | 通过标准 |
| --- | --- |
| 原始文件往返 | 三份用户课件的文字、图片、表格、版式和关键动画在另存后仍符合原稿 |
| 局部修改 | 改标题、改一个段落、换图和增补一页后，无关页面保持原状 |
| 对象与动画关系 | 修改对象后动画仍指向正确目标；无法支持的动作明确禁用或交由人工 |
| 恢复与保存 | 另存副本、撤销、崩溃恢复、外部文件变化提示均有效 |
| 本地 AI | 选定本地模型可以完成至少一项真实改稿任务，显示实际耗时与处理位置 |
| 课堂使用 | 文件离线打开、放映和讲解步骤可用；模型不可用不影响编辑 |

先在用户当前 Mac 上完成验证；面向教师推广前再确定 Windows 目标版本。正式选型依据兼容结果、AI 操作覆盖、维护成本、许可和分发方式，不能仅按仓库功能列表决定。

## 初始产品功能

首版聚焦打开本地 PPTX、缩略图与对象选择、AI 解释/改写选中内容、替换图片建议、根据模板补一页、修改预览、撤销和另存。讲稿与资料出处可以作为辅助信息保存。

自动重排整稿、动画批量编排、母版重建和复杂图表修改属于下一层能力，须在所选引擎与平台上逐项验证。风格库优先积累用户自己的模板、字体和品牌规则，不从原稿中自动公开提取素材。

创建独立仓库时再确定名称、安装包技术与目标操作系统。本次仅记录研究和交接边界，不创建独立聊天或新仓库。
