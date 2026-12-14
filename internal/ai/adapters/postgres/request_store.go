package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
	coreidentity "xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
	workspaceports "xiaodou/dai/internal/ai/workspace/ports"
)

// RequestStore is the execution/financial boundary. It never changes balances
// on the relay path and optional debugging cannot prevent financial sealing.
type RequestStore struct {
	diagnostics    workspaceports.DiagnosticCapture
	financialPool  *pgxpool.Pool
	settlementWake chan struct{}
	mu             sync.Mutex
	cancel         context.CancelFunc
	done           chan struct{}
	pool           *pgxpool.Pool
	biller         usageBiller
	logger         *zap.Logger
	invalidator    apiKeyCacheInvalidator
}

func NewRequestStore(pool *pgxpool.Pool, biller usageBiller, logger *zap.Logger) *RequestStore {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &RequestStore{pool: pool, financialPool: pool, settlementWake: make(chan struct{}, 1), biller: biller, logger: logger}
}
func (s *RequestStore) WithAPIKeyCacheInvalidator(i apiKeyCacheInvalidator) *RequestStore {
	s.invalidator = i
	return s
}
func (s *RequestStore) WithDiagnostics(d workspaceports.DiagnosticCapture) *RequestStore {
	s.diagnostics = d
	return s
}
func (s *RequestStore) Name() string                               { return "request_registration" }
func (s *RequestStore) Rollback(context.Context, *serving.Request) {}
func (s *RequestStore) Execute(ctx context.Context, req *serving.Request) error {
	var healthy bool
	err := s.pool.QueryRow(ctx, `SELECT accepting AND NOT EXISTS(SELECT 1 FROM bill_settlements WHERE state='pending' AND sealed_at<now()-interval '30 seconds') AND NOT EXISTS(SELECT 1 FROM bill_settlements WHERE state='review') FROM bill_record_control WHERE singleton`).Scan(&healthy)
	if err != nil || !healthy {
		return &serving.APIError{Status: 503, Code: "settlement_unavailable", Message: "billing is temporarily unavailable"}
	}
	if err = s.register(ctx, req); err != nil {
		req.RecordRegistrationRejected = true
		return &serving.APIError{Status: 503, Code: "request_registration_failed", Message: "request storage is temporarily unavailable"}
	}
	req.CaptureBody = false
	req.DiagnosticGrantIDs = nil
	req.RecordDebugSessionID = ""
	if s.diagnostics != nil {
		ids, captureErr := s.diagnostics.CaptureGrants(ctx, req.RequestID)
		if captureErr == nil {
			req.DiagnosticGrantIDs = ids
			req.CaptureBody = len(ids) > 0
		}
	}
	leaseCtx, stop := context.WithCancelCause(ctx)
	req.RecordLeaseContext = leaseCtx
	req.RecordLeaseStop = func() { stop(nil) }
	id := req.RequestID
	go func() {
		timer := time.NewTicker(time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-timer.C:
				heartbeat, cancel := context.WithTimeout(leaseCtx, 5*time.Second)
				_, err := s.pool.Exec(heartbeat, `UPDATE ai_request_keys SET lease_until=now()+interval '3 minutes' WHERE request_id=$1 AND sealed_at IS NULL`, id)
				cancel()
				if err != nil {
					s.logger.Warn("request lease heartbeat", zap.Error(err))
					stop(fmt.Errorf("request record lease unavailable: %w", err))
					return
				}
			}
		}
	}()
	return nil
}
func requestOwners(req *serving.Request) (tenant, user, key, source string) {
	if subject := req.RuntimeSubject(); subject != nil {
		tenant = subject.TenantID
		user = subject.UserID
		key = subject.APIKeyID
	}
	if subject := req.RuntimeSubject(); subject != nil {
		source = string(subject.RequestSource)
	}
	if source == "" {
		source = "api_key"
	}
	return
}

func registrationOrigin(req *serving.Request) time.Time {
	if req.StartedAt.IsZero() {
		req.StartedAt = time.Now()
	}
	if !req.BillingOriginAt.IsZero() {
		return req.BillingOriginAt
	}
	return req.StartedAt
}

// Both registration and sealing apply the same optional workspace ownership predicate.
const ownedWorkspaceThreadSQL = `($5='' OR EXISTS (
 SELECT 1 FROM ai_workspace_threads WHERE id=NULLIF($5,'')::uuid
 AND tenant_id=$2 AND COALESCE(user_id,'')=$3
 AND owner_scope=CASE WHEN $3='' THEN 'tenant' ELSE 'user' END AND status='active'))`

// register commits recovery evidence before any upstream attempt.
func (s *RequestStore) register(ctx context.Context, req *serving.Request) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = insertRegistration(ctx, tx, req, true); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertRegistration(ctx context.Context, tx pgx.Tx, req *serving.Request, fresh bool) error {
	if req.RequestID == "" {
		return errors.New("request identity is missing")
	}
	tenant, user, key, source := requestOwners(req)
	origin := registrationOrigin(req)
	pricing, err := json.Marshal(req.BillingSnapshots)
	if err != nil {
		return err
	}
	var at time.Time
	err = tx.QueryRow(ctx, `INSERT INTO ai_request_keys(request_id,epoch,lease_until,tenant_id,user_id,workspace_thread_id)
 SELECT $1,epoch,now()+interval '3 minutes',$2,$3,NULLIF($5,'')::uuid FROM bill_record_control
 WHERE singleton AND $4::timestamptz>=closed_before AND `+ownedWorkspaceThreadSQL+`
 ON CONFLICT(request_id) DO UPDATE SET request_id=EXCLUDED.request_id
 WHERE NOT $6 AND ai_request_keys.tenant_id=EXCLUDED.tenant_id AND ai_request_keys.user_id=EXCLUDED.user_id
 RETURNING registered_at`, req.RequestID, tenant, user, origin, req.WorkspaceThreadID, fresh).Scan(&at)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO ai_requests(created_at,request_id,tenant_id,user_id,api_key_id,model_code,request_source,facts)
 VALUES($1,$2,$3,$4,$5,$6,$7,jsonb_build_object('pricing', $8::jsonb)) ON CONFLICT DO NOTHING`, at, req.RequestID, tenant, user, key, req.ModelCode, source, pricing)
	return err
}

// Return the locked key and the transaction that will write delivery or seal
// it. Recovery registration is needed only when the proof is missing.
func (s *RequestStore) beginSeal(ctx context.Context, req *serving.Request) (pgx.Tx, time.Time, bool, error) {
	tenant, user, _, _ := requestOwners(req)
	origin := registrationOrigin(req)
	for attempt := 0; ; attempt++ {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return nil, time.Time{}, false, err
		}
		var at time.Time
		var sealed bool
		err = tx.QueryRow(ctx, `SELECT k.registered_at,k.sealed_at IS NOT NULL
 FROM ai_request_keys k JOIN ai_requests r ON r.created_at=k.registered_at AND r.request_id=k.request_id
 JOIN bill_record_control c ON c.singleton
 WHERE k.request_id=$1 AND k.tenant_id=$2 AND k.user_id=$3 AND $4::timestamptz>=c.closed_before
 AND `+ownedWorkspaceThreadSQL+` FOR UPDATE OF k`, req.RequestID, tenant, user, origin, req.WorkspaceThreadID).Scan(&at, &sealed)
		if err == nil {
			return tx, at, sealed, nil
		}
		if attempt > 0 || !errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			return nil, time.Time{}, false, err
		}
		if err = insertRegistration(ctx, tx, req, false); err != nil {
			_ = tx.Rollback(ctx)
			return nil, time.Time{}, false, err
		}
		if err = tx.Commit(ctx); err != nil {
			return nil, time.Time{}, false, err
		}
	}
}

// Log seals a request and its charge decision in one transaction. Re-entry may
// update delivery facts, but never replace sealed evidence or enqueue a charge.
func (s *RequestStore) Log(ctx context.Context, req *serving.Request) error {
	if req.RecordRegistrationRejected {
		return nil
	}
	if req.RecordLeaseStop != nil {
		defer req.RecordLeaseStop()
	}
	serving.EnsureSettlementState(req)
	if len(req.Attempts) == 0 {
		req.UsageEvidence = domain.UsageEvidence{}
		req.TokenUsage = domain.TokenUsage{}
		req.MediaUsageConfirmed = false
	}
	serving.ApplyReportedUsage(req)
	tx, at, sealed, err := s.beginSeal(ctx, req)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = writeRequestAttempts(ctx, tx, at, req); err != nil {
		return err
	}
	if sealed && req.RecordedBillingRequestID == req.RequestID {
		if err = updateSealedDelivery(ctx, tx, at, req); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	decision := serving.DecideCompletion(req)
	var bill domain.BillingResult
	if req.Candidate != nil && len(req.Attempts) > 0 && s.biller != nil {
		bill, err = s.biller.Calculate(ctx, req)
		if err != nil {
			return err
		}
	}
	req.BillingResult = bill

	tenant, user, key, source := requestOwners(req)
	meta := map[string]any{"model_code": req.ModelCode, "requested_model": req.RequestedModel, "request_source": source,
		"http_status": req.HTTPStatus, "upstream_status": req.UpstreamStatus, "provider_terminal_state": req.ProviderTerminalState,
		"client_delivery_state": req.ClientDeliveryState, "cancellation_origin": req.CancellationOrigin,
		"first_token_latency_ms": req.FirstTokenMs, "stream": req.IsStream, "billing_source": req.BillingSource}
	if req.Candidate != nil {
		p := buildUsageLogParams(req, bill)
		raw, e := json.Marshal(p)
		if e != nil {
			return e
		}
		if e = json.Unmarshal(raw, &meta); e != nil {
			return e
		}
	}
	for _, k := range []string{"request_status", "error_message", "error_code", "billing_breakdown", "billing_status", "settlement_error", "client_user_agent", "conversation_id", "internal_error_detail", "attempts_detail"} {
		delete(meta, k)
	}
	meta["upstream_attempted"] = req.UpstreamAttempted
	reason := req.FailureReason
	if reason == "" && decision.Error != nil && decision.Error.Stage == "execute" && len(req.Attempts) > 0 {
		switch req.Attempts[len(req.Attempts)-1].Outcome {
		case serving.ResultRateLimited:
			reason = domain.FailureUpstreamRateLimited
		case serving.ResultServerError, serving.ResultTimeout, serving.ResultNetwork, serving.ResultModelError:
			reason = domain.FailureUpstreamUnavailable
		}
	}
	if reason != "" {
		meta["failure_reason"] = reason
	}
	facts, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	mediaUnits := float64(req.TokenUsage.ImageCount)
	if req.CapabilityType == domain.CapabilityVideo {
		mediaUnits = req.TokenUsage.VideoSeconds
	}
	evidence, err := json.Marshal(map[string]any{"usage": req.UsageEvidence, "media_confirmed": req.MediaUsageConfirmed, "media_units": mediaUnits, "media_unit_type": bill.BillableUnitType, "end_reason": decision.EndReason, "reference_cost_micro": bill.CatalogBaseMicro})
	if err != nil {
		return err
	}
	var selectedPricing any
	tenantMultiplier := 0.0
	if req.Candidate != nil {
		selectedPricing = req.BillingSnapshots[req.Candidate.Key()]
		tenantMultiplier = req.Candidate.TenantMultiplier
	}
	pricing, err := json.Marshal(map[string]any{"snapshot": selectedPricing, "tenant_multiplier": tenantMultiplier, "subscription_group_multipliers": req.SubscriptionGroupQuotaDebitMultipliers, "calculation": json.RawMessage(bill.BillingBreakdownJSON)})
	if err != nil {
		return err
	}
	state := "pending"
	tenantDue, userDue, keyDue, subDue := bill.TenantPayableMicro, bill.UserChargedMicro, bill.APIKeyQuotaCostMicro, int64(0)
	if user == "" {
		userDue = 0
	}
	if key == "" {
		keyDue = 0
	}
	if req.BillingSource == "subscription" {
		var metered bool
		subDue, metered = serving.SubscriptionDebitMicro(req)
		if decision.Billable && bill.RetailBaseMicro > 0 && (!metered || req.SubscriptionID == "") {
			return errors.New("subscription settlement evidence is missing")
		}
		userDue = 0
	}
	if !decision.Billable {
		state = "waived"
		tenantDue = 0
		userDue = 0
		keyDue = 0
		subDue = 0
	}
	if state == "pending" && tenantDue == 0 && userDue == 0 && keyDue == 0 && subDue == 0 {
		state = "waived"
		decision.ChargeReason = "zero_charge"
	}
	if sealed {
		// Independent replays need the billing projection for their caller.
		if err = updateSealedDelivery(ctx, tx, at, req); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	interrupted := deliveryInterrupted(req)
	_, err = tx.Exec(ctx, `UPDATE ai_requests SET end_reason=$3,delivery_state=$4,is_error=$5,completed_at=now(),facts=$6 WHERE created_at=$1 AND request_id=$2`, at, req.RequestID, decision.EndReason, string(req.ClientDeliveryState), decision.Error != nil, facts)
	if err != nil {
		return err
	}
	if f := decision.Error; f != nil {
		_, err = tx.Exec(ctx, `INSERT INTO ai_request_errors(created_at,request_id,origin,stage,code,message,internal_detail) VALUES($1,$2,$3,$4,$5,$6,$7)`, at, req.RequestID, f.Origin, f.Stage, f.Code, "请求未完成，请根据错误分类排查", "")
		if err != nil {
			return err
		}
	}

	billingSource := req.BillingSource
	if billingSource == "" {
		billingSource = "payg"
	}
	_, err = tx.Exec(ctx, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,user_id,api_key_id,subscription_id,billing_source,state,reason,tenant_due,user_due,key_due,subscription_due,evidence,pricing,dimensions,delivery_interrupted)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`, at, req.RequestID, tenant, user, key, req.SubscriptionID, billingSource, state, decision.ChargeReason, tenantDue, userDue, keyDue, subDue, evidence, pricing, facts, interrupted)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE ai_request_keys SET sealed_at=now() WHERE request_id=$1`, req.RequestID)
	if err != nil {
		return err
	}
	ecount, icount := 0, 0
	if decision.Error != nil {
		ecount = 1
	}
	if interrupted {
		icount = 1
	}
	_, err = tx.Exec(ctx, `INSERT INTO bill_daily_totals(day,tenant_id,user_id,requests,errors,interruptions,prompt_tokens,completion_tokens)
 VALUES(($1::timestamptz AT TIME ZONE 'UTC')::date,$2,$3,1,$4,$5,$6,$7)
 ON CONFLICT(day,tenant_id,user_id) DO UPDATE SET requests=bill_daily_totals.requests+1,errors=bill_daily_totals.errors+EXCLUDED.errors,interruptions=bill_daily_totals.interruptions+EXCLUDED.interruptions,prompt_tokens=bill_daily_totals.prompt_tokens+EXCLUDED.prompt_tokens,completion_tokens=bill_daily_totals.completion_tokens+EXCLUDED.completion_tokens`, at, tenant, user, ecount, icount, req.TokenUsage.PromptTokens, req.TokenUsage.CompletionTokens)
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("seal request: %w", err)
	}
	if state == "waived" {
		req.BillingStatus = domain.BillingVoid
	} else {
		req.BillingStatus = domain.BillingPending
		s.wakeSettlements()
	}
	req.RecordedBillingRequestID = req.RequestID
	req.BillingReason = decision.ChargeReason
	return nil
}

func deliveryInterrupted(req *serving.Request) bool {
	return req.CancellationOrigin == domain.CancellationClient || req.ClientDeliveryState == domain.ClientDeliveryDisconnected || req.ClientDeliveryState == domain.ClientDeliveryWriteFailed
}
func writeRequestAttempts(ctx context.Context, tx pgx.Tx, at time.Time, req *serving.Request) error {
	for i, attempt := range req.Attempts {
		if err := insertUpstreamAttempt(ctx, tx, at, req.RequestID, i+1, attempt); err != nil {
			return err
		}
	}
	for i, attempt := range req.SkippedAttempts {
		if err := insertUpstreamAttempt(ctx, tx, at, req.RequestID, -i-1, attempt); err != nil {
			return err
		}
	}
	return nil
}
func updateSealedDelivery(ctx context.Context, tx pgx.Tx, at time.Time, req *serving.Request) error {
	_, err := tx.Exec(ctx, `UPDATE ai_requests SET delivery_state=$3,end_reason=CASE WHEN NOT is_error AND $3 IN ('disconnected','write_failed') THEN 'client_interrupted' ELSE end_reason END WHERE created_at=$1 AND request_id=$2`, at, req.RequestID, string(req.ClientDeliveryState))
	if err != nil {
		return err
	}
	if deliveryInterrupted(req) {
		tag, e := tx.Exec(ctx, `UPDATE bill_settlements SET delivery_interrupted=true WHERE created_at=$1 AND request_id=$2 AND NOT delivery_interrupted`, at, req.RequestID)
		if e != nil {
			return e
		}
		if tag.RowsAffected() > 0 {
			tenant, user, _, _ := requestOwners(req)
			if _, e = tx.Exec(ctx, `UPDATE bill_daily_totals SET interruptions=interruptions+1 WHERE day=($1::timestamptz AT TIME ZONE 'UTC')::date AND tenant_id=$2 AND user_id=$3`, at, tenant, user); e != nil {
				return e
			}
		}
	}
	return nil
}

var _ serving.Step = (*RequestStore)(nil)
var _ serving.UsageLogger = (*RequestStore)(nil)
var _ = pgx.ErrNoRows

func (s *RequestStore) WithFinancialPool(pool *pgxpool.Pool) *RequestStore {
	if pool != nil {
		s.financialPool = pool
	}
	return s
}

func (s *RequestStore) invalidateAPIKeyCache(ctx context.Context, subject *coreidentity.Subject) {
	if s == nil || s.invalidator == nil || subject == nil || subject.APIKeyID == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	completion, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.invalidator.DelByID(completion, subject.APIKeyID); err != nil {
		s.logger.Warn("invalidate settled key", zap.Error(err))
	}
}
