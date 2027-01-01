package serving

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"xiaodou/dai/internal/ai/clientruntime"
	corebridge "xiaodou/dai/internal/ai/core/bridge"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
	"xiaodou/dai/internal/ai/upstreamcompat"
	"xiaodou/dai/internal/ai/upstreamquota"
)

func (s *ExecuteStep) usesClientRuntime(candidate *domain.RouteCandidate) bool {
	return s != nil &&
		s.ClientRuntime != nil &&
		candidate != nil &&
		candidate.IsPoolRoute() &&
		s.ClientRuntime.SupportsInvocation(candidate.FixedProviderType, candidate.Protocol)
}

func buildClientInvocation(req *Request, candidate *domain.RouteCandidate, prepared corebridge.PreparedRequest, contentType string) clientruntime.Invocation {
	operation := clientruntime.OperationGenerateContent
	switch candidate.FixedProviderType {
	case domain.FixedProviderCodex:
		operation = clientruntime.OperationResponses
		if req != nil && domain.IsResponsesCompactPath(req.ClientPath) {
			operation = clientruntime.OperationCompact
		}
	case domain.FixedProviderClaudeOAuth:
		operation = clientruntime.OperationMessages
	}
	affinityKey := ""
	if req != nil {
		affinityKey = req.ConversationID
	}
	invocation := clientruntime.Invocation{
		Provider:    candidate.FixedProviderType,
		Operation:   operation,
		Protocol:    candidate.Protocol,
		Model:       candidate.EffectiveUpstreamModel(),
		Body:        prepared.Body,
		ContentType: contentType,
		Stream:      req != nil && req.UpstreamStream(),
		AffinityKey: affinityKey,
	}
	if req != nil {
		if req.Envelope != nil && req.Envelope.R != nil {
			invocation.ThreadID = req.Envelope.R.Header.Get("thread-id")
			invocation.WindowID = req.Envelope.R.Header.Get("x-codex-window-id")
		}
		if req.Subject != nil {
			invocation.CallerScope = strings.Join([]string{req.Subject.TenantID, req.Subject.UserID, req.Subject.APIKeyID}, "\x00")
		}
		invocation.ServiceTier = req.ServiceTier
		invocation.RequestID = req.RequestID
		invocation.Credential = clientruntime.SnapshotCredential(req.SelectedCredential)
		if req.Envelope != nil && req.Envelope.R != nil {
			invocation.IncomingAnthropicBeta = req.Envelope.R.Header.Get("anthropic-beta")
		}
	}
	return invocation
}

// acquireUpstreamSlot claims one concurrency slot on a direct upstream account.
func (s *ExecuteStep) acquireUpstreamSlot(ctx context.Context, req *Request, candidate *domain.RouteCandidate) (UpstreamSlot, error) {
	if candidate == nil || candidate.EffectiveAccountID() == "" || candidate.UpstreamConcurrencyLimit == nil || *candidate.UpstreamConcurrencyLimit <= 0 {
		return nil, nil
	}
	if s.UpstreamLimiter == nil {
		return nil, ErrUpstreamConcurrencyLimiterUnavailable
	}
	requestID := ""
	if req != nil {
		requestID = req.RequestID + ":" + uuid.NewString()
	}
	return s.UpstreamLimiter.Acquire(ctx, candidate.EffectiveAccountID(), requestID, *candidate.UpstreamConcurrencyLimit, upstreamSlotLeaseTTL(candidate))
}

// upstreamSlotLeaseTTL bounds how long a slot can be stranded if the process
// dies before releasing it. The normal path releases via defer, so this only
// has to outlast one attempt: the attempt's own duration cap plus a margin.
func upstreamSlotLeaseTTL(candidate *domain.RouteCandidate) time.Duration {
	ttl := time.Duration(0)
	if candidate != nil {
		ttl = candidate.Timeouts.MaxDuration
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return ttl + time.Minute
}

func requestContextError(parentCtx, executionCtx context.Context, req *Request) error {
	if executionCtx == nil || executionCtx.Err() == nil {
		return nil
	}
	if parentCtx == nil || parentCtx.Err() == nil {
		if errors.Is(context.Cause(executionCtx), ErrRetryDeadlineExceeded) {
			req.RequestStatus = domain.RequestFailed
			req.ErrorCode = "retry_deadline_exhausted"
			req.ErrorMessage = "the total upstream retry deadline was exhausted"
			return apiError(http.StatusGatewayTimeout, req.ErrorCode, req.ErrorMessage)
		}
	}
	if isClientContextCancellation(parentCtx) {
		markClientCancellation(req)
	} else {
		req.RequestStatus = domain.RequestFailed
		req.CancellationOrigin = domain.CancellationGateway
		req.BillingReason = "execution_context_cancelled"
	}
	if req.CancellationOrigin == domain.CancellationGateway {
		req.ErrorCode = "execution_context_cancelled"
		req.ErrorMessage = "the gateway execution context ended before completion"
	} else {
		req.ErrorCode = "client_disconnected"
		req.ErrorMessage = "request context ended before execution completed"
	}
	return apiError(http.StatusGatewayTimeout, req.ErrorCode, req.ErrorMessage)
}

func hasUnusedCandidate(req *Request) bool {
	if req == nil {
		return false
	}
	for _, candidate := range req.Candidates {
		if candidate != nil && !req.UsedCandidates[candidate.Key()] {
			return true
		}
	}
	return false
}

// attemptResult is what one runAttempt invocation tells the loop to do next.
type attemptResult struct {
	finished bool     // true = exit Execute, return finalErr (nil = success)
	decision Decision // valid when finished=false
	finalErr error    // success error (nil) when finished, otherwise lastErr to remember
}

// precommitError marks an upstream attempt that failed AFTER 2xx response
// headers but BEFORE any byte was committed to the client (empty stream,
// 200-with-error-body, first SSE frame was an error, or a first-byte timeout).
// Because nothing was written downstream, the execute loop can still fail over
// to another route.
type precommitError struct {
	local      bool
	cause      error
	httpStatus int // upstream HTTP status (usually 200)
	message    string
}

func (e *precommitError) Error() string { return e.message }
func (e *precommitError) Unwrap() error { return e.cause }

// postcommitError marks a streaming attempt that broke AFTER 200 OK was
// committed to the client (idle timeout, max-duration, mid-stream upstream
// drop). No failover is possible; the client has already been sent a
// protocol-level error frame. It is reported to the breaker as a failure.
type postcommitError struct {
	code    string
	message string
}

func (e *postcommitError) Error() string { return e.message }

// runAttempt executes one upstream call and handles the response. It owns a
// deadlineController (defer stop) whose context is bound to the HTTP request,
// so response-header / first-byte / idle / max-duration timeouts each cancel the
// in-flight call cleanly. The relay finishes BEFORE this function returns.
//
// slot is the caller-acquired upstream concurrency slot (nil when the account is
// unlimited). Releasing it here — rather than in the caller — keeps the slot
// held across the relay and returns it on every exit path, including the ones
// that abandon this route and fail over to another account.
func (s *ExecuteStep) runAttempt(parentCtx context.Context, req *Request, cand *domain.RouteCandidate, prepared corebridge.PreparedRequest, upReq *UpstreamRequest, score float64, slot UpstreamSlot) attemptResult {
	resetAttemptUsage(req)
	if slot != nil {
		defer slot.Release(parentCtx)
	}
	if req.BeforeAttempt != nil {
		if err := req.BeforeAttempt(parentCtx); err != nil {
			s.releaseAvailability(req)
			return attemptResult{finished: true, finalErr: apiErrorWithCause(http.StatusForbidden, "workspace_access_changed", "workspace execution is no longer authorized", err)}
		}
	}
	dc := newDeadlineController(parentCtx, cand.Timeouts)
	defer dc.stop()
	attemptStartedAt := time.Now()
	req.FirstTokenMs = 0
	req.MarkFirstAttemptStarted(attemptStartedAt)

	// Track both concrete-account load and pool load for group-level scoring.
	capacityKeys := []string{cand.CapacityKey()}
	if cand.IsPoolRoute() && cand.CredentialID != "" {
		capacityKeys = append(capacityKeys, poolTarget(cand).CapacityKey())
	}
	for _, key := range capacityKeys {
		if stats, ok := s.Stats.(routing.InflightLeaseStats); ok {
			token := uuid.NewString()
			stats.BeginInflight(parentCtx, key, token, candidateProbeLease(cand))
			defer stats.EndInflight(context.WithoutCancel(parentCtx), key, token)
		} else if s.Stats != nil {
			s.Stats.IncrInflight(parentCtx, key)
			defer s.Stats.DecrInflight(context.WithoutCancel(parentCtx), key)
		}
	}

	upstreamURL := cand.BaseURL
	upstreamContentType := prepared.ContentType
	if upReq != nil {
		upstreamURL = upReq.URL
		upstreamContentType = upReq.Headers["Content-Type"]
	}
	if upstreamContentType == "" && req.Envelope != nil && req.Envelope.R != nil {
		upstreamContentType = req.Envelope.R.Header.Get("Content-Type")
	}
	upstreamRequestSummary := "" // Content is captured only by owner-authorized diagnostics.
	startFields := []zap.Field{
		zap.String("upstream_url", upstreamURL),
		zap.String("model_code", req.ModelCode),
		zap.String("upstream_model", cand.UpstreamModel),
		zap.String("provider_code", cand.ProviderCode),
		zap.Bool("is_stream", req.IsStream),
	}
	startFields = append(startFields, timeoutLogFields(cand.Timeouts)...)
	startFields = requestLogFields(req, startFields...)
	zap.L().Info("upstream call started", startFields...)
	if req.SelectedCredential != nil {
		if usage, ok := s.OAuthPool.(interface{ RecordUsed(context.Context, string) }); ok {
			usage.RecordUsed(parentCtx, req.SelectedCredential.ID)
		}
	}
	transportStartedAt := time.Now()
	var (
		upResp       *UpstreamResponse
		callErr      error
		runtimeTrace *clientruntime.Trace
	)
	if s.usesClientRuntime(cand) {
		exchange, invokeErr := s.ClientRuntime.Invoke(dc.ctx, buildClientInvocation(req, cand, prepared, upstreamContentType))
		callErr = invokeErr
		if exchange != nil {
			trace := exchange.Trace
			req.UpstreamAttempted = req.UpstreamAttempted || trace.ProviderCalls > 0
			runtimeTrace = &trace
			if trace.RequestURL != "" {
				upstreamURL = trace.RequestURL
			}
			if exchange.Response != nil {
				upResp = &UpstreamResponse{
					StatusCode: exchange.Response.StatusCode,
					Headers:    exchange.Response.Headers,
					Body:       exchange.Response.Body,
				}
			}
		}
	} else {
		req.UpstreamAttempted = true
		upResp, callErr = s.Transport.Do(dc.ctx, upReq)
	}
	var localRuntime *clientruntime.Error
	if errors.As(callErr, &localRuntime) {
		if localRuntime.Code == clientruntime.ErrorTransport {
			req.UpstreamAttempted = true
		} else if runtimeTrace == nil || runtimeTrace.ProviderCalls == 0 {
			req.recordSkippedCandidate(cand, "local_request_error")
			s.releaseAvailability(req)
			return attemptResult{decision: DecisionRetry, finalErr: apiError(502, "upstream_request_build_failed", "upstream request could not be prepared")}
		}
	}
	defer drainAndClose(upResp)
	latencyMs := int(time.Since(transportStartedAt).Milliseconds())
	phaseCause := dc.cause()
	if callErr == nil {
		dc.headersReceived() // response-header phase done → first-byte phase
	} else if phaseCause != nil {
		// A phase timeout cancelled the request — surface the precise cause so
		// the classifier logs "timeout" rather than a generic transport error.
		callErr = phaseCause
	}

	status := 0
	if upResp != nil {
		status = upResp.StatusCode
	}
	if req.SelectedCredential != nil && upResp != nil && callErr == nil {
		if quota := upstreamquota.FromHeaders(cand.FixedProviderType, cand.EffectiveUpstreamModel(), upResp.Headers, time.Now()); quota != nil {
			if observer, ok := s.OAuthPool.(interface {
				ObserveCredentialQuota(context.Context, string, int64, domain.CredentialQuota) error
			}); ok {
				if err := observer.ObserveCredentialQuota(parentCtx, req.SelectedCredential.ID, req.SelectedCredential.TokenVersion, *quota); err != nil {
					zap.L().Warn("quota observation failed", zap.Error(err))
				}
			}
		}
	}
	outcome := ClassifyResponse(status, upstreamHeaders(upResp), "", callErr)
	if callErr != nil && phaseCause == nil && parentCtx.Err() != nil {
		outcome = Outcome{Status: ResultCanceled, Err: parentCtx.Err()}
	}
	req.UpstreamStatus = status
	req.LatencyMs = latencyMs
	s.recordAttempt(req, cand, outcome, attemptStartedAt, transportStartedAt, latencyMs, score)
	attemptIndex := len(req.Attempts) - 1
	if upResp != nil {
		req.Attempts[attemptIndex].UpstreamRequestID = truncateValidUTF8(upResp.Headers.Get("x-request-id"), 256)
	}
	if runtimeTrace != nil {
		req.Attempts[attemptIndex].ProfileRevision = runtimeTrace.ProfileRevision
	}
	defer func() {
		req.CompleteAttempt(attemptIndex, time.Now())
		s.finishAvailability(req)
		if req.InternalErrorDetail != "" {
			req.Attempts[attemptIndex].ErrorMsg = req.InternalErrorDetail
		}
		s.recordCompletedAttempt(parentCtx, req, cand, attemptIndex)
	}()
	if outcome.Status == ResultCanceled {
		s.releaseAvailability(req)
		if errors.Is(context.Cause(parentCtx), ErrRetryDeadlineExceeded) {
			req.RequestStatus = domain.RequestFailed
			req.CancellationOrigin = domain.CancellationGateway
			req.BillingReason = "retry_deadline_exhausted"
			req.ErrorCode = "retry_deadline_exhausted"
			req.ErrorMessage = "the total upstream retry deadline was exhausted"
			return attemptResult{
				finished: true,
				finalErr: apiError(http.StatusGatewayTimeout, req.ErrorCode, req.ErrorMessage),
			}
		}
		if isClientContextCancellation(parentCtx) {
			markClientCancellation(req)
		} else {
			markUpstreamCancellation(req)
		}
		if req.CancellationOrigin == domain.CancellationProvider {
			req.ErrorCode = "upstream_cancelled"
			req.ErrorMessage = "the upstream cancelled the request before completion"
		} else {
			req.ErrorCode = "client_disconnected"
			req.ErrorMessage = "request context ended before the upstream call completed"
		}
		return attemptResult{
			finished: true,
			finalErr: apiError(http.StatusGatewayTimeout, req.ErrorCode, req.ErrorMessage),
		}
	}

	if outcome.Status == ResultPolicyRejected {
		// This 200 is an explicit request-policy refusal. Do not parse its
		// greeting as a model result or cool down an otherwise healthy account.
		_ = upResp.Body.Close()
		req.Attempts[attemptIndex].ErrorMsg = upstreamcompat.ProbeBlockedMessage
		s.recordOutcome(parentCtx, req, cand, outcome)
		logUpstreamFailure(parentCtx, req, cand, upstreamURL, status, latencyMs, nil,
			upstreamcompat.ProbeBlockedCode+": "+upstreamcompat.ProbeBlockedMessage, upstreamContentType, upstreamRequestSummary)
		return attemptResult{decision: DecisionRetry, finalErr: apiError(http.StatusBadGateway, upstreamcompat.ProbeBlockedCode, upstreamcompat.ProbeBlockedMessage)}
	}

	// Pre-read error body once (consumed by DecisionRetry/GiveUp branches below)
	// and emit a single structured error log. Health for non-success outcomes
	// is notified here; the 2xx/Accept outcome is notified AFTER relay, once we
	// know whether the response actually committed.
	var errBody string
	if outcome.Status != ResultSuccess {
		if callErr == nil && upResp != nil {
			if domain.UsesReportedTokenBilling(req.CapabilityType) && upResp.Body != nil {
				raw, _ := io.ReadAll(io.LimitReader(upResp.Body, syncBodyLimit(req)))
				observeReportedUsage(req, raw, "json")
				observeProviderStreamFrame(req, raw, "")
				errBody = truncateValidUTF8(string(raw), 4096)
			} else {
				errBody = snippetBody(upResp)
			}
		}
		logUpstreamFailure(parentCtx, req, cand, upstreamURL, status, latencyMs, callErr, errBody, upstreamContentType, upstreamRequestSummary)
		outcome = ClassifyResponse(status, upstreamHeaders(upResp), errBody, callErr)
		if errBody != "" {
			req.Attempts[attemptIndex].ErrorMsg = RedactInternalErrorDetail(errBody)
		}
		req.Attempts[attemptIndex].Outcome = outcome.Status
		if req.responsesContinuation && outcome.ErrorCode == "previous_response_not_found" {
			s.recordOutcome(parentCtx, req, cand, Outcome{Status: ResultClientError})
			return attemptResult{finished: true, finalErr: missingResponseAnchorError()}
		}
		s.recordOutcome(parentCtx, req, cand, outcome)
	}
	// A provider may signal a request-specific content restriction with
	// 403. It takes precedence over a status-only credential cooldown hint.
	if outcome.contentFiltered() {
		failure := apiError(http.StatusBadRequest, "content_filtered", "模型因内容限制未能完成本次请求。")
		failure.Reason = domain.FailureContentFiltered
		req.FailureReason = failure.Reason
		req.RequestStatus = domain.RequestFailed
		req.HTTPStatus = failure.Status
		req.FailedStep = "execute"
		req.ErrorCode, req.ErrorMessage = failure.Code, failure.Message
		return attemptResult{finished: true, finalErr: failure}
	}
	if req.CapabilityType == domain.CapabilityImage && ambiguousImageTransport(outcome) {
		// A timed-out image request may already be queued and running upstream.
		// Retrying another route can create duplicate billable generations.
		drainAndClose(upResp)
		return finishAmbiguousImageTimeout(req, "image generation timed out while the upstream may still be processing it")
	}

	decision := outcome.Decision(req.SelectedCredential != nil)

	if runtimeTrace != nil && outcome.Status != ResultCapacityExhausted &&
		(runtimeTrace.CredentialEffect == clientruntime.CredentialEffectCooldown || runtimeTrace.CredentialEffect == clientruntime.CredentialEffectRefreshed) &&
		req.SelectedCredential != nil {
		decision = DecisionRetryNewCred
	}
	if outcome.Status == ResultCapacityExhausted {
		alreadyRetried := false
		for _, attempt := range req.Attempts[:attemptIndex] {
			if attempt.CandidateID == cand.Key() && attempt.Outcome == ResultCapacityExhausted {
				alreadyRetried = true
			}
		}
		delay := time.Second
		if outcome.RetryAt > 0 {
			delay = max(0, time.Until(time.UnixMilli(outcome.RetryAt)))
		}
		if !alreadyRetried && delay >= 0 && delay <= 2*time.Second {
			drainAndClose(upResp)
			s.releaseAvailability(req)
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-parentCtx.Done():
			case <-timer.C:
			}
			return attemptResult{decision: DecisionRetrySameCred, finalErr: apiError(http.StatusServiceUnavailable, "upstream_capacity_exhausted", "upstream shared capacity is temporarily exhausted")}
		}
	}
	switch decision {
	case DecisionAccept:
		err := s.relay(dc, req, upResp, transportStartedAt)
		// SSE has protocol terminals. Draining until HTTP EOF here can hold
		// the slot (and block failover) until the provider's idle timeout.
		if upResp.Body != nil && domain.UsesReportedTokenBilling(req.CapabilityType) &&
			(req.IsStream || strings.Contains(strings.ToLower(upResp.Headers.Get("Content-Type")), "text/event-stream")) {
			_ = upResp.Body.Close()
			upResp.Body = nil
		}
		if err != nil && errors.Is(context.Cause(parentCtx), ErrRetryDeadlineExceeded) {
			s.releaseAvailability(req)
			markAttemptFailed(req, "total upstream retry deadline exceeded")
			if req.ResponseCommitted {
				return attemptResult{finished: true, finalErr: nil}
			}
			req.RequestStatus = domain.RequestFailed
			req.ErrorCode = "retry_deadline_exhausted"
			req.ErrorMessage = "the total upstream retry deadline was exhausted"
			return attemptResult{finished: true, finalErr: apiError(http.StatusGatewayTimeout, req.ErrorCode, req.ErrorMessage)}
		}
		var pre *precommitError
		switch {
		case req.ErrorCode == "completion_storage_unavailable":
			s.recordOutcome(parentCtx, req, cand, Outcome{Status: ResultRejected})
			return attemptResult{finished: true, finalErr: err}
		case req.streamQuota != nil && req.CancellationOrigin != domain.CancellationClient:
			// The transport itself succeeded. Keep its real HTTP status in
			// the attempt log while using the same admission policy as a 429.
			markAttemptFailed(req, "upstream quota exhausted")
			s.recordOutcome(parentCtx, req, cand, *req.streamQuota)
			if req.ResponseCommitted {
				return attemptResult{finished: true}
			}
			return s.retryFailedTarget(req, cand, *req.streamQuota, "upstream quota exhausted")
		case err == nil:
			// Downstream write failures are terminal for this request but are
			// not upstream successes; do not reward the route or persist sticky.
			if (req.RequestStatus == domain.RequestFailed || req.RequestStatus == domain.RequestCancelled) &&
				(req.ErrorCode == "stream_write_error" || req.ErrorCode == "client_disconnected") {
				s.releaseAvailability(req)
				return attemptResult{finished: true, finalErr: nil}
			}
			if req.RequestStatus != domain.RequestSuccess {
				if req.ProviderTerminalState == domain.ProviderTerminalFailed {
					markAttemptFailed(req, req.BillingReason)
					s.recordOutcome(parentCtx, req, cand, Outcome{Status: ResultServerError, HTTPStatus: http.StatusOK})
				} else {
					s.releaseAvailability(req)
				}
				return attemptResult{finished: true, finalErr: nil}
			}
			// Upstream succeeded AND the response committed cleanly.
			s.recordOutcome(parentCtx, req, cand, outcome)
			s.writeSticky(parentCtx, req, cand)
			return attemptResult{finished: true, finalErr: nil}

		case errors.As(err, &pre):
			// 2xx headers but no usable response. Count it against the breaker;
			// non-image requests can fail over because nothing was committed.
			drainAndClose(upResp)
			markAttemptFailed(req, pre.message)
			if req.responsesContinuation && req.UpstreamErrorCode == "previous_response_not_found" {
				s.recordOutcome(parentCtx, req, cand, Outcome{Status: ResultClientError})
				return attemptResult{finished: true, finalErr: missingResponseAnchorError()}
			}
			v := Outcome{Status: ResultServerError, HTTPStatus: pre.httpStatus}
			if pre.local {
				v.Status = ResultRejected
			} else if cause := dc.cause(); cause != nil {
				v = ClassifyOutcome(pre.httpStatus, cause)
			} else if payloadIsError(req.UpstreamResponseBody) {
				classified := ClassifyResponse(pre.httpStatus, upstreamHeaders(upResp), string(req.UpstreamResponseBody), nil)
				if classified.Status != ResultSuccess {
					v = classified
				}
			}
			s.recordOutcome(parentCtx, req, cand, v)
			logUpstreamFailure(parentCtx, req, cand, upstreamURL, pre.httpStatus, latencyMs, pre.cause, pre.message, upstreamContentType, upstreamRequestSummary)
			if req.ResponseCommitted {
				req.RequestStatus = domain.RequestFailed
				req.ErrorCode, req.ErrorMessage = "upstream_error", pre.message
				return attemptResult{finished: true, finalErr: apiError(http.StatusBadGateway, req.ErrorCode, req.ErrorMessage)}
			}
			if errors.Is(pre, errNoGeminiImageBytes) {
				req.RequestStatus, req.HTTPStatus, req.FailedStep = domain.RequestFailed, http.StatusBadGateway, "execute"
				req.ErrorCode, req.ErrorMessage = "image_output_unavailable", errNoGeminiImageBytes.Error()
				return attemptResult{finished: true, finalErr: apiError(req.HTTPStatus, req.ErrorCode, req.ErrorMessage)}
			}
			if req.CapabilityType == domain.CapabilityImage && !payloadIsError(req.UpstreamResponseBody) {
				return finishAmbiguousImageTimeout(req, "image generation timed out while the upstream may still be processing it")
			}
			exhaustPhysicalTarget(req, cand)
			if req.ErrorCode == "upstream_empty_response" {
				return attemptResult{decision: DecisionRetry, finalErr: apiError(http.StatusBadGateway, req.ErrorCode, req.ErrorMessage)}
			}
			return attemptResult{
				decision: DecisionRetry,
				finalErr: apiError(http.StatusBadGateway, "upstream_error", pre.message),
			}

		default:
			// postcommitError — the stream broke after 200 OK was committed.
			// Client delivery failures are terminal but are not provider failures.
			markAttemptFailed(req, err.Error())
			if req.ClientDeliveryState != domain.ClientDeliveryDisconnected &&
				req.ClientDeliveryState != domain.ClientDeliveryWriteFailed {
				v := Outcome{Status: ResultServerError, HTTPStatus: http.StatusOK}
				if cause := dc.cause(); cause != nil {
					v = ClassifyOutcome(http.StatusOK, cause)
				}
				s.recordOutcome(parentCtx, req, cand, v)
			}
			return attemptResult{finished: true, finalErr: nil}
		}

	case DecisionRetryNewCred:
		drainAndClose(upResp)
		if s.Availability != nil {
			if runtimeTrace != nil && runtimeTrace.CredentialEffect == clientruntime.CredentialEffectRefreshed {
				req.AvailabilityResult = routing.AvailabilityOutcome{}
			} else if req.SelectedCredential != nil {
				key := credentialUseKey(cand, req.SelectedCredential.ID)
				if outcome.Status == ResultUnauthorized {
					key = req.SelectedCredential.ID
				}
				req.UsedCredentials[key] = true
			}
			delete(req.PreparedCredentials, cand.Key())
		}

		return attemptResult{decision: DecisionRetryNewCred, finalErr: apiError(http.StatusBadGateway, "upstream_error", "credential rejected")}

	case DecisionRetry:
		drainAndClose(upResp)
		return s.retryFailedTarget(req, cand, outcome, errBody)

	case DecisionGiveUp:
		drainAndClose(upResp)
		req.RequestStatus = domain.RequestFailed
		req.HTTPStatus = upstreamStatusToGateway(status)
		req.ErrorCode = "upstream_http_error"
		req.ErrorMessage = truncateValidUTF8(errBody, 1024)
		req.FailedStep = "execute"
		req.InternalErrorDetail = RedactInternalErrorDetail(errBody)
		if status == http.StatusBadRequest {
			// ClassifyResponse can fall back to error.type or error.status;
			// public parameter hints require a literal JSON error.code string.
			var envelope struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(errBody), &envelope) == nil {
				if msg := domain.PublicParameterMessage(envelope.Error.Code); msg != "" {
					req.ErrorCode, req.ErrorMessage = envelope.Error.Code, msg
					return attemptResult{finished: true, finalErr: apiError(status, req.ErrorCode, msg)}
				}
			}
		}
		return attemptResult{
			finished: true,
			finalErr: apiError(upstreamStatusToGateway(status), "upstream_error",
				fmt.Sprintf("upstream returned %d", status)),
		}

	default:
		drainAndClose(upResp)
		return attemptResult{decision: DecisionRetry}
	}
}

func (s *ExecuteStep) retryFailedTarget(req *Request, cand *domain.RouteCandidate, outcome Outcome, errBody string) attemptResult {
	if s.Availability != nil && cand.IsPoolRoute() && req.SelectedCredential != nil && outcome.Status != ResultNetwork {
		key := credentialUseKey(cand, req.SelectedCredential.ID)
		if outcome.Status == ResultUnauthorized {
			key = req.SelectedCredential.ID
		}
		req.UsedCredentials[key] = true
		delete(req.PreparedCredentials, cand.Key())
		return attemptResult{decision: DecisionRetryNewCred, finalErr: apiError(502, "upstream_error", "upstream credential failed")}
	}

	return attemptResult{
		decision: DecisionRetry,
		finalErr: apiError(upstreamStatusToGateway(outcome.HTTPStatus), "upstream_error",
			fmt.Sprintf("upstream returned %d: %s", outcome.HTTPStatus, truncateValidUTF8(errBody, 512))),
	}
}

func finishAmbiguousImageTimeout(req *Request, message string) attemptResult {
	req.RequestStatus = domain.RequestFailed
	req.HTTPStatus = http.StatusGatewayTimeout
	req.ErrorCode = "upstream_timeout"
	req.ErrorMessage = message
	req.FailedStep = "execute"
	return attemptResult{
		finished: true,
		finalErr: apiError(http.StatusGatewayTimeout, req.ErrorCode, message),
	}
}

// isPrecommitError reports whether err is a *precommitError.
func isPrecommitError(err error) bool {
	var pre *precommitError
	return errors.As(err, &pre)
}

// markAttemptFailed flips the most recent AttemptRecord to a failure outcome so
// X-Route-Trace and logs reflect what actually happened (the record is written
// optimistically right after 2xx headers, before the relay result is known).
func markAttemptFailed(req *Request, msg string) {
	if n := len(req.Attempts); n > 0 {
		if req.ClientDeliveryState == domain.ClientDeliveryDisconnected || req.ClientDeliveryState == domain.ClientDeliveryWriteFailed {
			req.Attempts[n-1].Outcome = ResultCanceled
		} else {
			req.Attempts[n-1].Outcome = ResultServerError
		}
		req.Attempts[n-1].ErrorMsg = msg
	}
}

func upstreamHeaders(r *UpstreamResponse) http.Header {
	if r == nil {
		return nil
	}
	return r.Headers
}

// Only failures known to occur before HTTP transmission permit image replay.
func ambiguousImageTransport(out Outcome) bool {
	if out.Status == ResultTimeout {
		return true
	}
	if out.Status != ResultNetwork {
		return false
	}
	var dns *net.DNSError
	if errors.As(out.Err, &dns) {
		return false
	}
	var op *net.OpError
	if errors.As(out.Err, &op) && op.Op == "dial" {
		return false
	}
	return true
}
