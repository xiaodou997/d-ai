package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"xiaodou/dai/internal/ai/accesscheck"
	"xiaodou/dai/internal/ai/domain"
	billingpg "xiaodou/dai/internal/billing/pg"
)

func (s *RouteInspector) Account(ctx context.Context, tenant, user string) (accesscheck.Account, error) {
	var account accesscheck.Account
	err := s.pool.QueryRow(ctx, `SELECT t.status,u.status,u.credential_state FROM iam_accounts u
 JOIN iam_tenants t ON t.tenant_id=u.tenant_id
 WHERE u.tenant_id=$1 AND u.user_id=$2 AND u.user_type=4 AND u.status<>'deleted'`, tenant, user).Scan(&account.TenantStatus, &account.UserStatus, &account.CredentialState)
	if errors.Is(err, pgx.ErrNoRows) {
		return account, domain.ErrNotFound
	}
	return account, err
}
func (s *RouteInspector) BillingOpen(ctx context.Context) (bool, error) {
	var open bool
	err := s.pool.QueryRow(ctx, billingpg.SettlementAdmissionSQL).Scan(&open)
	return open, err
}

// The group IDs come from ResolveAccessibleGroups, never from the operator.
// Mirror the workspace model catalog's per-group protocol order.
func (s *RouteInspector) Models(ctx context.Context, ids []string, kind domain.CapabilityType) (map[string]map[string]domain.UpstreamProtocol, error) {
	rows, err := s.groupModelRoutes(ctx, nil, kind, ids)
	if err != nil {
		return nil, err
	}
	type key struct{ group, code string }
	grouped := map[key][]routeRow{}
	for _, row := range rows {
		if row.GroupID == nil {
			continue
		}
		k := key{*row.GroupID, row.ModelCode}
		grouped[k] = append(grouped[k], row)
	}
	out := map[string]map[string]domain.UpstreamProtocol{}
	for k, options := range grouped {
		var protocol domain.UpstreamProtocol
		if kind == domain.CapabilityChat {
			if choices := workspaceChatProtocols(options); len(choices) > 0 {
				protocol = choices[0]
			}
		} else {
			for _, row := range options {
				if _, _, ok := chooseProviderProtocol(kind, domain.ProtocolOpenAIImages, candidateSupportedProtocols(row), true, false); ok {
					protocol = domain.ProtocolOpenAIImages
					break
				}
			}
		}
		if protocol != "" {
			if out[k.group] == nil {
				out[k.group] = map[string]domain.UpstreamProtocol{}
			}
			out[k.group][k.code] = protocol
		}
	}
	return out, nil
}
