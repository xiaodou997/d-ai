import type { TenantAiDashboardTopModel } from "@/api/types/aiTenant";

export type OverviewModel = Pick<TenantAiDashboardTopModel,
  "model_code" | "request_count" | "total_tokens" | "net_tenant_payable_usd">;
