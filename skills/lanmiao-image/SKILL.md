---
name: lanmiao-image
description: 通过蓝喵的 OpenAI Images 接口生成图片或根据本地参考图改图，向用户交付实际图片文件。用于画图、文生图、图生图、制作海报、插画、封面或修改背景等请求。Use for image generation and image editing. 仅讨论方案、编写提示词或开发接口时无需调用。
---

# 蓝喵生图

使用本技能目录下的 `scripts/image.py`。用脚本的绝对路径运行，工作目录保持在用户项目或可交付文件的目录。需要 Python 3.9+、网络访问和写入权限，无需 pip 安装依赖。Windows 可用 `py -3`。

## 调用

- 从用户描述中提取主体、构图、风格、画面文字和尺寸。保留指定文案、语言及限制。用户要求改图时，明确哪些细节需要保留，仅上传用户为本次任务指定的图片。
- 用户要求生成或编辑图片后才提交请求。一次请求默认生成一张 1024x1024 图片。多张使用 `--n`（1–10）。`--size` 接受像素尺寸或 `auto`，蓝喵对 `auto` 按 4K 计费。不要擅自增加张数或分辨率。
- 以下命令中将 `<skill>` 替换为本文件所在目录。复杂提示词用 `--prompt -` 从标准输入传入，避免把用户文字拼成可执行命令。

```sh
python3 "<skill>/scripts/image.py" --prompt "海边灯塔，淡彩水彩插画，柔和晨光，画面无文字"
python3 "<skill>/scripts/image.py" --image "./product.png" --prompt "保留商品形状和商标，把背景换成木质桌面" --size 1024x1536
```

- 无参考图走 `/images/generations`。指定 `--image` 走 `/images/edits`，可重复传入，最多 16 张。可用 `--mask` 指定蒙版。图片须为本地 PNG、JPEG 或 WebP，单图最多 32 MiB，编码后整个请求最多 64 MiB。
- 两个图片接口都使用 `stream: true`，按 SSE 完成事件逐张保存。只交付已完成的图片。若网关返回普通 JSON 或流中断，请报告错误，不要改用同步生图或自动重试。
- 按需使用 `--model`、`--format png|jpeg|webp`、`--background transparent|opaque|auto` 和 `--output-dir`。透明背景使用 PNG 或 WebP。风格写进提示词。
- 读取标准输出 JSON 的 `files`，按宿主支持的方式直接展示、附上或链接这些图片。默认输出到工作目录的 `generated-images/`。仅报告实际保存的数量，不输出 Base64 或虚构图片内容。上游可能调整尺寸，用户指定精确像素时请核对文件的实际尺寸并说明差异。
- 若有错误，保留已生成的文件并说明原因。超时或结果不明时先核对调用记录，以免重复计费。

## 首次配置或排查

缺少配置时，引导用户在自己可信的终端运行 `python3 "<skill>/scripts/image.py" --configure`，输入平台地址、API 密钥和可选模型 ID。密钥保存在用户目录的 `~/.config/lanmiao-image/config.json`，不要在会话中索取、展示或读取密钥内容。

也可以由宿主成对注入 `LANMIAO_IMAGE_BASE_URL` 和 `LANMIAO_IMAGE_API_KEY`，优先于本地文件。可用 `LANMIAO_IMAGE_MODEL` 改默认模型 `gpt-image-2`。仅使用用户配置的网关。

用户要求检查连接或需要排查模型权限时，可运行 `python3 "<skill>/scripts/image.py" --check`。它只查询模型列表，不会生图。列表也含其他类型的模型，不能保证每个模型都支持生图。模型不可用时请用户指定已开通的生图模型 ID。
