import { describe, expect, it } from "vitest";

import { buildApiKeyUsageFiles, buildCodexConfig } from "./apiKeyUsageConfig";

describe("buildApiKeyUsageFiles", () => {
  const options = {
    baseUrl: "https://api.example.com/",
    apiKey: "sk-test-key",
    platform: "macos" as const
  };

  it("keeps the API key out of Codex config.toml and writes it to auth.json", () => {
    const [config, auth] = buildApiKeyUsageFiles("codex", options);

    expect(config.path).toBe("~/.codex/config.toml");
    expect(config.content).toContain('base_url = "https://api.example.com"');
    expect(config.content).not.toContain(options.apiKey);
    expect(auth.filename).toBe("auth.json");
    expect(JSON.parse(auth.content)).toEqual({ OPENAI_API_KEY: options.apiKey });
  });

  it("uses the same Codex defaults for downloads and the guide", () => {
    const [config] = buildApiKeyUsageFiles("codex", options);

    expect(config.content).toBe(buildCodexConfig({ baseUrl: options.baseUrl }));
    expect(config.content).toContain('model = "gpt-6.1-sol"');
    expect(config.content).toContain('model_reasoning_effort = "xhigh"');
    expect(config.content).not.toContain("web_search");
    expect(config.content).not.toContain("disable_response_storage");
    expect(config.content).not.toContain("service_tier");
  });

  it("writes model and search choices at the TOML root and escapes model IDs", () => {
    const [config] = buildApiKeyUsageFiles("codex", {
      ...options, platform: "windows", model: '  tenant/"alias"  ',
      reasoningEffort: "medium", webSearch: "live"
    });
    const [root, provider] = config.content.split("[model_providers.OpenAI]");
    expect(config.path).toBe("%USERPROFILE%\\.codex\\config.toml");
    expect(root).toContain('model = ' + JSON.stringify('tenant/"alias"'));
    expect(root).toContain('review_model = ' + JSON.stringify('tenant/"alias"'));
    expect(root).toContain('model_reasoning_effort = "medium"');
    expect(root).toContain('web_search = "live"');
    expect(provider).toContain('wire_api = "responses"');
    expect(provider).not.toContain("web_search");
  });

  it("omits settings delegated to the model or client", () => {
    const config = buildCodexConfig({ baseUrl: options.baseUrl, model: "  ", reasoningEffort: "default", webSearch: "default" });
    expect(config).toContain('model = "gpt-6.1-sol"');
    expect(config).not.toContain("model_reasoning_effort");
    expect(config).not.toContain("web_search");
  });

  it.each(["default", "priority", "ultrafast"] as const)("exports the selected %s service tier at the TOML root", (serviceTier) => {
    const [config] = buildApiKeyUsageFiles("codex", { ...options, serviceTier });
    expect(config.content.split("[model_providers.OpenAI]")[0]).toContain(`service_tier = "${serviceTier}"`);
  });

  it("uses the selected platform in destination paths", () => {
    const [file] = buildApiKeyUsageFiles("claude", { ...options, platform: "windows" });

    expect(file.path).toBe("%USERPROFILE%\\.claude\\settings.json");
  });

  it("creates safe OpenAI compatible environment variables", () => {
    const [file] = buildApiKeyUsageFiles("openai", {
      ...options,
      apiKey: 'sk-test"$value'
    });

    expect(file.filename).toBe(".env");
    expect(file.content).toContain('OPENAI_API_KEY="sk-test\\"\\$value"');
    expect(file.content).not.toContain("export ");
    expect(file.containsSecret).toBe(true);
  });
});

it.each([
  ["https://dai.example", "https://dai.example/v1/codex/models"],
  ["https://dai.example/prefix/v1/", "https://dai.example/prefix/v1/codex/models"],
])("publishes the authenticated catalog alongside %s", (baseUrl, url) => {
  const provider = buildCodexConfig({ baseUrl }).split("[model_providers.OpenAI]")[1];
  expect(provider).toContain(`model_catalog_url = "${url}"`);
});
