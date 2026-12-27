import { describe, expect, it } from "vitest";
import type { AdminRechargeOrder, RechargeCreditDetail } from "@/api/types/admin";
import { rechargeAdvice, reviewRecharge, sameRechargeImpact } from "./rechargeReview";

function credit(patch: Partial<RechargeCreditDetail> = {}): RechargeCreditDetail {
  return {
    balanceOrderId: "grant-1",
    orderType: "online_user_topup",
    primary: true,
    status: "active",
    creditAmountMicroUsd: 100,
    lotId: "lot-1",
    lotStatus: "available",
    grantedAmountMicroUsd: 80,
    consumedAmountMicroUsd: 30,
    remainingAmountMicroUsd: 50,
    reversedAmountMicroUsd: 0,
    lostAmountMicroUsd: 0,
    refundAvailableMicroUsd: 0,
    refundNonAvailableMicroUsd: 0,
    refundExpiredMicroUsd: 0,
    refundAccountDebitMicroUsd: 0,
    refundBalanceAfterMicroUsd: 0,
    ...patch,
  };
}

function order(patch: Partial<AdminRechargeOrder> = {}): AdminRechargeOrder {
  return {
    orderId: "order",
    balanceOrderId: "grant-1",
    tenantId: "t",
    tenantName: "商店",
    userId: "buyer",
    username: "用户",
    method: "online",
    targetType: "user",
    orderType: "online_user_topup",
    paidAmountMinor: 1,
    grossAmountMicroUsd: 100,
    feeAmountMicroUsd: 0,
    giftAmountMicroUsd: 0,
    creditedAmountMicroUsd: 100,
    tenantIncomeMicroUsd: 0,
    paymentStatus: "paid",
    fulfillmentStatus: "credited",
    refundStatus: "none",
    createdAt: 1000,
    paidAt: 1100,
    credits: [credit()],
    ...patch,
  };
}

function manual(lotStatus = "available", remainingAmountMicroUsd = 50) {
  return order({
    method: "manual",
    paymentStatus: "not_required",
    refundStatus: "not_applicable",
    paidAt: null,
    orderType: "tenant_to_user",
    credits: [credit({ orderType: "tenant_to_user", lotStatus, remainingAmountMicroUsd })],
  });
}

describe("recharge order guidance", () => {
  it("distinguishes payment, delivery, manual correction and completed refund", () => {
    expect(rechargeAdvice(order({ paymentStatus: "paying", fulfillmentStatus: "pending" }))).toContain(
      "同步支付状态",
    );
    expect(rechargeAdvice(order({ paymentStatus: "created", fulfillmentStatus: "pending" }))).toContain(
      "避免重复支付",
    );
    expect(rechargeAdvice(order({ fulfillmentStatus: "pending" }))).toContain("不要让客户重新支付");
    expect(rechargeAdvice(order({ paymentStatus: "expired", fulfillmentStatus: "pending" }))).toContain(
      "核对交易单号",
    );
    expect(rechargeAdvice(order())).toContain("查使用记录");
    expect(rechargeAdvice(order({ refundStatus: "refunded" }))).toContain("不要再次");
    expect(rechargeAdvice(manual())).toContain("不会通过支付渠道退款");
  });

  it("shows the sum of several lots once per grant and excludes expired unused credit from the estimated debit", () => {
    const result = reviewRecharge(
      order({
        credits: [
          credit(),
          credit({
            lotId: "lot-2",
            lotStatus: "expired",
            grantedAmountMicroUsd: 20,
            consumedAmountMicroUsd: 5,
            remainingAmountMicroUsd: 15,
          }),
        ],
      }),
    );
    expect(result.issue).toBe("");
    expect(result.impacts).toEqual([
      {
        balanceOrderId: "grant-1",
        primary: true,
        creditAmountMicroUsd: 100,
        available: 50,
        expired: 15,
        estimatedDebit: 85,
      },
    ]);
  });

  it("separates tenant income and credit used to settle debt", () => {
    const income = credit({
      balanceOrderId: "grant-2",
      primary: false,
      orderType: "user_topup_income",
      creditAmountMicroUsd: 12,
      lotId: undefined,
      lotStatus: "no_lot",
      remainingAmountMicroUsd: 0,
      grantedAmountMicroUsd: 0,
      consumedAmountMicroUsd: 0,
    });
    const result = reviewRecharge(order({ tenantIncomeMicroUsd: 12, credits: [credit(), income] }));
    expect(result.impacts.map((line) => line.estimatedDebit)).toEqual([100, 12]);
  });

  it("manual reversal covers only available credit", () => {
    expect(reviewRecharge(manual()).impacts[0].estimatedDebit).toBe(50);
    for (const value of [manual("expired"), manual("no_lot", 0), manual("depleted", 0)]) {
      expect(reviewRecharge(value).issue).toContain("没有可以撤回");
    }
  });

  it("does not guess the impact when evidence is incomplete or inconsistent", () => {
    for (const value of [
      order({ userId: undefined }),
      order({ tenantId: "" }),
      order({ paidAt: null }),
      order({ paidAmountMinor: NaN }),
      order({ tenantIncomeMicroUsd: 1 }),
      order({ credits: [] }),
      order({ credits: [credit(), credit()] }),
      order({ credits: [credit({ primary: false })] }),
      order({ credits: [credit({ remainingAmountMicroUsd: 101 })] }),
      order({ credits: [credit({ creditAmountMicroUsd: 101 })] }),
      order({ credits: [credit({ lotStatus: "revoked" })] }),
      order({ credits: [credit({ lotStatus: "not_known" })] }),
      order({ credits: [credit({ refundId: "already" })] }),
    ]) {
      expect(reviewRecharge(value).impacts).toEqual([]);
      expect(reviewRecharge(value).issue).toContain("核对");
    }
  });

  it("requires a new review when the party, payment or remaining credit changes", () => {
    const initial = order();
    for (const changed of [
      order({ orderId: "different" }),
      order({ tenantId: "t2" }),
      order({ userId: "b" }),
      order({ paidAmountMinor: 2 }),
      order({ transactionId: "tx" }),
      order({ paymentStatus: "closed" }),
      order({ refundStatus: "refunded" }),
      order({ credits: [credit({ remainingAmountMicroUsd: 49 })] }),
      order({ credits: [credit({ lotId: "other" })] }),
      order({ credits: [credit({ lotStatus: "expired" })] }),
      order({ credits: [] }),
    ]) {
      expect(sameRechargeImpact(initial, changed)).toBe(false);
    }
    const lots = [credit(), credit({ lotId: "s" })];
    expect(
      sameRechargeImpact(order({ credits: lots }), order({ note: "remark", credits: [...lots].reverse() })),
    ).toBe(true);
  });
});
