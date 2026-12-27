import type { TenantAiVisibleGroup, TenantAiUserGroup } from "@/api/types/aiTenant";
import type { UserGroupPolicyRow } from "../model";
import { formatMultiplier } from "./presentation";

export type GroupMode = "inherit" | "bind" | "custom";

export function policyRows(
  groups: TenantAiVisibleGroup[],
  bindings: TenantAiUserGroup[],
): UserGroupPolicyRow[] {
  const byGroup = new Map(bindings.map((binding) => [binding.group_id, binding]));
  return groups.map((group) => {
    const binding = byGroup.get(group.id);
    const rate = binding?.multiplier_override ?? null;
    if (
      !group.id ||
      !["active", "disabled"].includes(group.status) ||
      typeof group.user_default_visible !== "boolean" ||
      !Number.isFinite(group.default_user_multiplier) ||
      group.default_user_multiplier < 0 ||
      (rate !== null && (!Number.isFinite(rate) || rate < 0))
    )
      throw new Error("Invalid group policy");
    return {
      id: group.id,
      name: group.name,
      active: group.status === "active",
      default_user_multiplier: group.default_user_multiplier,
      user_default_visible: group.user_default_visible,
      user_bound: !!binding,
      user_multiplier_override: rate,
    };
  });
}

export function modeOf(row: UserGroupPolicyRow): GroupMode {
  if (!row.user_bound) return "inherit";
  return row.user_multiplier_override === null ? "bind" : "custom";
}

export function samePolicy(a: UserGroupPolicyRow, b: UserGroupPolicyRow) {
  return (
    a.id === b.id &&
    a.name === b.name &&
    a.active === b.active &&
    a.user_default_visible === b.user_default_visible &&
    a.default_user_multiplier === b.default_user_multiplier &&
    a.user_bound === b.user_bound &&
    a.user_multiplier_override === b.user_multiplier_override
  );
}

// The stored multiplier has four fractional digits. Refuse silent rounding,
// especially when a tiny non-zero value would otherwise become zero.
export function parseRate(input: string): number | null {
  const value = input.trim();
  if (!/^\d+(?:\.\d{1,4})?$/.test(value)) return null;
  const n = Number(value);
  return Number.isFinite(n) && n < 1_000_000 ? n : null;
}

export function policyEffect(row: UserGroupPolicyRow) {
  const open = row.user_bound || row.user_default_visible;
  const multiplier = row.user_multiplier_override ?? row.default_user_multiplier;
  const normal = open ? "已开放 · " + formatMultiplier(multiplier) : "未开放";
  const mode = modeOf(row);
  const description =
    mode === "inherit"
      ? open
        ? "跟随默认设置，仍可使用该分组。"
        : "跟随默认设置，用户将无法通过该分组使用模型。"
      : mode === "bind"
        ? "单独开放，使用分组默认倍率。"
        : "单独开放，使用这名用户的专属倍率。";
  return {
    label: row.active ? normal : "分组已停用",
    multiplier: open ? multiplier : null,
    description: row.active ? description : "当前分组已停用。下列设置只在分组重新启用后生效。" + description,
    enabled: row.active && open,
  };
}
