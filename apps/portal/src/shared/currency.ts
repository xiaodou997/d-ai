export const MICRO_USD_PER_USD = 1_000_000;

const MICRO_USD_PER_CENT = 10_000;

function finiteNumber(value: number | string | null | undefined): number {
  const numeric = Number(value ?? 0);
  return Number.isFinite(numeric) ? numeric : 0;
}

function normalizeZero(value: number): number {
  return Object.is(value, -0) ? 0 : value;
}

export function truncateUSDForDisplay(value: number | string | null | undefined): number {
  const microUSD = Math.round(finiteNumber(value) * MICRO_USD_PER_USD);
  return normalizeZero(Math.trunc(microUSD / MICRO_USD_PER_CENT) / 100);
}

export function formatDisplayUSD(value: number | string | null | undefined): string {
  return `$${truncateUSDForDisplay(value).toLocaleString("en-US", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2
  })}`;
}

export function formatDisplayMicroUSD(value: number | string | null | undefined): string {
  const cents = Math.trunc(finiteNumber(value) / MICRO_USD_PER_CENT);
  const usd = normalizeZero(cents / 100);
  return `$${usd.toLocaleString("en-US", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2
  })}`;
}

const unitPriceFormat = new Intl.NumberFormat("en-US", {
  minimumFractionDigits: 2,
  maximumFractionDigits: 6
});

// A tariff can be smaller than a cent. Only an actual zero should read as free.
export function formatUnitPriceUSD(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value) || value < 0) return "—";
  if (value > 0 && value < 1 / MICRO_USD_PER_USD) return "<$0.000001";
  return `$${unitPriceFormat.format(value)}`;
}

// Account review must distinguish zero from a sub-cent balance or debt.
export function formatAccountBalanceUSD(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return "待核实";
  return (value < 0 ? "-" : "") + formatUnitPriceUSD(Math.abs(value));
}
