package domain

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type RecordScope struct {
	TenantID string
	UserID   string
	Admin    bool
	EndUser  bool
}
type RecordQuery struct {
	RecordScope
	RequestID         string
	TenantName        string
	UserName          string
	Group             string
	APIKeyName        string
	ErrorCode         string
	ErrorStage        string
	UpstreamAttempt   string
	UpstreamAccountID string
	SettlementFilter  string
	ByRefundTime      bool
	Kind              string
	Model             string
	Source            string
	From              *time.Time
	To                *time.Time
	Cursor            string
	Limit             int
}
type RecordError struct {
	Origin  string               `json:"origin"`
	Stage   string               `json:"stage"`
	Code    string               `json:"code"`
	Message string               `json:"message"`
	Reason  RequestFailureReason `json:"reason,omitempty"`
}

type RequestFailureReason string

const (
	FailureTenantBalance       RequestFailureReason = "tenant_balance"
	FailureUserBalance         RequestFailureReason = "user_balance"
	FailureUserDebt            RequestFailureReason = "user_debt"
	FailureContentFiltered     RequestFailureReason = "content_filtered"
	FailureUpstreamRateLimited RequestFailureReason = "upstream_rate_limited"
	FailureUpstreamUnavailable RequestFailureReason = "upstream_unavailable"
)

func BalanceFailureReason(code string) RequestFailureReason {
	switch reason := RequestFailureReason(code); reason {
	case FailureTenantBalance, FailureUserBalance, FailureUserDebt:
		return reason
	default:
		return ""
	}
}

func (e *RecordError) SetPublicMessage() {
	e.Message = "请求未完成，请根据错误分类排查"
	if e.Code == "insufficient_balance" && e.Stage == "balance_gate" {
		switch e.Reason {
		case FailureTenantBalance:
			e.Message = "租户余额不足，请联系租户管理员。"
			return
		case FailureUserBalance:
			e.Message = "账户余额不足，请充值后重试。"
			return
		case FailureUserDebt:
			e.Message = "账户有待结清费用，请充值结清后重试。"
			return
		}
		e.Message = "余额不足，请检查账号或联系租户管理员。"
	}
	if e.Stage == "execute" {
		switch e.Reason {
		case FailureContentFiltered:
			e.Message = "模型因内容限制未能完成本次请求。"
			return
		case FailureUpstreamRateLimited:
			e.Message = "上游请求受限，请稍后重试。"
			return
		case FailureUpstreamUnavailable:
			e.Message = "上游暂时无法完成请求，请稍后重试。"
			return
		}
	}
	e.Reason = ""
	if e.Code == "rate_limited" || e.Code == "upstream_rate_limited" {
		e.Message = "上游请求受限，请稍后重试。"
	} else if e.Origin == "upstream" {
		e.Message = "上游暂时无法完成请求，请稍后重试。"
	}
}

type RecordTokens struct {
	Total      *int64 `json:"total"`
	Protocol   string `json:"protocol,omitempty"`
	Input      *int64 `json:"input"`
	Output     *int64 `json:"output"`
	CacheRead  *int64 `json:"cache_read"`
	CacheWrite *int64 `json:"cache_write"`
	Reasoning  *int64 `json:"reasoning"`
}
type RecordCharge struct {
	RefundReason     string     `json:"refund_reason,omitempty"`
	RefundOperator   string     `json:"refund_operator,omitempty"`
	ProcessingDetail string     `json:"processing_detail,omitempty"`
	State            string     `json:"state"`
	Reason           string     `json:"reason"`
	Source           string     `json:"source"`
	TenantDue        *int64     `json:"tenant_due_micro,omitempty"`
	TenantCharged    *int64     `json:"tenant_charged_micro,omitempty"`
	UserDue          int64      `json:"user_due_micro"`
	UserCharged      int64      `json:"user_charged_micro"`
	APIKeyUsed       int64      `json:"api_key_used_micro"`
	SubscriptionUsed int64      `json:"subscription_used_micro"`
	ReferenceCost    *int64     `json:"reference_cost_micro,omitempty"`
	RefundedAt       *time.Time `json:"refunded_at,omitempty"`
	PostedAt         *time.Time `json:"posted_at,omitempty"`
}

// RecordProfile contains display facts safe for the scoped caller.
type RecordProfile struct {
	TenantName          string   `json:"tenant_name,omitempty"`
	UserName            string   `json:"user_name,omitempty"`
	APIKeyID            string   `json:"api_key_id,omitempty"`
	APIKeyName          string   `json:"api_key_name,omitempty"`
	APIKeyLastFour      string   `json:"api_key_last_four,omitempty"`
	KeyOwnerType        string   `json:"key_owner_type,omitempty"`
	AuthMethod          string   `json:"auth_method,omitempty"`
	GroupID             string   `json:"group_id,omitempty"`
	GroupName           string   `json:"group_name_snapshot,omitempty"`
	RequestedModel      string   `json:"requested_model,omitempty"`
	ReasoningEffort     string   `json:"reasoning_effort,omitempty"`
	Resolution          string   `json:"resolution,omitempty"`
	Capability          string   `json:"capability_type,omitempty"`
	GroupMultiplier     *float64 `json:"group_default_user_multiplier_snapshot,omitempty"`
	UserOverride        *float64 `json:"user_multiplier_override_snapshot,omitempty"`
	EffectiveMultiplier *float64 `json:"effective_user_multiplier_snapshot,omitempty"`
}

// Internal routing and diagnostics are omitted entirely for non-admin callers.
type RecordAdminContext struct {
	TraceID            string   `json:"trace_id,omitempty"`
	AccountID          string   `json:"upstream_account_id,omitempty"`
	AccountName        string   `json:"upstream_account_name,omitempty"`
	Provider           string   `json:"provider_code,omitempty"`
	UpstreamModel      string   `json:"upstream_model,omitempty"`
	LogicalModel       string   `json:"resolved_logical_model,omitempty"`
	ResponseModel      string   `json:"public_response_model,omitempty"`
	EndpointID         string   `json:"endpoint_id,omitempty"`
	DispatchRule       string   `json:"matched_dispatch_rule_summary,omitempty"`
	ClientProtocol     string   `json:"client_protocol,omitempty"`
	ProviderFormat     string   `json:"provider_format,omitempty"`
	ProtocolConversion bool     `json:"protocol_conversion_enabled"`
	UserAgent          string   `json:"client_user_agent,omitempty"`
	ProviderTerminal   string   `json:"provider_terminal_state,omitempty"`
	CancellationOrigin string   `json:"cancellation_origin,omitempty"`
	TenantMultiplier   *float64 `json:"tenant_multiplier,omitempty"`
	SetupMs            *int     `json:"request_setup_ms,omitempty"`
	HeaderMs           *int     `json:"final_attempt_header_ms,omitempty"`
	FirstByteMs        *int     `json:"first_response_byte_ms,omitempty"`
	TailMs             *int     `json:"response_tail_ms,omitempty"`
}
type RequestRecord struct {
	Profile              RecordProfile       `json:"profile"`
	AdminContext         *RecordAdminContext `json:"admin_context,omitempty"`
	RequestID            string              `json:"request_id"`
	CreatedAt            time.Time           `json:"created_at"`
	TenantID             string              `json:"tenant_id,omitempty"`
	UserID               string              `json:"user_id,omitempty"`
	Model                string              `json:"model"`
	Source               string              `json:"source"`
	EndReason            string              `json:"end_reason"`
	Delivery             string              `json:"delivery"`
	HTTPStatus           *int                `json:"http_status"`
	UpstreamAttempted    *bool               `json:"upstream_attempted"`
	Stream               bool                `json:"stream"`
	FirstTokenMs         *int                `json:"first_token_ms"`
	TotalMs              *int                `json:"total_ms"`
	MediaUnits           *float64            `json:"media_units,omitempty"`
	MediaUnitType        string              `json:"media_unit_type,omitempty"`
	Tokens               RecordTokens        `json:"tokens"`
	Charge               RecordCharge        `json:"charge"`
	Error                *RecordError        `json:"error,omitempty"`
	IsError              bool                `json:"is_error"`
	ExecutionAvailable   bool                `json:"execution_available"`
	DiagnosticsAvailable bool                `json:"diagnostics_available"`
	InternalDetail       string              `json:"internal_detail,omitempty"`
	Attempts             []json.RawMessage   `json:"attempts,omitempty"`
	Evidence             json.RawMessage     `json:"evidence,omitempty"`
	Pricing              json.RawMessage     `json:"pricing,omitempty"`
}
type RecordPage struct {
	Records    []RequestRecord `json:"records"`
	NextCursor string          `json:"next_cursor,omitempty"`
}
type RecordSummary struct {
	SubscriptionRefunded *int64   `json:"subscription_refunded_micro,omitempty"`
	KeyRefunded          *int64   `json:"key_refunded_micro,omitempty"`
	CacheReadTokens      int64    `json:"cache_read_tokens"`
	CacheWriteTokens     int64    `json:"cache_write_tokens"`
	TotalTokens          int64    `json:"total_tokens"`
	TokenSamples         int64    `json:"token_samples"`
	AvgTotalMs           *float64 `json:"avg_total_ms"`
	AvgFirstTokenMs      *float64 `json:"avg_first_token_ms"`
	TimingSamples        int64    `json:"timing_samples"`
	FirstTokenSamples    int64    `json:"first_token_samples"`
	Requests             int64    `json:"requests"`
	Errors               int64    `json:"errors"`
	Interruptions        int64    `json:"interruptions"`
	InputTokens          int64    `json:"input_tokens"`
	OutputTokens         int64    `json:"output_tokens"`
	TenantCharged        *int64   `json:"tenant_charged_micro,omitempty"`
	UserCharged          int64    `json:"user_charged_micro"`
	TenantRefunded       *int64   `json:"tenant_refunded_micro,omitempty"`
	UserRefunded         int64    `json:"user_refunded_micro"`
}

// UsageOverviewQuery is scoped to the signed-in tenant or customer. Dates
// delimit instants. The time zone affects only the civil-day labels.
type UsageOverviewQuery struct {
	RecordScope
	From, To time.Time
	TimeZone string
	Source   string
}

type UsageBucket struct {
	Key          string     `json:"key"`
	UserName     string     `json:"user_name,omitempty"`
	Requests     int64      `json:"requests"`
	Errors       int64      `json:"errors"`
	TokenSamples int64      `json:"token_samples"`
	InputTokens  int64      `json:"input_tokens"`
	OutputTokens int64      `json:"output_tokens"`
	TotalTokens  int64      `json:"total_tokens"`
	UserCharged  int64      `json:"user_charged_micro"`
	UserRefunded int64      `json:"user_refunded_micro"`
	TenantNet    *int64     `json:"tenant_net_micro,omitempty"`
	AvgTotalMs   *float64   `json:"avg_total_ms"`
	LastActive   *time.Time `json:"last_active,omitempty"`
}

type UsageOverview struct {
	Total   UsageBucket   `json:"total"`
	Days    []UsageBucket `json:"days" doc:"终端用户按指定时区统计的有请求的自然日"`
	Models  []UsageBucket `json:"models" doc:"按净扣款降序的前八个模型"`
	Sources []UsageBucket `json:"sources" doc:"租户按来源汇总的全部调用"`
	Users   []UsageBucket `json:"users" doc:"租户请求量前六名调用主体，空键表示租户自身"`
}

type RequestRecordRepository interface {
	Records(context.Context, RecordQuery) (RecordPage, error)
	Record(context.Context, RecordScope, string) (RequestRecord, error)
	RecordSummary(context.Context, RecordQuery) (RecordSummary, error)
	UsageOverview(context.Context, UsageOverviewQuery) (UsageOverview, error)
	Refund(context.Context, string, string, string) error
}

type DebugSessionInput struct {
	TenantID string `json:"tenant_id"`
	APIKeyID string `json:"api_key_id"`
	Model    string `json:"model"`
	Hours    int    `json:"hours" minimum:"1" maximum:"24" default:"1"`
}
type DebugSession struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expires_at"`
}
type DebugRecordsRepository interface {
	StartDebug(context.Context, DebugSessionInput, string) (DebugSession, error)
	DebugPayload(context.Context, string) (json.RawMessage, error)
}

var ErrInvalidRecordCursor = errors.New("invalid record cursor")
