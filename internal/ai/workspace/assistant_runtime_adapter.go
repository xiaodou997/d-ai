package workspace

import (
	"context"
	"strings"

	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type RuntimeCatalogAdapter struct{ Catalog ChatCatalog }

func (a RuntimeCatalogAdapter) Models(ctx context.Context, actor domain.Actor) ([]ports.RuntimeModel, error) {
	owner := runtimeOwner(actor)
	items, err := a.Catalog.ListChatModels(ctx, owner)
	if err != nil {
		return nil, err
	}
	out := make([]ports.RuntimeModel, 0, len(items))
	for _, m := range items {
		out = append(out, ports.RuntimeModel{GroupID: m.GroupID, ModelCode: m.ModelCode, Protocol: m.DefaultProtocol})
	}
	return out, nil
}
func runtimeOwner(actor domain.Actor) Owner {
	owner := Owner{Scope: identity.ScopeTenant, TenantID: actor.TenantID}
	if actor.Role == domain.RoleCustomer {
		owner.Scope = identity.ScopeUser
		owner.UserID = actor.UserID
	}
	return owner
}
func selectAssistantModel(owner Owner, in *CreateChatSessionInput, template ports.RuntimeTemplate, models []ChatModel) error {
	if !in.Actor.Valid() || runtimeOwner(in.Actor) != owner {
		return aierrors.ErrForbidden
	}
	in.ModelCode = strings.TrimSpace(in.ModelCode)
	in.GroupID = strings.TrimSpace(in.GroupID)
	eligible := []ChatModel{}
	for _, m := range models {
		if (in.GroupID == "" || m.GroupID == in.GroupID) && (in.ModelCode == "" || m.ModelCode == in.ModelCode) {
			eligible = append(eligible, m)
		}
	}
	if len(eligible) == 0 {
		return aierrors.ErrForbidden
	}
	chosen := eligible[0]
	if in.ModelCode == "" {
		for _, m := range eligible {
			if m.ModelCode == template.ModelPreference {
				chosen = m
				break
			}
		}
	}
	in.ModelCode, in.GroupID = chosen.ModelCode, chosen.GroupID
	return nil
}
