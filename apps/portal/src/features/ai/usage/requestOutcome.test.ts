import { describe, expect, it } from "vitest";
import type { RequestRecord } from "./recordsApi";
import { deliveryOutcome, displayAmount, requestOutcome } from "./requestOutcome";
import { parseSupportNumber, requestReadFailure } from "./supportLookup";

const row: RequestRecord = {
  request_id: "req-2026-12-001",
  created_at: "2026-12-25T06:07:00Z",
  tenant_id: "private-tenant",
  user_id: "private-user",
  model: "private-model",
  source: "api_key",
  stream: true,
  http_status: 200,
  total_ms: 150,
  first_token_ms: 5,
  upstream_attempted: true,
  delivery: "complete",
  end_reason: "completed",
  diagnostics_available: true,
  execution_available: true,
  is_error: false,
  tokens: { input: 2, output: 4, cache_read: 0, cache_write: 0, reasoning: 0, total: 6 },
  profile: { user_name: "private-name", api_key_name: "private-key", api_key_last_four: "ABCD" },
  charge: {
    state: "posted",
    reason: "reported_usage",
    source: "payg",
    user_charged_micro: 2572,
    user_due_micro: 2572,
    tenant_charged_micro: 35000,
    tenant_due_micro: 35000,
    api_key_used_micro: 2572,
    subscription_used_micro: 0,
    refund_operator: "private-staff",
    refund_reason: "private-note",
    processing_detail: "private-diagnostic",
  },
  evidence: { prompt: "private-input" },
  internal_detail: "private-upstream",
};
function withCharge(fields: Partial<RequestRecord["charge"]>) {
  return { ...row, charge: { ...row.charge, ...fields } };
}

describe("support lookup", () => {
  it.each([
    "req-2026-12-001",
    "  请求编号：req-2026-12-001  ",
    "X-Request-ID: req-2026-12-001",
    "request_id=req-2026-12-001",
  ])("accepts %s", (value) => {
    expect(parseSupportNumber(value)).toEqual({ id: row.request_id });
  });
  it.each([
    "  ",
    "../foo",
    "r#x",
    "?q=x",
    "see https://example.org",
    "sk-test-discard",
    "Bearer secret",
    "user@test.invalid",
    "a".repeat(129),
    "one\ntwo",
  ])("keeps non-identifiers out of the route", (value) => {
    expect(parseSupportNumber(value).id).toBeUndefined();
    expect(parseSupportNumber(value).error).toBeTruthy();
  });
  it("reports a scoped miss separately from an unreadable result without exposing raw errors", () => {
    expect(requestReadFailure({ status: 404 }, "customer")).toContain("当前账号");
    expect(requestReadFailure({ status: 403 }, "admin")).toContain("核对请求编号");
    expect(requestReadFailure(new Error("private"), "tenant")).not.toContain("private");
  });
});

describe("ordinary-language usage explanation", () => {
  it("reports a delivery interruption independently from accounting and copies only public facts", () => {
    const result = requestOutcome({ ...row, delivery: "write_failed" }, "admin");
    expect(result.delivery.kind).toBe("interrupted");
    expect(result.fee.label).toContain("$0.002572");
    expect(result.tenantFee?.label).toContain("$0.035");
    expect(result.reply).toContain("部分结果");
    expect(result.reply).toContain("$0.002572");
    expect(result.reply).not.toMatch(/private|ABCD|0\.035|req-2026|自动退款|已退回/);
  });
  it.each(["pending", "review"])("never interprets %s zero values as free", (state) => {
    const result = requestOutcome(
      withCharge({ state, user_charged_micro: 0, tenant_charged_micro: 0 }),
      "tenant",
    );
    expect(result.fee.kind).toBe(state);
    expect(result.reply).not.toMatch(/未扣|免费|\$0|退款成功/);
  });
  it("uses the balance actually charged, never the subscription, key quota or tenant amount as cash", () => {
    const record = withCharge({
      source: "subscription",
      user_charged_micro: 0,
      user_due_micro: 0,
      subscription_used_micro: 42,
      api_key_used_micro: 99,
    });
    const result = requestOutcome(record, "tenant");
    expect(result.reply).toContain("未扣除账户余额");
    expect(result.reply).toContain("订阅额度 $0.000042");
    expect(result.reply).not.toMatch(/0\.000099|0\.035/);
    record.charge.state = "refunded";
    const reversed = requestOutcome(record, "admin");
    expect(reversed.reply).toContain("已退回订阅总额度");
    expect(reversed.reply).toContain("已结束的限额周期不会重开");
  });
  it("describes refunds as account credit, without promising a cash transfer", () => {
    const { reply } = requestOutcome(withCharge({ state: "refunded" }), "admin");
    expect(reply).toContain("已退回账户余额 $0.002572");
    expect(reply).not.toMatch(/微信|银行卡|原路|private/);
  });
  it("never exposes a tenant-only charge as a personal reply", () => {
    const result = requestOutcome({ ...row, user_id: undefined }, "admin");
    expect(result.userCall).toBe(false);
    expect(result.reply).toBe("");
    expect(result.fee.label).toContain("$0.035");
    const customer = requestOutcome(row, "customer");
    expect(customer.tenantFee).toBeUndefined();
    expect(customer.reply).toBe("");
  });
  it("flags a conflicting account without presenting it as a free service", () => {
    const conflict = requestOutcome(withCharge({ user_charged_micro: 0 }), "tenant");
    expect(conflict.fee.label).toBe("金额待核实");
    expect(conflict.reply).not.toContain("未扣");
    expect(conflict.tenantFee?.label).toBe("已扣 $0.035");
  });
  it("reports failed or unknown delivery conservatively even for paid records", () => {
    expect(deliveryOutcome({ ...row, execution_available: false }).kind).toBe("unknown");
    expect(deliveryOutcome({ ...row, delivery: "unknown" }).kind).toBe("unknown");
    expect(deliveryOutcome({ ...row, delivery: "interrupted", execution_available: false }).kind).toBe(
      "interrupted",
    );
    expect(deliveryOutcome({ ...row, is_error: true }).kind).toBe("error");
    expect(deliveryOutcome({ ...row, is_error: true, upstream_attempted: false }).label).toBe("未开始生成");
  });
  it.each([
    ["upstream_rate_limited", "模型服务暂时受限", "频率限制"],
    ["content_filtered", "模型因内容限制停止生成", "内容限制"],
  ])("explains %s using the public reason and actual charge state", (reason, label, note) => {
    const failed = {
      ...withCharge({ state: "waived", user_charged_micro: 0, tenant_charged_micro: 0 }),
      is_error: true,
      error: { stage: "execute", code: "provider_terminal_error", message: "private", origin: "upstream", reason },
    };
    const result = requestOutcome(failed, "tenant");
    expect(result.delivery.label).toBe(label);
    expect(result.reply).toContain(note);
    expect(result.reply).toContain("未扣除");
    expect(result.reply).not.toMatch(/充值|private|封号/);
    expect(requestOutcome(failed, "customer").action).not.toMatch(/充值|private|再次提交/);
    const review = requestOutcome({ ...failed, charge: { ...failed.charge, state: "review" } }, "admin");
    expect(review.action).toContain("结算");
    expect(review.reply).not.toContain("未扣除");
  });
  it("never suggests personal top-up when a tenant is short of funds", () => {
    const result = requestOutcome(
      {
        ...withCharge({ state: "waived", user_charged_micro: 0, tenant_charged_micro: 0 }),
        is_error: true,
        error: {
          stage: "balance_gate",
          code: "insufficient_balance",
          message: "private",
          origin: "server",
          reason: "tenant_balance",
        },
      },
      "admin",
    );
    expect(result.action).toContain("租户");
    expect(result.reply).toContain("未扣除");
    expect(result.reply).not.toMatch(/充值|private/);
  });
  it("does not treat an unrecognized state or unreadable amount as zero", () => {
    expect(requestOutcome(withCharge({ state: "other" }), "tenant").fee.kind).toBe("unknown");
    expect(requestOutcome(withCharge({ user_charged_micro: NaN }), "admin").fee.kind).toBe("unknown");
    expect(displayAmount(1)).toBe("$0.000001");
    expect(displayAmount(Infinity)).toBe("金额待核实");
  });
});
