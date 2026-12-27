import type { RecordRole } from "./recordPresentation";

// Only one identifier belongs in a URL. Never forward a pasted HTTP log,
// credentials, a complete link or an arbitrary path to the detail endpoint.
export function parseSupportNumber(input: string) {
  const raw = input.trim();
  if (!raw) return { error: "请输入请求编号。没有编号时，可以按时间和用户查找。" };
  const id = raw.replace(/^(?:请求\s*(?:编号|ID)|(?:X[-_])?Request[-_ ]?ID)\s*[：:=]\s*/i, "");
  if (/^(?:sk[-_]|bearer\b|eyJ[A-Za-z0-9_-]+\.)/i.test(id)) {
    return { error: "这里需要请求编号。请勿粘贴密钥或登录凭据。" };
  }
  if (!/^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$/.test(id)) {
    return { error: "请只粘贴一笔请求的编号，无需附带网址、截图或整段错误信息。" };
  }
  return { id };
}

export function requestReadFailure(error: unknown, role: RecordRole) {
  const status = typeof error === "object" && error && "status" in error ? error.status : null;
  if (status === 404 || status === 403) {
    return role === "customer"
      ? "未找到当前账号可查看的记录。请核对请求编号或从使用记录按时间查找。"
      : "没有找到可查看的使用记录。请核对请求编号和账号范围。充值订单请在充值记录中查找。";
  }
  return "暂时无法核实这笔使用情况。请稍后重试，查询不会再次调用模型或扣费。";
}
