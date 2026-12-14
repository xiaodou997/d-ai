package application

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

var _ ports.AssistantSharing = (*AssistantService)(nil)

// Workflow replay has its own authorization: tenant consent and submitted
// snapshots are not ownership of the source official/private assistant.
func sharingMutation[T any](s *AssistantService, ctx context.Context, actor domain.Actor, operation string, m ports.Mutation, payload any, requireRevision bool,
	replay func(ports.AssistantTx, T) error, apply func(ports.AssistantTx) (T, string, error)) (T, error) {
	var out T
	key, err := PrepareMutation(actor, operation, m, payload, requireRevision)
	if err != nil {
		return out, err
	}
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		stored, err := tx.LockMutation(ctx, key)
		if err != nil {
			return err
		}
		if stored != nil {
			if err := CheckReplay(key, stored.Identity); err != nil {
				return err
			}
			if err := json.Unmarshal(stored.Result, &out); err != nil {
				return err
			}
			return replay(tx, out)
		}
		var resourceID string
		out, resourceID, err = apply(tx)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		return tx.RecordMutation(ctx, actor, ports.StoredMutation{Identity: key, ResourceID: resourceID, Result: raw})
	})
	return out, err
}

func distributionView(ctx context.Context, tx ports.AssistantTx, r ports.AssistantRecord) (ports.AssistantDistribution, error) {
	ids, err := tx.DistributionTenants(ctx, r.Assistant.ID)
	return ports.AssistantDistribution{AssistantID: r.Assistant.ID, Revision: r.Assistant.Revision, DistributionInput: ports.DistributionInput{Audience: r.Assistant.Audience, TenantIDs: ids}}, err
}
func (s *AssistantService) Distribution(ctx context.Context, actor domain.Actor, id string) (ports.AssistantDistribution, error) {
	var out ports.AssistantDistribution
	if !actor.IsPlatform() {
		return out, aierrors.ErrForbidden
	}
	err := s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		r, err := ownedAssistant(ctx, tx, actor, id, false)
		if err != nil {
			return err
		}
		out, err = distributionView(ctx, tx, r)
		return err
	})
	return out, err
}
func (s *AssistantService) SetDistribution(ctx context.Context, actor domain.Actor, id string, input ports.DistributionInput, m ports.Mutation) (ports.AssistantDistribution, error) {
	if !actor.IsPlatform() {
		return ports.AssistantDistribution{}, aierrors.ErrForbidden
	}
	if input.Audience != domain.AudienceAllTenants && input.Audience != domain.AudienceSelectedTenants {
		return ports.AssistantDistribution{}, aierrors.NewValidationError("audience", "unsupported distribution")
	}
	if len(input.TenantIDs) > 1000 || (input.Audience == domain.AudienceAllTenants && len(input.TenantIDs) > 0) {
		return ports.AssistantDistribution{}, aierrors.NewValidationError("tenant_ids", "invalid tenant selection")
	}
	ids := make([]string, 0, len(input.TenantIDs))
	seen := map[string]bool{}
	for _, tenantID := range input.TenantIDs {
		if tenantID == "" || len(tenantID) > 128 || strings.TrimSpace(tenantID) != tenantID || seen[tenantID] {
			return ports.AssistantDistribution{}, aierrors.NewValidationError("tenant_ids", "invalid or duplicate tenant")
		}
		seen[tenantID] = true
		ids = append(ids, tenantID)
	}
	sort.Strings(ids)
	input.TenantIDs = ids
	return sharingMutation(s, ctx, actor, "assistant:"+id+":distribution", m, input, true,
		func(tx ports.AssistantTx, _ ports.AssistantDistribution) error {
			_, err := ownedAssistant(ctx, tx, actor, id, false)
			return err
		},
		func(tx ports.AssistantTx) (ports.AssistantDistribution, string, error) {
			r, err := ownedAssistant(ctx, tx, actor, id, true)
			if err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			if err := CheckRevision(m.ExpectedRevision, r.Assistant.Revision); err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			if err := tx.ReplaceDistribution(ctx, id, input); err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			r.Assistant.Audience = input.Audience
			r.Assistant.Revision++
			r.UpdatedBy = actor.UserID
			if err := tx.Update(ctx, r); err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			out, err := distributionView(ctx, tx, r)
			return out, id, err
		})
}

func officialAccess(s ports.OfficialSetting, granted bool) domain.OfficialAccess {
	return domain.OfficialAccess{AssistantID: s.AssistantID, TenantID: s.TenantID, Granted: granted, Enabled: s.Enabled, AcceptedVersionID: s.AcceptedVersionID}
}
func officialRecord(ctx context.Context, tx ports.AssistantTx, actor domain.Actor, id string, lock bool) (ports.OfficialRecord, error) {
	var out ports.OfficialRecord
	if !actor.Valid() || actor.Role != domain.RoleTenant {
		return out, aierrors.ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return out, aierrors.ErrNotFound
	}
	r, err := tx.Get(ctx, id, lock)
	if err != nil {
		return out, err
	}
	if r.Assistant.Owner.Scope != identity.ScopePlatform || r.Assistant.CurrentVersionID == "" {
		return out, aierrors.ErrNotFound
	}
	setting, granted, err := tx.OfficialAccess(ctx, r.Assistant.ID, actor.TenantID)
	if err != nil {
		return out, err
	}
	if r.Assistant.Audience != domain.AudienceAllTenants && !(r.Assistant.Audience == domain.AudienceSelectedTenants && granted) {
		return out, aierrors.ErrNotFound
	}
	out = ports.OfficialRecord{Record: r, Setting: setting, Granted: granted}
	if setting.AcceptedVersionID != "" {
		out.Accepted, _, err = tx.Version(ctx, r.Assistant.ID, setting.AcceptedVersionID)
	}
	return out, err
}
func officialView(actor domain.Actor, r ports.OfficialRecord) ports.OfficialAssistant {
	a := r.Record.Assistant
	return ports.OfficialAssistant{ID: a.ID, Name: r.Record.Published.Name, Description: r.Record.Published.Description, State: a.State, LatestVersionID: a.CurrentVersionID,
		LatestVersionRevoked: r.Record.Version.RevokedAt != nil, AcceptedVersionID: r.Setting.AcceptedVersionID, AcceptedVersionRevoked: r.Accepted.RevokedAt != nil, Enabled: r.Setting.Enabled, Revision: r.Setting.Revision,
		UpdateAvailable: r.Setting.AcceptedVersionID != "" && r.Setting.AcceptedVersionID != a.CurrentVersionID && r.Record.Version.RevokedAt == nil && a.State == domain.StateActive,
		Usable:          AuthorizeAssistantUse(actor, a, r.Accepted, officialAccess(r.Setting, r.Granted)) == nil}
}
func (s *AssistantService) OfficialAssistants(ctx context.Context, actor domain.Actor, request ports.PageRequest) (ports.Page[ports.OfficialAssistant], error) {
	out := ports.Page[ports.OfficialAssistant]{Items: []ports.OfficialAssistant{}}
	if !actor.Valid() || actor.Role != domain.RoleTenant {
		return out, aierrors.ErrForbidden
	}
	scope, limit, position, err := assistantPage(actor, "assistants:official", request)
	if err != nil {
		return out, err
	}
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		items, err := tx.ListOfficial(ctx, actor.TenantID, position, limit+1)
		if err != nil {
			return err
		}
		if len(items) > limit {
			last := items[limit-1]
			out.NextCursor, err = EncodeCursor(scope, PagePosition{CreatedAt: last.Record.CreatedAt, ID: last.Record.Assistant.ID})
			if err != nil {
				return err
			}
			items = items[:limit]
		}
		for _, item := range items {
			out.Items = append(out.Items, officialView(actor, item))
		}
		return nil
	})
	return out, err
}
func (s *AssistantService) SetOfficialSettings(ctx context.Context, actor domain.Actor, id string, input ports.OfficialSettingsInput, m ports.Mutation) (ports.OfficialAssistant, error) {
	if !actor.Valid() || actor.Role != domain.RoleTenant {
		return ports.OfficialAssistant{}, aierrors.ErrForbidden
	}
	if input.AcceptedVersionID != "" {
		parsed, err := uuid.Parse(input.AcceptedVersionID)
		if err != nil {
			return ports.OfficialAssistant{}, aierrors.ErrNotFound
		}
		input.AcceptedVersionID = parsed.String()
	}
	return sharingMutation(s, ctx, actor, "assistant:"+id+":tenant-settings", m, input, false,
		func(tx ports.AssistantTx, _ ports.OfficialAssistant) error {
			_, err := officialRecord(ctx, tx, actor, id, false)
			return err
		},
		func(tx ports.AssistantTx) (ports.OfficialAssistant, string, error) {
			r, err := officialRecord(ctx, tx, actor, id, true)
			if err != nil {
				return ports.OfficialAssistant{}, "", err
			}
			if m.ExpectedRevision != r.Setting.Revision {
				return ports.OfficialAssistant{}, "", aierrors.ErrConflict
			}
			if input.Enabled && (input.AcceptedVersionID == "" || r.Record.Assistant.State != domain.StateActive) {
				return ports.OfficialAssistant{}, "", aierrors.ErrConflict
			}
			if input.AcceptedVersionID != "" {
				v, _, err := tx.Version(ctx, r.Record.Assistant.ID, input.AcceptedVersionID)
				if err != nil {
					return ports.OfficialAssistant{}, "", err
				}
				if v.RevokedAt != nil {
					return ports.OfficialAssistant{}, "", aierrors.ErrConflict
				}
				r.Accepted = v
				r.Setting.AcceptedVersionID = v.ID
			}
			r.Setting.Enabled = input.Enabled
			r.Setting.Revision++
			if err := tx.SaveOfficialSetting(ctx, r.Setting); err != nil {
				return ports.OfficialAssistant{}, "", err
			}
			return officialView(actor, r), id, nil
		})
}
func (s *AssistantService) RevokeVersion(ctx context.Context, actor domain.Actor, id, versionID string, m ports.Mutation) (ports.AssistantDistribution, error) {
	if !actor.IsPlatform() {
		return ports.AssistantDistribution{}, aierrors.ErrForbidden
	}
	if _, err := uuid.Parse(versionID); err != nil {
		return ports.AssistantDistribution{}, aierrors.ErrNotFound
	}
	return sharingMutation(s, ctx, actor, "assistant:"+id+":revoke:"+versionID, m, struct{}{}, true,
		func(tx ports.AssistantTx, _ ports.AssistantDistribution) error {
			_, err := ownedAssistant(ctx, tx, actor, id, false)
			return err
		},
		func(tx ports.AssistantTx) (ports.AssistantDistribution, string, error) {
			r, err := ownedAssistant(ctx, tx, actor, id, true)
			if err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			if err := CheckRevision(m.ExpectedRevision, r.Assistant.Revision); err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			if _, _, err := tx.Version(ctx, id, versionID); err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			if err := tx.RevokeVersion(ctx, id, versionID); err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			r.Assistant.Revision++
			r.UpdatedBy = actor.UserID
			if err := tx.Update(ctx, r); err != nil {
				return ports.AssistantDistribution{}, "", err
			}
			out, err := distributionView(ctx, tx, r)
			return out, id, err
		})
}

func (s *AssistantService) Catalog(ctx context.Context, actor domain.Actor, request ports.PageRequest) (ports.Page[ports.CatalogAssistant], error) {
	out := ports.Page[ports.CatalogAssistant]{Items: []ports.CatalogAssistant{}}
	if !actor.Valid() || actor.IsPlatform() {
		return out, aierrors.ErrForbidden
	}
	scope, limit, position, err := assistantPage(actor, "assistants:available", request)
	if err != nil {
		return out, err
	}
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		items, err := tx.ListCatalog(ctx, actor, position, limit+1)
		if err != nil {
			return err
		}
		if len(items) > limit {
			last := items[limit-1]
			out.NextCursor, err = EncodeCursor(scope, PagePosition{CreatedAt: last.CreatedAt, ID: last.Assistant.ID})
			if err != nil {
				return err
			}
			items = items[:limit]
		}
		for _, r := range items {
			if err := AuthorizeAssistantUse(actor, r.Assistant, r.Version, r.Access); err != nil {
				return err
			}
			out.Items = append(out.Items, ports.CatalogAssistant{ID: r.Assistant.ID, Name: r.Definition.Name, Description: r.Definition.Description, Source: string(r.Assistant.Owner.Scope), VersionID: r.Version.ID, VersionNumber: r.Version.Number,
				Inputs: r.Definition.Inputs, ExampleInput: r.Definition.ExampleInput, OutputMode: r.Definition.OutputMode, CanCopy: r.Assistant.Owner.OwnedBy(actor) || r.Assistant.AllowCopy})
		}
		return nil
	})
	return out, err
}
