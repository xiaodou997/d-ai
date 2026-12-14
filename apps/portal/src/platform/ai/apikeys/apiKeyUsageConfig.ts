export type ApiKeyUsageTool = "codex" | "claude" | "openai";
export type ApiKeyUsagePlatform = "macos" | "windows";

export interface ApiKeyUsageFile {
  id: string;
  label: string;
  path: string;
  filename: string;
  content: string;
  mimeType: string;
  containsSecret: boolean;
}

export interface ApiKeyUsageConfigOptions {
  baseUrl: string;
  apiKey: string;
  platform: ApiKeyUsagePlatform;
  model?: string;
  reasoningEffort?: CodexReasoningEffort;
  webSearch?: CodexWebSearch;
  serviceTier?: "default" | "priority" | "ultrafast";
}

export const DEFAULT_CODEX_MODEL = "gpt-6.1-sol";
export const CODEX_REASONING_EFFORTS = ["low", "medium", "high", "xhigh", "max"] as const;
export const CODEX_SEARCH_MODES = ["disabled", "cached", "live"] as const;
type CodexReasoningEffort = typeof CODEX_REASONING_EFFORTS[number] | "default";
type CodexWebSearch = typeof CODEX_SEARCH_MODES[number] | "default";

function normalizedBaseUrl(baseUrl: string) {
  return baseUrl.replace(/\/+$/, "");
}

function quoteShellValue(value: string) {
  return value.replace(/([\\"$`])/g, "\\$1");
}

function codexPath(platform: ApiKeyUsagePlatform, filename: string) {
  return platform === "windows" ? `%USERPROFILE%\\.codex\\${filename}` : `~/.codex/${filename}`;
}

function claudePath(platform: ApiKeyUsagePlatform) {
  return platform === "windows" ? "%USERPROFILE%\\.claude\\settings.json" : "~/.claude/settings.json";
}

export function buildCodexConfig(options: Pick<ApiKeyUsageConfigOptions, "baseUrl" | "model" | "reasoningEffort" | "webSearch" | "serviceTier">) {
  const model = JSON.stringify(options.model?.trim() || DEFAULT_CODEX_MODEL);
  const effort = options.reasoningEffort ?? "default";
  const lines = [
    'model_provider = "OpenAI"',
    `model = ${model}`,
    `review_model = ${model}`
  ];
  if (effort !== "default") lines.push(`model_reasoning_effort = "${effort}"`);
  if (options.webSearch && options.webSearch !== "default") lines.push(`web_search = "${options.webSearch}"`);
  if (options.serviceTier) lines.push(`service_tier = "${options.serviceTier}"`);
  return [
    ...lines,
    "",
    "[model_providers.OpenAI]",
    'name = "OpenAI"',
    `base_url = ${JSON.stringify(normalizedBaseUrl(options.baseUrl))}`,
    `model_catalog_url = ${JSON.stringify(normalizedBaseUrl(options.baseUrl).replace(/\/v1$/, "") + "/v1/codex/models")}`,
    'wire_api = "responses"',
    "requires_openai_auth = true"
  ].join("\n");
}

export function buildApiKeyUsageFiles(
  tool: ApiKeyUsageTool,
  options: ApiKeyUsageConfigOptions
): ApiKeyUsageFile[] {
  const baseUrl = normalizedBaseUrl(options.baseUrl);

  if (tool === "codex") {
    return [
      {
        id: "codex-config",
        label: "Codex 配置",
        path: codexPath(options.platform, "config.toml"),
        filename: "config.toml",
        content: buildCodexConfig(options),
        mimeType: "application/toml;charset=utf-8",
        containsSecret: false
      },
      {
        id: "codex-auth",
        label: "Codex 认证",
        path: codexPath(options.platform, "auth.json"),
        filename: "auth.json",
        content: JSON.stringify({ OPENAI_API_KEY: options.apiKey }, null, 2),
        mimeType: "application/json;charset=utf-8",
        containsSecret: true
      }
    ];
  }

  if (tool === "claude") {
    return [
      {
        id: "claude-settings",
        label: "Claude Code 配置",
        path: claudePath(options.platform),
        filename: "settings.json",
        content: JSON.stringify(
          {
            env: {
              ANTHROPIC_BASE_URL: baseUrl,
              ANTHROPIC_AUTH_TOKEN: options.apiKey,
              CLAUDE_CODE_OAUTH_TOKEN: options.apiKey
            }
          },
          null,
          2
        ),
        mimeType: "application/json;charset=utf-8",
        containsSecret: true
      }
    ];
  }

  const shellContent = options.platform === "windows"
    ? `$env:OPENAI_BASE_URL = "${quoteShellValue(baseUrl)}"
$env:OPENAI_API_KEY = "${quoteShellValue(options.apiKey)}"`
    : `OPENAI_BASE_URL="${quoteShellValue(baseUrl)}"
OPENAI_API_KEY="${quoteShellValue(options.apiKey)}"`;

  return [
    {
      id: "openai-env",
      label: "OpenAI 兼容环境变量",
      path: options.platform === "windows" ? "PowerShell" : "项目 .env",
      filename: options.platform === "windows" ? "dai-openai.ps1" : ".env",
      content: shellContent,
      mimeType: "text/plain;charset=utf-8",
      containsSecret: true
    }
  ];
}

export function downloadApiKeyUsageFile(file: ApiKeyUsageFile) {
  const blob = new Blob([file.content], { type: file.mimeType });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = file.filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 0);
}
