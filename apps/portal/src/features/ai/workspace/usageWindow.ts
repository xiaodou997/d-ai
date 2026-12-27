import type { UsageBucket, UsageOverview } from "../usage/api";

function localDateKey(date: Date) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

// Move by calendar days: in some time zones midnight-to-midnight isn't 24h.
export function sevenDayWindow(now = new Date()) {
  const today = new Date(now);
  today.setHours(0, 0, 0, 0);
  const days = Array.from({ length: 7 }, (_, index) => {
    const start = new Date(today);
    start.setDate(start.getDate() + index - 6);
    const end = new Date(start);
    end.setDate(end.getDate() + 1);
    return {
      key: localDateKey(start), label: `${start.getMonth() + 1}/${start.getDate()}`,
      from: start.toISOString(), to: end.toISOString()
    };
  });
  return {
    days, from: days[0].from, to: days[6].to,
    zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"
  };
}

export type UsageWindow = ReturnType<typeof sevenDayWindow>;
export function netMicro(bucket: UsageBucket) {
  return bucket.user_charged_micro - bucket.user_refunded_micro;
}

export function modelAmounts(report: UsageOverview) {
  const rows = (report.models ?? []).map(model => ({ name: model.key || "未记录模型", amount: netMicro(model) }))
    .filter(item => item.amount > 0);
  const other = netMicro(report.total) - rows.reduce((sum, model) => sum + model.amount, 0);
  if (other > 0) rows.push({ name: "其他模型", amount: other });
  return rows;
}
