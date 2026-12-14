package console

import (
	"context"
	"net/http"

	"go.uber.org/zap"

	coreidentity "xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/gateway"
	"xiaodou/dai/internal/ai/httpx"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	workspacedomain "xiaodou/dai/internal/ai/workspace/domain"
)

// bannedMessage checks tenantID (always) and userID (when non-empty)
// against bc, tenant first. Returns the message/code to surface and true
// when either is banned. No-op (returns false) when bc is nil.
func bannedMessage(ctx context.Context, bc BanChecker, tenantID, userID string) (msg, code string, status int, blocked bool, err error) {
	if bc == nil {
		return "", "", 0, false, nil
	}
	if tenantID != "" {
		banned, err := bc.IsTenantBanned(ctx, tenantID)
		if err != nil {
			return "Unable to verify account status.", "service_unavailable", http.StatusServiceUnavailable, true, err
		}
		if banned {
			return "Tenant is disabled.", "tenant_banned", http.StatusForbidden, true, nil
		}
	}
	if userID != "" {
		banned, err := bc.IsBanned(ctx, userID)
		if err != nil {
			return "Unable to verify account status.", "service_unavailable", http.StatusServiceUnavailable, true, err
		}
		if banned {
			return "Account banned.", "account_banned", http.StatusForbidden, true, nil
		}
	}
	return "", "", 0, false, nil
}

func (s *Console) consoleRuntimeSubject(w http.ResponseWriter, r *http.Request) (*coreidentity.Subject, bool) {
	if s.tokenVerifier == nil {
		gateway.WriteRuntimeErrorByProtocol(w, domain.ProtocolOpenAIChat, http.StatusUnauthorized,
			"Authentication is not configured.", "invalid_token")
		return nil, false
	}

	token := bearerToken(r.Header.Get("Authorization"))
	if token == "" {
		gateway.WriteRuntimeErrorByProtocol(w, domain.ProtocolOpenAIChat, http.StatusUnauthorized,
			"Missing token.", "missing_token")
		return nil, false
	}

	claims, err := s.tokenVerifier.ParseToken(r.Context(), token)
	if err != nil || claims == nil || claims.PrincipalType != "user" || claims.TokenUse != "access" || claims.SessionID == "" {
		s.logger.Warn("runtime token validation failed",
			consoleRequestLogFields(r, zap.Error(err))...,
		)
		gateway.WriteRuntimeErrorByProtocol(w, domain.ProtocolOpenAIChat, http.StatusUnauthorized,
			"Invalid token.", "invalid_token")
		return nil, false
	}

	if msg, code, status, blocked, err := bannedMessage(r.Context(), s.banChecker, claims.TenantID, claims.UserID); blocked {
		if err != nil {
			s.logger.Warn("runtime ban check failed",
				consoleRequestLogFields(r,
					zap.Error(err),
					zap.String("tenant_id", claims.TenantID),
					zap.String("user_id", claims.UserID),
				)...,
			)
		}
		gateway.WriteRuntimeErrorByProtocol(w, domain.ProtocolOpenAIChat, status, msg, code)
		return nil, false
	}

	role := roleForUserType(claims.UserType)
	scope := coreidentity.ScopeTenant
	if role == apiRoleUser {
		scope = coreidentity.ScopeUser
	}
	actor := workspacedomain.Actor{
		UserID: claims.UserID, TenantID: claims.TenantID, Role: workspacedomain.Role(claims.UserType),
		Delegated: claims.TenantOperations || claims.OperatorID != "" || claims.OperatorUserType != 0,
	}
	owner, err := workspaceapp.CreationOwner(actor, workspacedomain.KindThread, scope)
	if err != nil {
		gateway.WriteRuntimeErrorByProtocol(w, domain.ProtocolOpenAIChat, http.StatusForbidden,
			"Web runtime requires the content owner's tenant or user account.", "forbidden")
		return nil, false
	}

	httpx.SetIdentity(r.Context(), owner.TenantID, owner.UserID, string(role))
	return &coreidentity.Subject{
		AuthMethod:           coreidentity.AuthMethodJWT,
		RequestSource:        coreidentity.RequestSourceWebChat,
		Scope:                owner.Scope,
		TenantID:             owner.TenantID,
		UserID:               owner.UserID,
		JWTAuthUserID:        claims.UserID,
		JWTAuthUserType:      claims.UserType,
		JWTSessionID:         claims.SessionID,
		JWTCredentialVersion: claims.CredentialVersion,
	}, true
}
