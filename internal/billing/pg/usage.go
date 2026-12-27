package pg

// NetSettledUsageSQL is the shared read projection for cash consumption
// rankings. The older tenant/system views retain the original gross charges
// but omit the refund state. The ledger currently only supports full refunds.
const NetSettledUsageSQL = `SELECT tenant_id, user_id, created_at, request_source,
 tenant_payable, user_charged FROM ai_consumption_projection
 WHERE billing_status='settled' AND refund_status='none'`
