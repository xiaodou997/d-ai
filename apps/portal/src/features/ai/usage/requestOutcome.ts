import { formatUnitPriceUSD, MICRO_USD_PER_USD } from "@/shared/currency";
import type { RecordRole } from "./recordPresentation";
import type { RequestRecord } from "./recordsApi";

type Tone = "neutral" | "positive" | "warning" | "danger" | "info";
type Outcome = {
  kind: "error" | "sent" | "interrupted" | "unknown" | "pending" | "review" | "waived" | "refunded" | "posted";
  label: string;
  note: string;
  tone: Tone;
};
type Charge = RequestRecord["charge"];

export function hasMicroAmount(amount?: number | null): amount is number {
  return amount != null && Number.isSafeInteger(amount) && amount >= 0;
}
export function displayAmount(amount?: number | null) {
  return hasMicroAmount(amount) ? formatUnitPriceUSD(amount / MICRO_USD_PER_USD) : "金额待核实";
}

export function deliveryOutcome(record: RequestRecord): Outcome {
  if (record.is_error || record.error) {
    if (record.error?.reason === "user_balance" || record.error?.reason === "user_debt") {
      return {
        kind: "error",
        label: "账户余额不足",
        note: "本次使用未完成，请先检查可用余额。",
        tone: "warning",
      };
    }
    if (record.error?.reason === "tenant_balance") {
      return {
        kind: "error",
        label: "服务暂不可用",
        note: "本次使用未完成，请联系空间管理员。",
        tone: "warning",
      };
    }
    if (record.error?.reason === "upstream_rate_limited") {
      return {
        kind: "error",
        label: "模型服务暂时受限",
        note: "本次请求因模型服务的用量或频率限制未能完成。",
        tone: "warning",
      };
    }
    if (record.error?.reason === "content_filtered") {
      return {
        kind: "error",
        label: "模型因内容限制停止生成",
        note: "模型因内容限制未能完成本次请求。",
        tone: "warning",
      };
    }
    if (record.upstream_attempted === false) {
      return { kind: "error", label: "未开始生成", note: "这次请求在生成前就已停止。", tone: "warning" };
    }
    return { kind: "error", label: "请求未成功", note: "这次请求未能正常完成。", tone: "danger" };
  }
  if (
    ["interrupted", "disconnected", "write_failed"].includes(record.delivery) ||
    record.end_reason === "client_interrupted"
  ) {
    return {
      kind: "interrupted",
      label: "结果传输中断",
      note: "传输中途断开，您可能只收到部分结果。",
      tone: "warning",
    };
  }
  if (record.delivery === "complete" && record.execution_available) {
    return {
      kind: "sent",
      label: "系统已返回结果",
      note: "系统记录显示结果已返回，无法确认您是否已查看。",
      tone: "positive",
    };
  }
  return {
    kind: "unknown",
    label: "无法确认是否送达",
    note: "现有记录无法确认结果是否完整送达。",
    tone: "neutral",
  };
}

function balanceOutcome(charge: Charge, account: "user" | "tenant"): Outcome {
  if (charge.state === "pending")
    return { kind: "pending", label: "正在结算", note: "费用还在计算中，请稍后再查最终扣款。", tone: "info" };
  if (charge.state === "review")
    return {
      kind: "review",
      label: "费用待复核",
      note: "这笔费用需要进一步核对，目前还不能确认最终扣款。",
      tone: "warning",
    };
  const unknown: Outcome = {
    kind: "unknown",
    label: "金额待核实",
    note: "当前还不能确认这笔费用，请稍后再查。",
    tone: "warning",
  };
  const charged = account === "user" ? charge.user_charged_micro : charge.tenant_charged_micro;
  if (!hasMicroAmount(charged)) return unknown;
  if (charge.state === "waived") {
    return charged === 0
      ? { kind: "waived", label: "未扣费", note: "本次未扣除余额或计费额度。", tone: "neutral" }
      : unknown;
  }
  const due = account === "user" ? charge.user_due_micro : charge.tenant_due_micro;
  if (due != null && charged !== due) return unknown;
  const isUser = account === "user";
  const subscription = isUser && (charge.source === "subscription" || charge.subscription_used_micro > 0);
  const refunded = charge.state === "refunded";
  if (!refunded && charge.state !== "posted") return unknown;
  const clauses: string[] = [];
  if (charged > 0)
    clauses.push(
      refunded ? "已退回账户余额 " + displayAmount(charged) : "本次扣除账户余额 " + displayAmount(charged),
    );
  else clauses.push("本次未扣除账户余额");
  if (subscription) {
    if (!hasMicroAmount(charge.subscription_used_micro)) return unknown;
    if (charge.subscription_used_micro > 0) {
      const value = displayAmount(charge.subscription_used_micro);
      clauses.push(
        refunded ? "已退回订阅总额度 " + value + "，已结束的限额周期不会重开" : "已使用订阅额度 " + value,
      );
    } else clauses.push("未使用订阅额度");
  }
  const label = refunded
    ? charged > 0
      ? "已退回 " + displayAmount(charged)
      : charge.subscription_used_micro > 0 && isUser
        ? "订阅用量已退回"
        : "余额未扣款"
    : charged > 0
      ? "已扣 " + displayAmount(charged)
      : subscription && charge.subscription_used_micro > 0
        ? "使用订阅额度"
        : "余额未扣款";
  return {
    kind: refunded ? "refunded" : "posted",
    label,
    note: clauses.join("，") + "。",
    tone: refunded ? "positive" : "neutral",
  };
}

function actionFor(record: RequestRecord, role: RecordRole, delivery: Outcome, fee: Outcome) {
  const customer = role === "customer";
  if (record.charge.state === "review" || fee.kind === "unknown") {
    return customer
      ? "请把请求编号提供给客服核对，不要重复提交。"
      : "先核对使用时间和账户，保留请求编号交给负责结算的同事。确认前请勿承诺退款或让客户重复提交。";
  }
  if (record.charge.state === "pending") {
    return "稍后刷新这笔记录即可，无需重新发起生成。";
  }
  if (record.charge.state === "refunded") {
    return customer
      ? "请在账户或订阅中核对退回记录。"
      : "这笔使用费已处理过退回。请核对下方退款记录，不要重复操作。";
  }
  if (record.error?.reason === "tenant_balance") {
    return customer ? "请联系空间管理员检查服务额度。" : "请核对租户的可用余额，个人充值无法解决租户余额不足。";
  }
  if (record.error?.reason === "user_balance" || record.error?.reason === "user_debt") {
    return customer ? "请核对余额和待结清费用，再决定是否充值。" : "请协助客户核对账户余额和待结清费用。";
  }
  if (record.error?.reason === "upstream_rate_limited") {
    return customer
      ? "请先查看原任务是否已有结果。若持续受限，请提供请求编号给客服。"
      : "个人充值无法解除模型服务限制。若同一模型多次受限，请把请求编号、模型和时间交给技术同事核对。";
  }
  if (record.error?.reason === "content_filtered") {
    return customer
      ? "请查看模型返回的说明。如有疑问，可提供请求编号给客服。"
      : "请向客户说明模型的内容限制。若客户认为是误判，请记录请求编号交给技术同事核对，无需收集原始对话。";
  }
  if (delivery.kind === "interrupted") {
    return customer
      ? "请先查看原对话或任务记录，再决定是否重新生成。再次生成可能产生新的费用。"
      : "先核对客户实际收到的内容和完成时间。中断前可能已产生用量，请按记录核实，避免重复生成。";
  }
  if (delivery.kind === "unknown") {
    return customer
      ? "请核对原任务或聊天记录。仍有疑问时，可提供请求编号联系客服。"
      : "请核对客户反馈的时间和原任务记录。仅凭扣款无法确认客户有没有收到结果。";
  }
  if (record.is_error || record.error)
    return customer
      ? "请记录请求编号。问题持续时，可提供给客服核对。"
      : "先核对错误原因。多位客户遇到相同问题时，请把请求编号和时间交给技术同事。";
  return customer
    ? "如未找到结果，请核对原任务或对话记录。"
    : "请核对客户、使用时间和模型是否一致，再回复客户。";
}

export function requestOutcome(record: RequestRecord, role: RecordRole) {
  const delivery = deliveryOutcome(record);
  const userCall = role === "customer" || Boolean(record.user_id);
  const fee = balanceOutcome(record.charge, userCall ? "user" : "tenant");
  const tenantFee = role !== "customer" && userCall ? balanceOutcome(record.charge, "tenant") : undefined;
  // Build a reply strictly from public, enumerated facts and the user's own
  // amount. Never interpolate an upstream message, credential or tenant cost.
  const reply = role !== "customer" && userCall ? [delivery.note, fee.note].join("") : "";
  return { delivery, fee, tenantFee, reply, userCall, action: actionFor(record, role, delivery, fee) };
}
