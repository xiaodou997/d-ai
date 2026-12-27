import { describe, expect, it } from "vitest";
import type { UserGroupPolicyRow } from "../model";
import { modeOf, parseRate, policyEffect, samePolicy } from "./policy";

const row: UserGroupPolicyRow = {
  id: "group",
  name: "写作",
  active: true,
  default_user_multiplier: 1.5,
  user_default_visible: true,
  user_bound: false,
  user_multiplier_override: null,
};
describe("user group review", () => {
  it("keeps inherited access distinct from a user grant", () => {
    expect(modeOf(row)).toBe("inherit");
    expect(policyEffect(row).description).toContain("仍可使用");
    expect(policyEffect({ ...row, user_default_visible: false })).toMatchObject({
      enabled: false,
      multiplier: null,
    });
    const explicit = { ...row, user_default_visible: false, user_bound: true };
    expect(modeOf(explicit)).toBe("bind");
    expect(policyEffect(explicit)).toMatchObject({ enabled: true, multiplier: 1.5 });
    expect(policyEffect({ ...explicit, active: false }).enabled).toBe(false);
    expect(policyEffect({ ...explicit, user_multiplier_override: 0 }).multiplier).toBe(0);
    expect(modeOf({ ...explicit, user_multiplier_override: 0 })).toBe("custom");
  });
  it("accepts exact stored rates and rejects a value that would round to zero", () => {
    for (const input of ["", " ", "-1", "0.00001", "NaN", "1e4", "1000000", "1.2.3", "0x1"])
      expect(parseRate(input)).toBeNull();
    expect(parseRate(" 0 ")).toBe(0);
    expect(parseRate("999999.9999")).toBe(999999.9999);
    expect(parseRate("0.0001")).toBe(0.0001);
  });
  it("detects changes to group access, cost and identity while the editor is open", () => {
    expect(samePolicy(row, { ...row })).toBe(true);
    for (const changed of [
      { active: false },
      { id: "other" },
      { name: "renamed" },
      { user_default_visible: false },
      { user_bound: true },
      { default_user_multiplier: 0 },
      { user_multiplier_override: 1.3 },
    ]) {
      expect(samePolicy(row, { ...row, ...changed })).toBe(false);
    }
  });
});
