export function formatPaid(value?: number | null) {
  if (value == null || !Number.isSafeInteger(value) || value < 0) return "金额待核实";
  return `$${(value / 100).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

export function formatTime(value?: number | null) {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
}

export function partyText(order: { targetType: string; username?: string; userId?: string; tenantName: string; tenantId: string }) {
  return order.targetType === "user"
    ? `${order.username || order.userId || "用户待核实"} · ${order.tenantName || order.tenantId}`
    : order.tenantName || order.tenantId;
}

export function refundMethodText(value: string) {
  return value === "wechat" ? "微信退款" : value === "offline" ? "线下退款" : "方式待核实";
}
