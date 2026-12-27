package postgres

import (
	"context"
	"fmt"

	"xiaodou/dai/internal/ai/domain"
)

// Read all charts from a single bounded snapshot. Only tenant reports group
// by caller. Resolve at most six names after ranking, in the same tenant.
// Financial and usage evidence outlive the request log partitions.
const usageOverviewSQL = `
 WITH facts AS (
   SELECT
     CASE WHEN $2 <> '' THEN (s.created_at AT TIME ZONE $5)::date END AS local_day,
     coalesce(s.dimensions->>'model_code','') AS model,
     CASE WHEN $2 = '' THEN coalesce(s.dimensions->>'request_source','') END AS source,
     CASE WHEN $2 = '' THEN s.user_id END AS actor,
     s.created_at, s.reason, s.user_charged, s.tenant_charged, s.state,
     s.evidence->'usage'->'reported_fields' AS reported,
     (` + recordTokenTotalSQL + `) AS tokens,
     (s.dimensions->>'request_total_ms')::float8 AS elapsed
   FROM bill_settlements s
   WHERE s.tenant_id=$1 AND ($2='' OR s.user_id=$2)
     AND s.created_at >= $3 AND s.created_at < $4
     AND ($6='' OR s.dimensions->>'request_source'=$6)
 ), totals AS (
   SELECT CASE
            WHEN grouping(local_day)=0 THEN 'day'
            WHEN grouping(model)=0 THEN 'model'
            WHEN grouping(source)=0 THEN 'source'
            WHEN grouping(actor)=0 THEN 'user'
            ELSE 'total'
          END AS kind,
          coalesce(to_char(local_day,'YYYY-MM-DD'),model,source,actor,'') AS id,
          count(*) AS requests,
          count(*) FILTER (WHERE reason IN ('request_error_waived','unconfirmed_execution')) AS errors,
          count(*) FILTER (WHERE reported <> '{}'::jsonb) AS samples,
          coalesce(sum((reported->>'input_tokens')::bigint),0)::bigint AS inputs,
          coalesce(sum((reported->>'output_tokens')::bigint),0)::bigint AS outputs,
          coalesce(sum(tokens),0)::bigint AS tokens,
          coalesce(sum(user_charged),0)::bigint AS charged,
          coalesce(sum(user_charged) FILTER (WHERE state='refunded'),0)::bigint AS refunded,
          CASE WHEN $2='' THEN coalesce(sum(tenant_charged) FILTER (WHERE state='posted'),0)::bigint END AS tenant_net,
          avg(elapsed) FILTER (WHERE elapsed>0) AS avg_total_ms, max(created_at) AS last_active
   FROM facts
   GROUP BY GROUPING SETS ((), (local_day), (model), (source), (actor))
   HAVING (grouping(local_day)=1 OR $2 <> '') AND (grouping(actor,source)=3 OR $2='')
 ), ranked AS (
   SELECT *, row_number() OVER (PARTITION BY kind ORDER BY
     CASE WHEN kind='model' THEN coalesce(tenant_net, charged-refunded) END DESC,
     CASE WHEN kind='user' THEN requests END DESC,
     CASE WHEN kind='user' THEN charged-refunded END DESC,
     id) AS pos
   FROM totals
 )
 SELECT b.kind, b.id, b.requests, b.errors, b.samples, b.inputs, b.outputs, b.tokens,
        b.charged, b.refunded, b.tenant_net, b.avg_total_ms, b.last_active,
        coalesce(u.username,'')
 FROM ranked b
 LEFT JOIN iam_accounts u ON b.kind='user' AND u.tenant_id=$1 AND u.user_id=b.id AND u.user_type=4
 WHERE (b.kind <> 'model' OR b.pos<=8) AND (b.kind <> 'user' OR b.pos<=6)
 ORDER BY b.kind, b.pos`

func (s *RequestStore) UsageOverview(ctx context.Context, q domain.UsageOverviewQuery) (domain.UsageOverview, error) {
	out := domain.UsageOverview{
		Days: []domain.UsageBucket{}, Models: []domain.UsageBucket{},
		Sources: []domain.UsageBucket{}, Users: []domain.UsageBucket{},
	}
	if q.TenantID == "" || q.Admin || q.EndUser != (q.UserID != "") {
		return out, fmt.Errorf("usage overview requires a tenant or customer scope")
	}
	rows, err := s.pool.Query(ctx, usageOverviewSQL, q.TenantID, q.UserID, q.From, q.To, q.TimeZone, q.Source)
	if err != nil {
		return out, fmt.Errorf("usage overview: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var b domain.UsageBucket
		if err := rows.Scan(&kind, &b.Key, &b.Requests, &b.Errors, &b.TokenSamples, &b.InputTokens, &b.OutputTokens, &b.TotalTokens,
			&b.UserCharged, &b.UserRefunded, &b.TenantNet, &b.AvgTotalMs, &b.LastActive, &b.UserName); err != nil {
			return out, err
		}
		switch kind {
		case "total":
			out.Total = b
		case "day":
			out.Days = append(out.Days, b)
		case "model":
			out.Models = append(out.Models, b)
		case "source":
			out.Sources = append(out.Sources, b)
		case "user":
			out.Users = append(out.Users, b)
		}
	}
	return out, rows.Err()
}
