package pg

// Keep the gateway's short-circuiting checks separate from dashboard counts.
// In particular, age is measured from sealing, not request creation or the
// next retry time. Review items do not age out of admission control.
const OverdueSettlementSQL = "state='pending' AND sealed_at < now() - interval '30 seconds'"

const SettlementAdmissionSQL = `SELECT accepting
 AND NOT EXISTS (SELECT 1 FROM bill_settlements WHERE ` + OverdueSettlementSQL + `)
 AND NOT EXISTS (SELECT 1 FROM bill_settlements WHERE state='review')
 FROM bill_record_control WHERE singleton`
