#!/usr/bin/env python3
"""Generate and edit images through the LanMiao OpenAI Images gateway."""

import argparse
import base64
import getpass
import json
import os
import re
import sys
import tempfile
from http.client import HTTPException
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

CONFIG = Path.home() / ".config" / "lanmiao-image" / "config.json"
DEFAULT_MODEL = "gpt-image-2"
MIB = 1024 * 1024


class ImageError(Exception):
    pass


def api_root(address):
    """Accept the public root, a versioned base, or a full Images endpoint."""
    address = address.strip().rstrip("/")
    try:
        url = urlsplit(address)
        _ = url.port
    except ValueError:
        raise ImageError("网关地址无效。") from None
    local = url.hostname in ("localhost", "127.0.0.1", "::1")
    if not url.hostname or (url.scheme != "https" and not (local and url.scheme == "http")):
        raise ImageError("请填写 HTTPS 网关地址。本机调试允许使用 HTTP。")
    if url.username is not None or "?" in address or "#" in address or re.search(r"[\s\\]", address):
        raise ImageError("网关地址不能含凭据、查询参数、锚点、空格或反斜杠。")
    for suffix in ("/images/generations", "/images/edits"):
        if url.path.endswith(suffix):
            return address[:-len(suffix)]
    return address if url.path.endswith("/v1") else address + "/v1"


def credentials(address, key):
    if not address or not key:
        raise ImageError("请运行 --configure，或同时设置 LANMIAO_IMAGE_BASE_URL 和 LANMIAO_IMAGE_API_KEY。")
    if not key.isascii() or not key.isprintable() or " " in key:
        raise ImageError("API 密钥格式无效，请只填写密钥本身。")
    return api_root(address), key


def configure():
    if not sys.stdin.isatty():
        raise ImageError("请在个人终端中运行 --configure，或通过环境变量配置。")
    address = input("网关地址（含 https://）: ").strip()
    key = getpass.getpass("API 密钥（隐藏输入）: ").strip()
    credentials(address, key)
    model = input(f"生图模型 ID（回车默认 {DEFAULT_MODEL}）: ").strip() or DEFAULT_MODEL
    CONFIG.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    # NamedTemporaryFile creates a private file, including on reconfiguration.
    with tempfile.NamedTemporaryFile("w", dir=CONFIG.parent, delete=False, encoding="utf-8") as f:
        json.dump({"base_url": address, "api_key": key, "model": model}, f)
    os.replace(f.name, CONFIG)
    print(f"配置已保存到 {CONFIG}。可用 --check 查询当前密钥可用的模型。")


def settings(model):
    address = os.getenv("LANMIAO_IMAGE_BASE_URL")
    key = os.getenv("LANMIAO_IMAGE_API_KEY")
    saved_model = None
    # Never pair a new endpoint with a key saved for another endpoint.
    if address is None and key is None and CONFIG.exists():
        try:
            config = json.loads(CONFIG.read_text(encoding="utf-8"))
            address, key = config.get("base_url"), config.get("api_key")
            saved_model = config.get("model", "")
            if not all(isinstance(v, str) for v in (address, key, saved_model)):
                raise ValueError()
        except (AttributeError, ValueError):
            raise ImageError("配置文件格式无效，请重新运行 --configure。") from None
    root, key = credentials(address, key)
    return root, key, model or os.getenv("LANMIAO_IMAGE_MODEL") or saved_model or DEFAULT_MODEL


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def sse_events(response):
    """Read one complete SSE event at a time, including multi-line data."""
    if response.headers.get_content_type() != "text/event-stream":
        raise ImageError("网关没有返回 SSE 流，请核对调用记录。不会改用同步请求。")
    event, data = b"", []
    limit = 256 * MIB
    remaining = limit
    while True:
        line = response.readline(remaining + 1)
        if not line:
            if data or event:
                raise ImageError("SSE 事件未接收完整，请核对调用记录。")
            return
        remaining -= len(line)
        if remaining < 0:
            raise ImageError("单个 SSE 事件超过 256 MiB，无法处理。")
        line = line.rstrip(b"\r\n")
        if line:
            field, _, value = line.partition(b":")
            if field == b"event":
                event = value.strip()
            elif field == b"data":
                data.append(value.lstrip(b" "))
            continue
        remaining = limit
        name, raw = event, b"\n".join(data).strip()
        event, data = b"", []
        if name == b"error" or name.endswith(b".failed"):
            raise ImageError("生图流返回错误，请检查平台调用记录。")
        if raw == b"[DONE]":
            return
        if not raw or name in (b"ping", b"heartbeat"):
            continue
        try:
            payload = json.loads(raw)
        except ValueError:
            raise ImageError("生图流中的 JSON 事件无效。") from None
        if not isinstance(payload, dict):
            raise ImageError("生图流中的事件格式无效。")
        yield name, payload


def stream_images(response):
    completed = ("image_generation.completed", "image_edit.completed")
    for name, payload in sse_events(response):
        kind = payload.get("type") or name.decode("utf-8", errors="replace")
        if payload.get("error") or kind in ("error", "image_generation.failed", "image_edit.failed"):
            raise ImageError("生图流返回错误，请检查平台调用记录。")
        if kind not in completed and payload.get("object") != "image.generation.result":
            continue  # Heartbeats and partial images are not deliverables.
        if isinstance(payload.get("data"), list):
            yield from payload["data"]
        else:
            yield payload


def request_items(url, key, body=None):
    # Only the GET /models check uses a JSON response. Both image POSTs require SSE.
    accept = "text/event-stream" if body is not None else "application/json"
    headers = {"Accept": accept, "User-Agent": "LanMiao-Image/1.0"}
    req = Request(url, data=body, headers=headers)
    req.add_unredirected_header("Authorization", "Bearer " + key)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with build_opener(NoRedirect).open(req, timeout=300 if body is not None else 30) as response:
            if body is not None:
                yield from stream_images(response)
                return
            raw = response.read(8 * MIB + 1)
    except HTTPError as exc:
        exc.close()
        hint = {
            400: "请检查提示词、尺寸和模型参数。",
            401: "请检查 API 密钥。",
            402: "请检查余额和配额。",
            403: "请检查网关访问策略、密钥分组和模型权限。",
            404: "请检查网关地址和模型 ID，可用 --check 查询。",
            413: "参考图过大，请压缩或减少张数。",
            429: "已达到限流或配额，请稍后再试。",
        }.get(exc.code, "请检查网关和上游服务。")
        if 300 <= exc.code < 400:
            hint = "已拒绝重定向，请直接配置最终网关地址。"
        raise ImageError(f"HTTP {exc.code}。{hint}") from None
    except (OSError, HTTPException):
        raise ImageError("网关连接失败、超时或中断。请求可能已送达，请先核对记录。") from None
    if len(raw) > 8 * MIB:
        raise ImageError("模型列表超过 8 MiB，无法处理。")
    try:
        result = json.loads(raw)
    except ValueError:
        raise ImageError("网关未返回 JSON，请检查地址是否指向模型 API。") from None
    if not isinstance(result, dict) or result.get("error") or not isinstance(result.get("data"), list):
        raise ImageError("网关未返回有效的 data 数组，请检查调用记录。")
    yield from result["data"]


def image_format(data):
    if data.startswith(b"\x89PNG\r\n\x1a\n"):
        return "png"
    if data.startswith(b"\xff\xd8\xff"):
        return "jpeg"
    if data.startswith(b"RIFF") and data[8:12] == b"WEBP":
        return "webp"
    raise ImageError("无法识别图片格式，仅支持 PNG、JPEG 和 WebP。")


def image_source(path):
    if not path.is_file() or path.stat().st_size > 32 * MIB:
        raise ImageError("请指定存在的本地图片文件，单张不超过 32 MiB。")
    data = path.read_bytes()
    mime = image_format(data)
    encoded = base64.b64encode(data).decode("ascii")
    return {"image_url": f"data:image/{mime};base64,{encoded}"}


def payload(args, model):
    prompt = sys.stdin.read() if args.prompt == "-" else args.prompt
    if not prompt.strip():
        raise ImageError("提示词不能为空。")
    size = args.size.lower()
    if size != "auto":
        match = re.fullmatch(r"([1-9]\d{0,6})x([1-9]\d{0,6})", size)
        if not match or int(match[1]) * int(match[2]) > 3840 * 2160:
            raise ImageError("尺寸请用 宽x高（如 1024x1024）或 auto，总像素不得超过 3840×2160。")
    if args.mask and not args.image:
        raise ImageError("--mask 需配合 --image 使用。")
    if args.format == "jpeg" and args.background == "transparent":
        raise ImageError("透明背景请选择 PNG 或 WebP。")
    doc = {
        "model": model, "prompt": prompt, "size": size, "n": args.n,
        "stream": True, "response_format": "b64_json",
    }
    if args.format:
        doc["output_format"] = args.format
    if args.background:
        doc["background"] = args.background
    if args.image:
        if len(args.image) > 16:
            raise ImageError("最多可提供 16 张参考图。")
        inputs = args.image + ([args.mask] if args.mask else [])
        # Base64 needs four bytes for every three input bytes.
        if sum(p.stat().st_size for p in inputs) > 48 * MIB:
            raise ImageError("参考图编码后超过 64 MiB，请压缩或减少张数。")
        doc["images"] = [image_source(p) for p in args.image]
        if args.mask:
            doc["mask"] = image_source(args.mask)
    body = json.dumps(doc, ensure_ascii=False).encode("utf-8")
    if len(body) > 64 * MIB:
        raise ImageError("请求超过 64 MiB，请压缩图片或缩短提示词。")
    return body


def save_image(item, directory):
    value = item.get("b64_json") if isinstance(item, dict) else None
    if not isinstance(value, str) or not value:
        raise ImageError("响应缺少 b64_json，请检查网关是否支持 Base64 返回。")
    try:
        data = base64.b64decode(value, validate=True)
    except ValueError:
        raise ImageError("图片 Base64 数据无效。") from None
    suffix = "." + image_format(data)
    with tempfile.NamedTemporaryFile(dir=directory, prefix="lanmiao-", suffix=suffix, delete=False) as f:
        f.write(data)
    return f.name


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    action = parser.add_mutually_exclusive_group(required=True)
    action.add_argument("--configure", action="store_true", help="交互式保存本机配置")
    action.add_argument("--check", action="store_true", help="仅查询可用模型")
    action.add_argument("--prompt", help="提示词，使用 - 从标准输入读取")
    parser.add_argument("--model", help="本次使用的模型 ID")
    parser.add_argument("--size", default="1024x1024", help="宽x高，或 auto（按 4K 计费）")
    parser.add_argument("--n", type=int, choices=range(1, 11), default=1, help="生成张数")
    parser.add_argument("--image", type=Path, action="append", help="参考图，可重复")
    parser.add_argument("--mask", type=Path, help="编辑蒙版")
    parser.add_argument("--format", choices=["png", "jpeg", "webp"])
    parser.add_argument("--background", choices=["transparent", "opaque", "auto"])
    parser.add_argument("--output-dir", type=Path, default=Path("generated-images"))
    args = parser.parse_args()
    if args.configure:
        configure()
        return
    root, key, model = settings(args.model)
    if args.check:
        models = request_items(root + "/models", key)
        ids = [m["id"] for m in models if isinstance(m, dict) and isinstance(m.get("id"), str)]
        print(json.dumps({"model": model, "listed": model in ids, "available_models": ids}))
        return

    body = payload(args, model)
    directory = args.output_dir.resolve()
    directory.mkdir(parents=True, exist_ok=True)
    if not os.access(directory, os.W_OK):
        raise ImageError("输出目录不可写，请改用 --output-dir。")
    endpoint = "/images/edits" if args.image else "/images/generations"
    files = []
    try:
        for item in request_items(root + endpoint, key, body):
            files.append(save_image(item, directory))
    finally:
        print(json.dumps({"model": model, "files": files}))
    if len(files) != args.n:
        raise ImageError(f"请求 {args.n} 张，实际保存 {len(files)} 张。请核对调用记录。")


if __name__ == "__main__":
    try:
        main()
    except ImageError as error:
        sys.exit(str(error))
    except (OSError, EOFError) as error:
        sys.exit(f"本地读写失败，请检查文件路径和权限（{type(error).__name__}）。")
