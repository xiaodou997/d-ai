export function balanceFailureNotice(reason: unknown, customer: boolean) {
  if (reason === "tenant_balance") {
    return { message: customer ? "租户余额不足，请联系租户管理员。" : "租户余额不足，请为租户充值。", recharge: false };
  }
  if (reason === "user_balance" || reason === "user_debt") {
    return {
      message: reason === "user_debt" ? "账户有待结清费用，请充值结清后重试。" : "账户余额不足，请充值后重试。",
      recharge: customer
    };
  }
  return undefined;
}

export const customerRechargePath = "/customer/account/topup";
