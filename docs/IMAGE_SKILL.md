# 给 Agent 安装蓝喵生图

安装后，直接告诉 Agent「画一张水彩风格的海边灯塔，保存在当前项目里」。有了第一张图，还可以说「把刚才那张图改成夜景，保留灯塔和构图」。

Agent 需要能加载 `SKILL.md`、运行 Python 3.9 或更新版本、联网并保存文件。脚本只使用 Python 标准库。只有聊天权限的 Agent 还需要宿主开放脚本执行能力。

## 1. 安装

解压 `lanmiao-image-V2.zip`，将整个 `lanmiao-image` 文件夹放进 Agent 的技能目录。例如，Codex 默认目录下的文件应为 `~/.codex/skills/lanmiao-image/SKILL.md`。如果使用自定义 `CODEX_HOME`，放到其 `skills` 目录下。其他支持 Agent Skills 的工具按各自的技能目录安装。

## 2. 配置自己的地址和密钥

在平台「API 密钥」页面创建或选用有生图权限的密钥，准备好平台的公开 Base URL。在自己电脑的终端里进入刚安装的 `lanmiao-image` 文件夹，运行下面的命令。

```sh
python3 scripts/image.py --configure
```

Windows 可用 `py -3 scripts/image.py --configure`。按提示依次填写以下信息。

| 输入 | 填写方式 |
| --- | --- |
| 网关地址 | 例如 `https://ai.example.com`，请替换为实际地址。也接受带 `/v1` 的地址和完整的 `/v1/images/generations` 地址。本机开发可用 `http://127.0.0.1:19641`。 |
| API 密钥 | 只输入密钥本身，输入时隐藏。不要发到聊天里。 |
| 生图模型 ID | 回车默认使用 `gpt-image-2`。如分组使用其他模型或别名，填写该密钥实际可用的生图模型 ID。 |

配置以明文保存在当前用户的 `~/.config/lanmiao-image/config.json`。请勿分享该文件。重新运行配置命令可更换密钥，删除该文件即可清除本地配置。

如果由宿主管理密钥，可跳过交互配置，在 Agent 的执行环境中同时设置 `LANMIAO_IMAGE_BASE_URL` 和 `LANMIAO_IMAGE_API_KEY`，按需设置 `LANMIAO_IMAGE_MODEL`。环境变量中的地址和密钥成对使用，优先于本地文件。

## 3. 验证与使用

```sh
python3 scripts/image.py --check
```

检查只查询模型列表，不生成图片。`listed: true` 表示当前模型在密钥可见列表中，实际生图权限仍取决于分组和模型能力。如果为 `false`，请核对模型 ID。

重新加载技能或新开一个 Agent 会话。可以直接提出画图要求，也可以在支持显式技能调用的工具中输入 `$lanmiao-image 画一张海边灯塔的水彩插画`。

- 每次生图会将提示词和指定的参考图发送给配置的网关，按平台规则计费。默认生成一张 1024×1024 图片，`auto` 尺寸按 4K 档计费。
- 文生图和改图只使用 SSE 流式请求。网关需要支持 `stream: true` 和 `text/event-stream`。技能收到每张图片的完成事件就保存，若流中断则保留已完成的图片，不会自动改用同步请求。
- 图片默认保存在运行目录的 `generated-images/`，文件名自动区分。可让 Agent 把图片保存到指定目录。部分模型会调整输出尺寸，技能保留接口返回的原图。
- 如果请求超时，先查看平台调用记录再决定是否重新生成，避免重复计费。
