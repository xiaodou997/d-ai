package postgres

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/testsupport"
)

func TestRequestRecordsSeparateErrorsAndScopeFinancialEvidence(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	store := NewRequestStore(pool, fixedUsageBiller{result: domain.BillingResult{CatalogBaseMicro: 50, TenantPayableMicro: 100, UserChargedMicro: 200}}, nil)
	for _, id := range []string{"normal", "disconnect", "error", "foreign"} {
		req := usageCompletionRequest(id, "t", "u")
		req.InternalErrorDetail = "private upstream credential diagnostics"
		if id == "disconnect" {
			req.CancellationOrigin = domain.CancellationClient
			req.ErrorCode = "client_disconnected"
		}
		if id == "error" {
			req.ProviderTerminalState = domain.ProviderTerminalFailed
			req.ErrorCode = "upstream_error"
			req.ErrorMessage = "上游报错"
			req.UpstreamAttempted = true
			req.Attempts[0].Outcome = serving.ResultRateLimited
		}
		if id == "foreign" {
			req.Subject.TenantID = "other"
			req.Subject.UserID = "other"
		}
		if err = store.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	mustExecUsageRepo(t, ctx, pool, `UPDATE bill_settlements SET last_error='private settlement diagnostic' WHERE request_id='normal'`)
	adminRecord, e := store.Record(ctx, domain.RecordScope{Admin: true}, "normal")
	if e != nil || adminRecord.Charge.ProcessingDetail != "" {
		t.Fatalf("unconsented admin settlement diagnostic: %+v %v", adminRecord, e)
	}
	scope := domain.RecordScope{TenantID: "t", UserID: "u", EndUser: true}
	page, err := store.Records(ctx, domain.RecordQuery{RecordScope: scope, Kind: "requests", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Records) != 1 || page.NextCursor == "" {
		t.Fatalf("cursor page=%+v", page)
	}
	next, err := store.Records(ctx, domain.RecordQuery{RecordScope: scope, Kind: "requests", Limit: 1, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Records) != 1 || next.Records[0].RequestID == page.Records[0].RequestID || next.NextCursor != "" {
		t.Fatalf("unstable cursor: %+v", next)
	}
	for _, r := range append(page.Records, next.Records...) {
		if r.IsError || r.Charge.TenantCharged != nil || r.Charge.ReferenceCost != nil || len(r.Pricing) > 0 || r.InternalDetail != "" || r.Charge.ProcessingDetail != "" {
			t.Fatalf("role projection leak: %+v", r)
		}
		if r.Charge.UserCharged != 0 || r.Charge.State != "pending" {
			t.Fatal("pending amount displayed as charged")
		}
	}
	failures, err := store.Records(ctx, domain.RecordQuery{RecordScope: scope, Kind: "errors"})
	if err != nil {
		t.Fatal(err)
	}
	if len(failures.Records) != 1 || failures.Records[0].RequestID != "error" || failures.Records[0].Charge.State != "waived" {
		t.Fatalf("error classification: %+v", failures)
	}
	if failure := failures.Records[0].Error; failure == nil || failure.Reason != domain.FailureUpstreamRateLimited {
		t.Fatalf("missing public upstream rate limit reason: %+v", failure)
	}
	filtered := domain.RecordQuery{RecordScope: domain.RecordScope{Admin: true}, Kind: "errors", ErrorCode: "upstream_error", UpstreamAttempt: "attempted"}
	result, err := store.Records(ctx, filtered)
	if err != nil || len(result.Records) != 1 || result.Records[0].UpstreamAttempted == nil || !*result.Records[0].UpstreamAttempted {
		t.Fatalf("attempted error filter: %+v, %v", result, err)
	}
	totals, err := store.RecordSummary(ctx, filtered)
	if err != nil || totals.Requests != 1 || totals.Errors != 1 {
		t.Fatalf("filtered totals: %+v, %v", totals, err)
	}
	if _, err = store.Record(ctx, scope, "foreign"); err != domain.ErrNotFound {
		t.Fatalf("foreign detail allowed: %v", err)
	}
	raw, _ := json.Marshal(failures)
	var shape map[string]any
	_ = json.Unmarshal(raw, &shape)
	if len(shape) == 0 {
		t.Fatal("invalid response")
	}
	summary, err := store.RecordSummary(ctx, domain.RecordQuery{RecordScope: scope})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Requests != 3 || summary.Errors != 1 || summary.Interruptions != 1 || summary.UserCharged != 0 {
		t.Fatalf("summary=%+v", summary)
	}
	if _, err = store.Records(ctx, domain.RecordQuery{Kind: "errors", Cursor: page.NextCursor}); err != domain.ErrInvalidRecordCursor {
		t.Fatalf("cross-list cursor accepted: %v", err)
	}
}

func TestRecordSearchFiltersListsAndSummary(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO iam_tenants(tenant_id,tenant_name) VALUES ('search-t','Acme Search'),('search-other','Other')`)
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type,nickname) VALUES ('search-u','search-t','alice-search','hash',4,'小明')`)
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO ai_price_books(id,owner_type,status,name) VALUES ('00000000-0000-0000-0000-000000000003','platform','active','Search price book')`)
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO ai_groups(id,tenant_id,name,retail_price_book_id) VALUES ('00000000-0000-0000-0000-000000000002','search-t','Current Group','00000000-0000-0000-0000-000000000003')`)
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO ai_api_keys(id,owner_type,tenant_id,user_id,group_id,key_hash,key_ciphertext,name) VALUES ('00000000-0000-0000-0000-000000000001','user','search-t','search-u','00000000-0000-0000-0000-000000000002','search-hash','cipher','Production Key')`)
	store := NewRequestStore(pool, fixedUsageBiller{result: domain.BillingResult{GroupNameSnapshot: "Premium Search"}}, nil)
	for _, id := range []string{"match", "foreign"} {
		req := usageCompletionRequest("search-"+id, "search-t", "search-u")
		req.Candidate.GroupID = "00000000-0000-0000-0000-000000000002"
		req.Subject.APIKeyID = "00000000-0000-0000-0000-000000000001"
		if id == "foreign" {
			req.Subject.TenantID = "search-other"
			req.Subject.UserID = "other"
		}
		if err := store.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name  string
		query domain.RecordQuery
		want  int
	}{
		{"tenant", domain.RecordQuery{TenantName: "aCmE"}, 1},
		{"username", domain.RecordQuery{UserName: "ALICE"}, 1},
		{"nickname", domain.RecordQuery{UserName: "小明"}, 1},
		{"key tenant correlation", domain.RecordQuery{APIKeyName: "production"}, 1},
		{"current group name", domain.RecordQuery{Group: "Current"}, 1},
		{"group ID", domain.RecordQuery{Group: "00000000-0000-0000-0000-000000000002"}, 2},
		{"group snapshot", domain.RecordQuery{Group: "premium"}, 2},
		{"literal wildcard", domain.RecordQuery{APIKeyName: "%"}, 0},
		{"combined", domain.RecordQuery{TenantName: "Acme", UserName: "alice", Group: "Premium", APIKeyName: "Key"}, 1},
		{"no match", domain.RecordQuery{UserName: "missing"}, 0},
		{"scoped", domain.RecordQuery{RecordScope: domain.RecordScope{TenantID: "search-other"}, UserName: "alice"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := tc.query
			q.Kind = "requests"
			page, err := store.Records(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			total, err := store.RecordSummary(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Records) != tc.want || total.Requests != int64(tc.want) {
				t.Fatalf("list=%+v summary=%+v want=%d", page, total, tc.want)
			}
		})
	}
}

func TestRecordDisplayEvidenceAndRoleProjection(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	store := NewRequestStore(pool, fixedUsageBiller{result: domain.BillingResult{GroupNameSnapshot: "Premium", EffectiveUserMultiplier: 0.3, BillingBreakdownJSON: []byte(`{"tier_receipt":{"requested":"ultrafast","reported":"default","settled":"standard","basis":"upstream"},"user_payable":{"raw_usd":1,"price_lines":{"input_context_tokens":10,"token_price_tier_index":0}},"catalog_base":{"secret_cost":99}}`)}}, nil)
	for _, protocol := range []domain.UpstreamProtocol{domain.ProtocolAnthropicMessages, domain.ProtocolGeminiGenerate, domain.ProtocolOpenAIChat} {
		req := usageCompletionRequest("display-"+string(protocol), "display-t", "display-u")
		req.Candidate.TenantMultiplier = 0.27
		req.UsageEvidence = domain.UsageEvidence{Protocol: protocol, Fields: map[string]int{"input_tokens": 10, "output_tokens": 20, "cache_read_tokens": 3, "cache_write_tokens": 2, "reasoning_tokens": 4}}
		if err := store.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		scope    domain.RecordScope
		admin    bool
		customer bool
	}{
		{domain.RecordScope{Admin: true}, true, false},
		{domain.RecordScope{TenantID: "display-t"}, false, false},
		{domain.RecordScope{TenantID: "display-t", UserID: "display-u", EndUser: true}, false, true},
	} {
		row, err := store.Record(ctx, tc.scope, "display-anthropic_messages")
		if err != nil {
			t.Fatal(err)
		}
		if row.Profile.GroupName != "Premium" || row.Tokens.Total == nil || *row.Tokens.Total != 35 {
			t.Fatalf("missing display facts: %+v", row)
		}
		if (row.AdminContext != nil) != tc.admin || (row.Charge.TenantCharged == nil) != tc.customer {
			t.Fatalf("role projection: %+v", row)
		}
		if tc.admin && (row.AdminContext.TenantMultiplier == nil || *row.AdminContext.TenantMultiplier != 0.27) {
			t.Fatalf("missing tenant multiplier snapshot: %+v", row.AdminContext)
		}
		if !tc.admin {
			var receipt map[string]any
			if err := json.Unmarshal(row.Pricing, &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt["account_price"] != nil || receipt["calculation"] != nil || receipt["user_breakdown"] == nil || receipt["tier_receipt"] == nil {
				t.Fatalf("unsafe/incomplete receipt: %s", row.Pricing)
			}
		}
	}
	q := domain.RecordQuery{RecordScope: domain.RecordScope{TenantID: "display-t"}, Kind: "requests", RequestID: "display-gemini_generate"}
	page, err := store.Records(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := store.RecordSummary(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Records) != 1 || summary.Requests != 1 || summary.TotalTokens != 34 || summary.CacheReadTokens != 3 || summary.TokenSamples != 1 {
		t.Fatalf("filtered totals: %+v %+v", page, summary)
	}
	q.RequestID = ""
	summary, err = store.RecordSummary(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if summary.TotalTokens != 99 || summary.TokenSamples != 3 {
		t.Fatalf("protocol totals: %+v", summary)
	}
}

func TestRecordLoadsAttemptsFromSettlementPartition(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	store := NewRequestStore(pool, fixedUsageBiller{}, nil)
	req := usageCompletionRequest("partition-detail", "tenant-detail", "user-detail")
	req.Attempts = append(req.Attempts, req.Attempts[0])
	if err := store.Log(ctx, req); err != nil {
		t.Fatal(err)
	}
	// A row with the same ID on a different day is not part of this settlement.
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO ai_request_attempts(created_at,request_id,ordinal,facts,outcome)
 SELECT created_at+interval '24 hours',request_id,3,'{}','success' FROM bill_settlements WHERE request_id=$1`, req.RequestID)
	row, err := store.Record(ctx, domain.RecordScope{Admin: true}, req.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if len(row.Attempts) != 2 {
		t.Fatalf("attempts = %s", row.Attempts)
	}
	for i, raw := range row.Attempts {
		var attempt struct {
			Ordinal int `json:"ordinal"`
		}
		if err := json.Unmarshal(raw, &attempt); err != nil || attempt.Ordinal != i+1 {
			t.Fatalf("attempt %d = %s, error = %v", i+1, raw, err)
		}
	}
	tenant, err := store.Record(ctx, domain.RecordScope{TenantID: "tenant-detail"}, req.RequestID)
	if err != nil || len(tenant.Attempts) != 0 {
		t.Fatalf("tenant attempts = %s, error = %v", tenant.Attempts, err)
	}
}

func TestRecordFindsScopedSettlementWithoutMatchingRegistration(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	store := NewRequestStore(pool, nil, nil)
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,user_id,state,reason)
 VALUES(now()-interval '1 minute','legacy-detail','tenant-detail','user-detail','waived','test'),
       (now(),'legacy-detail','tenant-detail','another-user','waived','test')`)
	scope := domain.RecordScope{TenantID: "tenant-detail", UserID: "user-detail", EndUser: true}
	check := func() {
		t.Helper()
		row, err := store.Record(ctx, scope, "legacy-detail")
		if err != nil || row.UserID != scope.UserID || row.Charge.State != "waived" || row.ExecutionAvailable || row.DiagnosticsAvailable {
			t.Fatalf("scoped historical detail = %+v, error = %v", row, err)
		}
		if _, err := store.Record(ctx, domain.RecordScope{TenantID: "foreign"}, "legacy-detail"); err != domain.ErrNotFound {
			t.Fatalf("foreign detail error = %v", err)
		}
	}
	check()
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO ai_request_keys(request_id,registered_at,tenant_id,user_id,epoch,lease_until)
 SELECT s.request_id,s.created_at,s.tenant_id,s.user_id,c.epoch,now()
 FROM bill_settlements s CROSS JOIN bill_record_control c WHERE s.request_id='legacy-detail' AND s.user_id='another-user'`)
	// A registered row outside this scope cannot hide the older visible row.
	check()
	mustExecUsageRepo(t, ctx, pool, `UPDATE ai_request_keys SET registered_at=registered_at-interval '1 month' WHERE request_id='legacy-detail'`)
	check()
	row, err := store.Record(ctx, domain.RecordScope{Admin: true}, "legacy-detail")
	if err != nil || row.UserID != "another-user" {
		t.Fatalf("latest historical detail = %+v, error = %v", row, err)
	}
}

func TestSettlementViewsMatchTotalsWhenExecutionDetailsHaveExpired(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	store := NewRequestStore(pool, fixedUsageBiller{}, nil)
	mustExecUsageRepo(t, ctx, pool, `INSERT INTO bill_settlements
    (created_at,request_id,tenant_id,state,reason,delivery_interrupted,tenant_due,tenant_charged,user_due,user_charged,posted_at,refunded_at,dimensions)
    VALUES
    (now(),'review','t','review','reported_usage',false,50,0,0,0,NULL,NULL,'{}'),
    (now(),'waived','t','waived','request_error_waived',true,0,0,0,0,NULL,NULL,'{"upstream_attempted":false}'),
    (now(),'account','t','posted','reported_usage',true,42,42,0,0,now(),NULL,'{}'),
    (now(),'customer','t','posted','reported_usage',true,0,0,15,15,now(),NULL,'{}'),
    (now(),'free','t','posted','zero_charge',true,0,0,0,0,now(),NULL,'{}'),
    (now(),'delivered','t','posted','reported_usage',false,50,50,1,1,now(),NULL,'{}'),
    (now(),'refunded','t','refunded','reported_usage',true,50,50,1,1,now(),now(),'{}'),
    (now(),'other','other','posted','reported_usage',true,50,50,1,1,now(),NULL,'{}')`)
	for _, tc := range []struct {
		filter, attempt string
		count           int
		want            string
	}{
		{"review", "", 1, "review"},
		{"charged_interrupted", "", 2, "customer"},
		{"refunded", "", 1, "refunded"},
		{"", "not_attempted", 1, "waived"},
		{"", "unknown", 6, "review"},
	} {
		q := domain.RecordQuery{RecordScope: domain.RecordScope{Admin: true, TenantID: "t"}, Kind: "settlements", SettlementFilter: tc.filter, UpstreamAttempt: tc.attempt, Limit: 1}
		result, err := store.Records(ctx, q)
		if err != nil || len(result.Records) != 1 || result.Records[0].RequestID != tc.want {
			t.Fatalf("list %+v: %+v %v", tc, result, err)
		}
		totals, err := store.RecordSummary(ctx, q)
		if err != nil || int(totals.Requests) != tc.count {
			t.Fatalf("summary %+v: %+v %v", tc, totals, err)
		}
		if tc.filter == "charged_interrupted" {
			if result.NextCursor == "" || result.Records[0].Delivery != "interrupted" || totals.Interruptions != 2 || totals.UserCharged != 15 {
				t.Fatalf("interruption %+v %+v", result, totals)
			}
			q.Cursor = result.NextCursor
			next, err := store.Records(ctx, q)
			if err != nil || len(next.Records) != 1 || next.Records[0].RequestID != "account" || next.NextCursor != "" {
				t.Fatalf("second page %+v %v", next, err)
			}
		}
	}
}

func TestRecordReportsQuotaAndRoutedPersistentEffort(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	store := NewRequestStore(pool, fixedUsageBiller{}, nil)
	req := usageCompletionRequest("stream-quota", "t", "u")
	req.RequestedModel = "customer-alias"
	req.ClientProtocol = domain.ProtocolOpenAIResponses
	req.Candidate.Protocol = domain.ProtocolOpenAIResponses
	req.Candidate.UpstreamModel = "gpt-6.3-astra"
	req.ReasoningEffort = "low"
	req.Envelope = &serving.RequestEnvelope{ClientBody: []byte(`{"model":"customer-alias","reasoning":{"effort":"low","experimental":{"persistent":{"deadline":"24h"}}}}`)}
	req.ProviderTerminalState = domain.ProviderTerminalFailed
	req.ErrorCode = "upstream_error"
	req.UpstreamAttempted = true
	req.Attempts[0].Outcome = serving.ResultQuotaExhausted
	if err := store.Log(ctx, req); err != nil {
		t.Fatal(err)
	}
	got, err := store.Record(ctx, domain.RecordScope{TenantID: "t", UserID: "u", EndUser: true}, req.RequestID)
	if err != nil || got.Error == nil || got.Error.Reason != domain.FailureUpstreamRateLimited || got.Charge.State != "waived" || got.Profile.ReasoningEffort != "persistent" {
		t.Fatalf("unexpected quota record: %+v err=%v", got, err)
	}
	filtered := usageCompletionRequest("filtered", "t", "u")
	filtered.ProviderTerminalState = domain.ProviderTerminalIncomplete
	filtered.FailureReason = domain.FailureContentFiltered
	if err := store.Log(ctx, filtered); err != nil {
		t.Fatal(err)
	}
	view, err := store.Record(ctx, domain.RecordScope{TenantID: "t", UserID: "u", EndUser: true}, filtered.RequestID)
	if err != nil || view.Error == nil || view.Error.Reason != domain.FailureContentFiltered || view.Charge.State != "waived" {
		t.Fatalf("unexpected filter record: %+v err=%v", view, err)
	}
	req.Candidate.UpstreamModel = "gpt-6.2-astra"
	if req.LoggedReasoningEffort() != "low" {
		t.Fatal("persistent mode leaked into another route")
	}
	req.Candidate.UpstreamModel = "gpt-6.3-astra"
	req.Envelope.ClientBody = []byte(`{"reasoning":{"experimental":{"persistent":false}}}`)
	if req.LoggedReasoningEffort() != "low" {
		t.Fatal("a boolean was treated as a persistent configuration")
	}
}

func TestRefundTimeSeparatesOriginalDebitsFromReturns(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	store := NewRequestStore(pool, fixedUsageBiller{}, nil)
	start := time.Now().UTC().Truncate(24 * time.Hour)
	end := start.Add(24 * time.Hour)
	_, err = pool.Exec(ctx, `INSERT INTO bill_settlements
 (created_at,request_id,tenant_id,user_id,state,reason,tenant_due,tenant_charged,user_due,user_charged,subscription_due,key_due,posted_at,refunded_at)
 SELECT $1::timestamptz-back,id,tenant,usr,'refunded','reported_usage',30,30,20,20,10,5,$1::timestamptz-back+interval '1 minute',$1::timestamptz+elapsed
 FROM (VALUES
 ('a','t','u',interval '1 day',interval '0 hours'),
 ('b','t','u',interval '2 days',interval '0 hours'),
 ('c','t','v',interval '1 day',interval '9 hours'),
 ('foreign','other','u',interval '1 day',interval '0 hours'),
 ('tomorrow','t','u',interval '1 day',interval '24 hours'),
 ('yesterday','t','u',interval '1 day',interval '-1 microsecond')
 ) AS sample(id,tenant,usr,back,elapsed)`, start)
	if err != nil {
		t.Fatal(err)
	}
	q := domain.RecordQuery{RecordScope: domain.RecordScope{TenantID: "t"}, Kind: "settlements", ByRefundTime: true, From: &start, To: &end, Limit: 1}
	total, err := store.RecordSummary(ctx, q)
	if err != nil || total.Requests != 3 || total.UserRefunded != 60 || *total.TenantRefunded != 90 || *total.SubscriptionRefunded != 30 || *total.KeyRefunded != 15 {
		t.Fatalf("summary %+v %v", total, err)
	}
	for _, want := range []string{"c", "b", "a"} {
		page, err := store.Records(ctx, q)
		if err != nil || len(page.Records) != 1 || page.Records[0].RequestID != want || page.Records[0].ExecutionAvailable || page.Records[0].Charge.RefundedAt == nil || !page.Records[0].Charge.PostedAt.Before(start) {
			t.Fatalf("want %s got %+v %v", want, page, err)
		}
		detail, err := store.Record(ctx, q.RecordScope, want)
		if err != nil || detail.Charge.UserCharged != page.Records[0].Charge.UserCharged || !detail.Charge.RefundedAt.Equal(*page.Records[0].Charge.RefundedAt) {
			t.Fatalf("detail %+v %v", detail, err)
		}
		q.Cursor = page.NextCursor
		if want == "c" {
			normal := q
			normal.ByRefundTime = false
			if _, err = store.Records(ctx, normal); err != domain.ErrInvalidRecordCursor {
				t.Fatalf("cross-axis cursor accepted: %v", err)
			}
		}
	}
	if q.Cursor != "" {
		t.Fatal("unexpected extra page")
	}
	q.UserID = "u"
	total, err = store.RecordSummary(ctx, q)
	if err != nil || total.Requests != 2 || total.UserRefunded != 40 {
		t.Fatalf("scope %+v %v", total, err)
	}
	q.ByRefundTime = false
	q.SettlementFilter = "refunded"
	q.Admin = true
	total, err = store.RecordSummary(ctx, q)
	if err != nil || total.Requests != 0 || total.UserRefunded != 0 {
		t.Fatalf("request date changed %+v %v", total, err)
	}
	previous := start.Add(-24 * time.Hour)
	q.From, q.To = &previous, &start
	total, err = store.RecordSummary(ctx, q)
	if err != nil || total.Requests != 3 || total.UserCharged != 60 || total.UserRefunded != 60 {
		t.Fatalf("original day %+v %v", total, err)
	}
}
