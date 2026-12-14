import type { PortalChatStreamInput } from "./chat/types";
import { appendPortalQuery } from "./utils";
import type { RequestRecoveryResult } from "../http";
import { joinUrl } from "@/api";

export interface CreatePortalRuntimeTransportOptions {
  baseUrl: () => string;
  getAccessToken: () => string;
  onUnauthorized?: () => Promise<RequestRecoveryResult> | RequestRecoveryResult;
  runtimeBasePath?: string;
}

export interface PortalRuntimeTransport {
  readAsset: (source: string, signal?: AbortSignal, onVersion?: (version: string) => void) => Promise<Blob>;
  previewVersions: (sources: string[], signal: AbortSignal) => Promise<string[]>;
  request: <T>(
    method: string,
    path: string,
    body?: unknown,
    query?: Record<string, string | number | undefined>,
    signal?: AbortSignal
  ) => Promise<T>;
  formRequest: <T>(method: string, path: string, body: FormData) => Promise<T>;
  streamChatMessage: (payload: PortalChatStreamInput) => Promise<void>;
}

export function createPortalRuntimeTransport(options: CreatePortalRuntimeTransportOptions): PortalRuntimeTransport {
  const runtimeBasePath = options.runtimeBasePath ?? "/runtime/v1";

  function runtimeHeaders(extra: Record<string, string> = {}): Record<string, string> {
    const token = options.getAccessToken();
    return {
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...extra
    };
  }

  async function request<T>(
    method: string,
    path: string,
    body?: unknown,
    query?: Record<string, string | number | undefined>,
    signal?: AbortSignal
  ): Promise<T> {
    const response = await executeWithRecovery(() =>
      fetch(joinUrl(options.baseUrl(), appendPortalQuery(path, query)), {
        method,
        headers: runtimeHeaders(body !== undefined ? { "Content-Type": "application/json" } : {}),
        body: body !== undefined ? JSON.stringify(body) : undefined,
        signal
      })
    );
    if (!response) {
      return suspendForNavigation<T>();
    }
    return parseRuntimeEnvelope<T>(response);
  }

  async function formRequest<T>(method: string, path: string, body: FormData): Promise<T> {
    const response = await executeWithRecovery(() =>
      fetch(joinUrl(options.baseUrl(), path), {
        method,
        headers: runtimeHeaders(),
        body
      })
    );
    if (!response) {
      return suspendForNavigation<T>();
    }
    return parseRuntimeEnvelope<T>(response);
  }

  async function streamChatMessage(opts: PortalChatStreamInput): Promise<void> {
    const response = await executeWithRecovery(() =>
      fetch(
        joinUrl(
          options.baseUrl(),
          `${runtimeBasePath}/chat/sessions/${encodeURIComponent(opts.sessionId)}/messages:stream`
        ),
        {
          method: "POST",
          headers: runtimeHeaders({ "Content-Type": "application/json", Accept: "text/event-stream" }),
          body: JSON.stringify({
            model: opts.model || "",
            messages: opts.messages
          }),
          signal: opts.signal
        }
      )
    );
    if (!response) {
      return suspendForNavigation<void>();
    }

    if (!response.ok) {
      const text = await response.text().catch(() => "");
      let message = `请求失败 (${response.status})`;
      try {
        const data = JSON.parse(text);
        message = data?.error?.message || data?.message || text || message;
      } catch {
        if (text) message = text;
      }
      throw new Error(message);
    }
    if (!response.body) {
      throw new Error("当前浏览器不支持流式响应");
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    let eventType = "";

    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const events = buffer.split("\n\n");
      buffer = events.pop() || "";

      for (const event of events) {
        const lines = event.split("\n");
        for (const line of lines) {
          if (line.startsWith("event:")) {
            eventType = line.slice(6).trim();
            opts.onEvent?.(eventType);
            continue;
          }
          if (!line.startsWith("data:")) continue;
          const data = line.slice(5).trim();
          if (!data || data === "[DONE]") continue;
          try {
            const parsed = JSON.parse(data);
            const delta = protocolDelta(parsed, eventType);
            if (delta) opts.onDelta(delta);
          } catch {
            // 忽略无法解析的事件帧
          }
        }
        eventType = "";
      }
    }
  }

  return {
    readAsset,
    previewVersions,
    request,
    formRequest,
    streamChatMessage
  };

  function privateImageURL(source: string) {
    const base = new URL(options.baseUrl() || "/", window.location.origin);
    const target = new URL(source, window.location.origin);
    const prefix = `${base.pathname.replace(/\/$/, "")}${runtimeBasePath}/images/tasks/`;
    if (target.origin !== base.origin || !target.pathname.startsWith(prefix) ||
      !/\/images\/tasks\/[a-f0-9-]{36}\/assets\/\d+\/(original|preview)$/.test(target.pathname)) {
      throw new Error("不支持的图片地址");
    }
    target.search = "";
    return target;
  }

  async function readAsset(source: string, signal?: AbortSignal, onVersion?: (version: string) => void): Promise<Blob> {
    const target = privateImageURL(source);
    const response = await executeWithRecovery(() => fetch(target.toString(), {
      headers: runtimeHeaders(), signal, cache: "no-store", redirect: "error", credentials: "omit"
    }));
    if (!response?.ok) throw new Error("图片访问已失效，请刷新重试。");
    const blob = await response.blob();
    const version = response.headers.get("ETag")?.match(/^"((?:remote-)?[a-f0-9]{64})"$/)?.[1];
    if (version) onVersion?.(version);
    return blob;
  }

  async function previewVersions(sources: string[], signal: AbortSignal): Promise<string[]> {
    const items = sources.map(source => {
      const match = privateImageURL(source).pathname.match(/\/tasks\/([a-f0-9-]{36})\/assets\/(\d+)\/(preview|original)$/);
      if (!match) throw new Error("不支持的图片预览地址");
      return { task_id: match[1], index: Number(match[2]), variant: match[3] };
    });
    const url = joinUrl(options.baseUrl(), runtimeBasePath + "/images/preview-versions");
    const response = await executeWithRecovery(() => fetch(url, {
      method: "POST", headers: runtimeHeaders({ "Content-Type": "application/json" }),
      body: JSON.stringify({ items }), signal, cache: "no-store", redirect: "error", credentials: "omit"
    }));
    if (!response?.ok) throw new Error("图片复核失败");
    const versions = await parseRuntimeEnvelope<string[]>(response);
    if (!Array.isArray(versions) || versions.length !== items.length || !versions.every(v => typeof v === "string")) {
      throw new Error("图片复核结果无效");
    }
    return versions;
  }

  async function executeWithRecovery(execute: () => Promise<Response>): Promise<Response | null> {
    let response = await execute();

    if (response.status === 401 && options.onUnauthorized) {
      const result = await options.onUnauthorized();
      if (result === "handled") {
        return null;
      }
      if (result === true || result === "retry") {
        response = await execute();
      }
    }

    return response;
  }
}

async function parseRuntimeEnvelope<T>(response: Response): Promise<T> {
  const text = await response.text();
  let parsed: unknown = null;
  try {
    parsed = text ? JSON.parse(text) : null;
  } catch {
    parsed = null;
  }
  if (!response.ok) {
    const message =
      (parsed as { message?: string; error?: { message?: string } } | null)?.message ||
      (parsed as { error?: { message?: string } } | null)?.error?.message ||
      `请求失败 (${response.status})`;
    const reason = (parsed as { reason?: unknown; error?: { reason?: unknown } } | null)?.reason
      ?? (parsed as { error?: { reason?: unknown } } | null)?.error?.reason;
    throw Object.assign(new Error(message), { status: response.status, reason });
  }
  const envelope = parsed as { code?: number; data?: T } | null;
  if (envelope && typeof envelope === "object" && "data" in envelope) {
    return envelope.data as T;
  }
  return parsed as T;
}

function protocolDelta(payload: Record<string, unknown>, eventType: string): string {
  if (!payload || typeof payload !== "object") return "";
  const choice = (payload as { choices?: Array<{ delta?: { content?: string }; text?: string }> }).choices?.[0];
  if (choice?.delta?.content) return choice.delta.content;
  if (choice?.text) return choice.text;
  const delta = (payload as { delta?: unknown }).delta;
  if (typeof delta === "string") return delta;
  if (typeof (payload as { text?: unknown }).text === "string" && eventType?.includes("delta")) {
    return (payload as { text: string }).text;
  }
  if (delta && typeof delta === "object" && typeof (delta as { text?: unknown }).text === "string") {
    return (delta as { text: string }).text;
  }
  const parts = (payload as { candidates?: Array<{ content?: { parts?: Array<{ text?: string }> } }> }).candidates?.[0]
    ?.content?.parts;
  if (Array.isArray(parts)) return parts.map((part) => part.text || "").join("");
  return "";
}

function suspendForNavigation<T>(): Promise<T> {
  return new Promise<T>(() => undefined);
}

export { appendPortalQuery, portalStatusOptions, type PortalSelectOption } from "./utils";
