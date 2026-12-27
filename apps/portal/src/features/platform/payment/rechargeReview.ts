import type { AdminRechargeOrder, RechargeCreditDetail } from "@/api/types/admin";

export function rechargeAdvice(order: AdminRechargeOrder) {
  if (order.refundStatus === "refunded") {
    return "这笔退款已经登记。请核对退款记录和凭证号，不要再次向客户付款。";
  }
  if (order.method === "manual") {
    if (order.fulfillmentStatus === "credited")
      return "这是手动增加的额度。录入有误时可以撤回剩余额度，不会通过支付渠道退款。";
    if (order.fulfillmentStatus === "partially_reversed")
      return "已收回可用额度。已使用或过期的部分不会再次扣除。";
    if (order.fulfillmentStatus === "reversed") return "这笔手动充值已撤回，不涉及支付渠道退款。";
    return "请核对入账记录，确认这笔手动充值的处理进度。";
  }
  if (order.paymentStatus === "paid" && order.fulfillmentStatus === "pending") {
    return "客户已付款，额度尚未到账。请保留支付单号联系负责充值的同事，不要让客户重新支付。";
  }
  if (order.paymentStatus === "created" || order.paymentStatus === "paying") {
    return "还不能确认款项已收到。若客户已付款，请先同步支付状态，避免重复支付。";
  }
  if (order.paymentStatus === "paid" && order.fulfillmentStatus === "credited") {
    return "付款和到账均已完成。若客户反馈 AI 使用费有误，请查使用记录。只有实际退款完成后才登记充值退款。";
  }
  if (order.paymentStatus === "closed" || order.paymentStatus === "expired") {
    return "这笔支付已关闭或过期。若客户提供了付款凭证，请先核对交易单号和时间。";
  }
  return "请先核对支付和到账记录，再决定下一步。";
}

export function sameRechargeImpact(before: AdminRechargeOrder, current: AdminRechargeOrder) {
  const fields = [
    "orderId",
    "balanceOrderId",
    "tenantId",
    "userId",
    "targetType",
    "orderType",
    "method",
    "outTradeNo",
    "transactionId",
    "paymentStatus",
    "fulfillmentStatus",
    "refundStatus",
    "paidAmountMinor",
    "grossAmountMicroUsd",
    "feeAmountMicroUsd",
    "giftAmountMicroUsd",
    "creditedAmountMicroUsd",
    "tenantIncomeMicroUsd",
    "createdAt",
    "paidAt",
    "balanceExpiresAt",
  ] as const;
  if (before.refund || current.refund || !fields.every((key) => before[key] === current[key])) return false;
  function balances(r: AdminRechargeOrder) {
    return (r.credits ?? [])
      .map((c) =>
        JSON.stringify([
          c.balanceOrderId,
          c.orderType,
          c.primary,
          c.status,
          c.lotId,
          c.lotStatus,
          c.grantedAmountMicroUsd,
          c.balanceExpiresAt,
          c.creditAmountMicroUsd,
          c.remainingAmountMicroUsd,
          c.consumedAmountMicroUsd,
          c.reversedAmountMicroUsd,
          c.refundId,
        ]),
      )
      .sort();
  }
  const first = balances(before),
    second = balances(current);
  return first.length === second.length && first.every((value, index) => second[index] === value);
}

type ReviewedGrant = Pick<RechargeCreditDetail, "balanceOrderId" | "primary" | "creditAmountMicroUsd"> & {
  available: number;
  expired: number;
  estimatedDebit: number;
};

function validAmount(value: number) {
  return Number.isSafeInteger(value) && value >= 0;
}

// Details contain one row per lot, but the original credit is repeated on
// each row. Show the effect once per grant and leave the final debit to the ledger.
export function reviewRecharge(order: AdminRechargeOrder): { issue: string; impacts: ReviewedGrant[] } {
  const missing = {
    issue: "这笔订单的账户或额度信息不完整，请刷新核对。仍有疑问时交给负责对账的同事。",
    impacts: [],
  };
  const online = order.method === "online";
  if (
    !order.tenantId ||
    (order.targetType === "user" && !order.userId) ||
    !order.balanceOrderId ||
    !order.credits?.length ||
    !validAmount(order.creditedAmountMicroUsd) ||
    !validAmount(order.tenantIncomeMicroUsd) ||
    order.refund ||
    order.creditedAmountMicroUsd === 0 ||
    (online && (!validAmount(order.paidAmountMinor) || order.paidAmountMinor === 0 || !order.paidAt))
  )
    return missing;
  const grants = new Map<string, ReviewedGrant>();
  const lots = new Set<string>();
  for (const credit of order.credits) {
    const id = credit.balanceOrderId;
    if (
      !id ||
      credit.primary !== (id === order.balanceOrderId) ||
      credit.status !== "active" ||
      credit.refundId ||
      !["available", "expired", "depleted", "no_lot"].includes(credit.lotStatus) ||
      !validAmount(credit.remainingAmountMicroUsd) ||
      credit.creditAmountMicroUsd !==
        (credit.primary ? order.creditedAmountMicroUsd : order.tenantIncomeMicroUsd) ||
      credit.orderType !== (credit.primary ? order.orderType : "user_topup_income")
    )
      return missing;
    if (credit.lotId && lots.has(credit.lotId)) return missing;
    if (credit.lotId) lots.add(credit.lotId);
    const grant = grants.get(id) ?? {
      balanceOrderId: id,
      primary: credit.primary,
      creditAmountMicroUsd: credit.creditAmountMicroUsd,
      available: 0,
      expired: 0,
      estimatedDebit: 0,
    };
    if (credit.lotStatus === "expired") grant.expired += credit.remainingAmountMicroUsd;
    else if (credit.lotStatus === "available") grant.available += credit.remainingAmountMicroUsd;
    else if (credit.remainingAmountMicroUsd !== 0) return missing;
    if (grant.available + grant.expired > grant.creditAmountMicroUsd) return missing;
    grant.estimatedDebit = online ? grant.creditAmountMicroUsd - grant.expired : grant.available;
    grants.set(id, grant);
  }
  const primary = grants.get(order.balanceOrderId);
  if (!primary || grants.size !== (order.tenantIncomeMicroUsd > 0 ? 2 : 1)) return missing;
  if (!online && primary.available === 0)
    return { issue: "没有可以撤回的剩余额度。已使用或过期的额度不会再次扣除。", impacts: [] };
  return { issue: "", impacts: Array.from(grants.values()) };
}
