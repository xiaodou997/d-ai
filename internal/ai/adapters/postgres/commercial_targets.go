package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	commercial "xiaodou/dai/internal/ai/commercial"
	"xiaodou/dai/internal/ai/domain"
)

func (r *CommercialRepo) ReplaceGroupClientSurfaces(ctx context.Context, scope commercial.TenantGroupScope, entries []commercial.GroupClientSurfaceWrite) error {
	gid, err := akUUID(scope.GroupID)
	if err != nil {
		return domain.NewValidationError("group_id", "invalid group_id")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var lockedID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM ai_groups WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, gid, scope.TenantID).Scan(&lockedID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ai_group_client_surfaces WHERE group_id = $1`, gid); err != nil {
		return err
	}
	for _, entry := range entries {
		if _, err := tx.Exec(ctx, `
			INSERT INTO ai_group_client_surfaces (group_id, surface, bridge_enabled, status)
			VALUES ($1, $2, $3, $4)
		`, gid, entry.Surface, entry.BridgeEnabled, commercialStatusOrDefault(entry.Status)); err != nil {
			return err
		}
	}
	if err := bumpGroupRoutePolicyVersion(ctx, tx, scope.TenantID, gid); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *CommercialRepo) ListGroupClientSurfaces(ctx context.Context, scope commercial.TenantGroupScope) ([]commercial.GroupClientSurface, error) {
	gid, err := akUUID(scope.GroupID)
	if err != nil {
		return nil, domain.NewValidationError("group_id", "invalid group_id")
	}
	rows, err := r.pool.Query(ctx, `
		SELECT s.id::text, s.group_id::text, s.surface, s.bridge_enabled, s.status, s.created_at, s.updated_at
		FROM ai_group_client_surfaces s
		JOIN ai_groups g ON g.id = s.group_id AND g.tenant_id = $2
		WHERE s.group_id = $1
		ORDER BY s.surface ASC
	`, gid, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]commercial.GroupClientSurface, 0)
	for rows.Next() {
		item, scanErr := scanCommercialGroupClientSurfaceRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CommercialRepo) AddGroupTarget(ctx context.Context, scope commercial.TenantGroupScope, in commercial.GroupTargetWrite) (commercial.GroupTarget, error) {
	gid, err := akUUID(scope.GroupID)
	if err != nil {
		return commercial.GroupTarget{}, domain.NewValidationError("group_id", "invalid group_id")
	}
	if in.TargetKind != commercial.TargetKindDirectUpstream && in.TargetKind != commercial.TargetKindOAuthPool {
		return commercial.GroupTarget{}, domain.NewValidationError("target_kind", "unsupported target_kind")
	}
	if strings.TrimSpace(in.TargetID) == "" {
		return commercial.GroupTarget{}, domain.NewValidationError("target_id", "target_id is required")
	}
	tid, err := akUUID(in.TargetID)
	if err != nil {
		return commercial.GroupTarget{}, domain.NewValidationError("target_id", "invalid target_id")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return commercial.GroupTarget{}, err
	}
	defer tx.Rollback(ctx)
	var lockedID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM ai_groups WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, gid, scope.TenantID).Scan(&lockedID); err != nil {
		return commercial.GroupTarget{}, err
	}
	var targetStatus string
	var allowed bool
	if err := tx.QueryRow(ctx, `
		SELECT r.status,
		       r.tenant_access_mode = 'public' OR EXISTS (
		         SELECT 1 FROM ai_upstream_resource_tenant_policies rg
		         WHERE rg.resource_kind = r.resource_kind AND rg.resource_id = r.id AND rg.tenant_id = $3
		           AND rg.access_granted
		       )
		FROM ai_upstream_resources r
		WHERE r.resource_kind = $1 AND r.id = $2
	`, string(in.TargetKind), tid, scope.TenantID).Scan(&targetStatus, &allowed); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return commercial.GroupTarget{}, domain.NewValidationError("target_id", "target does not exist")
		}
		return commercial.GroupTarget{}, err
	}
	if targetStatus != string(commercial.StatusActive) {
		return commercial.GroupTarget{}, domain.NewValidationError("target_id", "target must be active")
	}
	if !allowed {
		return commercial.GroupTarget{}, domain.NewValidationError("target_id", "target is not available to tenant")
	}
	if in.TargetKind == commercial.TargetKindOAuthPool && commercialStatusOrDefault(in.Status) == "active" {
		if err := r.validatePoolForGroup(ctx, tx, scope.GroupID, in.TargetID); err != nil {
			return commercial.GroupTarget{}, err
		}
	}
	priority := int32(commercial.DefaultGroupTargetPriority)
	if in.Priority != nil {
		priority = *in.Priority
	}
	item, err := scanCommercialGroupTargetRow(tx.QueryRow(ctx, `
		INSERT INTO ai_group_targets (group_id, target_kind, target_id, priority, status)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id::text, group_id::text, target_kind, target_id::text, priority, status, created_at, updated_at
	`, gid, string(in.TargetKind), tid, priority, commercialStatusOrDefault(in.Status)))
	if err != nil {
		return commercial.GroupTarget{}, err
	}
	if err := bumpGroupRoutePolicyVersion(ctx, tx, scope.TenantID, gid); err != nil {
		return commercial.GroupTarget{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return commercial.GroupTarget{}, err
	}
	return item, nil
}

type groupTargetBatchState struct {
	ID         string
	TargetKind string
	TargetID   string
	Priority   int32
	Status     string
}

func groupTargetBatchPriority(in commercial.GroupTargetWrite) int32 {
	if in.Priority != nil {
		return *in.Priority
	}
	return commercial.DefaultGroupTargetPriority
}

func groupTargetBatchKey(kind commercial.TargetKind, targetID string) string {
	return string(kind) + "\x00" + targetID
}

// ReplaceGroupTargets reconciles a complete desired target set while holding
// the group row lock. The expected route-policy version makes stale browser
// drafts fail as one conflict instead of partially applying a sequence of
// add/update/delete requests.
func (r *CommercialRepo) ReplaceGroupTargets(ctx context.Context, scope commercial.TenantGroupScope, in commercial.GroupTargetBatchWrite) (commercial.GroupTargetBatchResult, error) {
	gid, err := akUUID(scope.GroupID)
	if err != nil {
		return commercial.GroupTargetBatchResult{}, domain.NewValidationError("group_id", "invalid group_id")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return commercial.GroupTargetBatchResult{}, err
	}
	defer tx.Rollback(ctx)

	var actualVersion int64
	if err := tx.QueryRow(ctx, `
		SELECT route_policy_version
		FROM ai_groups
		WHERE id = $1 AND tenant_id = $2
		FOR UPDATE
	`, gid, scope.TenantID).Scan(&actualVersion); err != nil {
		return commercial.GroupTargetBatchResult{}, err
	}
	if actualVersion != in.ExpectedVersion {
		return commercial.GroupTargetBatchResult{}, &domain.GroupRoutePolicyConflictError{
			GroupID:         scope.GroupID,
			ExpectedVersion: in.ExpectedVersion,
			ActualVersion:   actualVersion,
		}
	}

	current := make(map[string]groupTargetBatchState, len(in.Targets))
	rows, err := tx.Query(ctx, `
		SELECT id::text, target_kind, target_id::text, priority, status
		FROM ai_group_targets
		WHERE group_id = $1
		FOR UPDATE
	`, gid)
	if err != nil {
		return commercial.GroupTargetBatchResult{}, err
	}
	for rows.Next() {
		var item groupTargetBatchState
		if err := rows.Scan(&item.ID, &item.TargetKind, &item.TargetID, &item.Priority, &item.Status); err != nil {
			rows.Close()
			return commercial.GroupTargetBatchResult{}, err
		}
		current[groupTargetBatchKey(commercial.TargetKind(item.TargetKind), item.TargetID)] = item
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return commercial.GroupTargetBatchResult{}, err
	}
	rows.Close()

	desired := make(map[string]commercial.GroupTargetWrite, len(in.Targets))
	poolsToValidate := make([]string, 0)
	for _, target := range in.Targets {
		if target.TargetKind != commercial.TargetKindDirectUpstream && target.TargetKind != commercial.TargetKindOAuthPool {
			return commercial.GroupTargetBatchResult{}, domain.NewValidationError("target_kind", "unsupported target_kind")
		}
		tid, parseErr := akUUID(target.TargetID)
		if parseErr != nil {
			return commercial.GroupTargetBatchResult{}, domain.NewValidationError("target_id", "invalid target_id")
		}
		target.TargetID = uuidToString(tid)
		key := groupTargetBatchKey(target.TargetKind, target.TargetID)
		if _, exists := desired[key]; exists {
			return commercial.GroupTargetBatchResult{}, domain.NewValidationError("targets", "duplicate target: "+target.TargetID)
		}
		desired[key] = target
		var targetStatus string
		var allowed bool
		if err := tx.QueryRow(ctx, `
			SELECT r.status,
			       r.tenant_access_mode = 'public' OR EXISTS (
			         SELECT 1 FROM ai_upstream_resource_tenant_policies rg
			         WHERE rg.resource_kind = r.resource_kind AND rg.resource_id = r.id
			           AND rg.tenant_id = $3 AND rg.access_granted
			       )
			FROM ai_upstream_resources r
			WHERE r.resource_kind = $1 AND r.id = $2::uuid
		`, string(target.TargetKind), target.TargetID, scope.TenantID).Scan(&targetStatus, &allowed); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return commercial.GroupTargetBatchResult{}, domain.NewValidationError("target_id", "target does not exist")
			}
			return commercial.GroupTargetBatchResult{}, err
		}
		previous, existing := current[key]
		if !existing && targetStatus != string(commercial.StatusActive) {
			return commercial.GroupTargetBatchResult{}, domain.NewValidationError("target_id", "target must be active")
		}
		// Existing disabled bindings may remain in a draft so they can be
		// removed later, but an active binding must never be written for a
		// currently inactive or inaccessible resource.
		if commercialStatusOrDefault(target.Status) == string(commercial.StatusActive) && !allowed {
			return commercial.GroupTargetBatchResult{}, domain.NewValidationError("target_id", "target is not available to tenant")
		}
		if commercialStatusOrDefault(target.Status) == string(commercial.StatusActive) && targetStatus != string(commercial.StatusActive) {
			return commercial.GroupTargetBatchResult{}, domain.NewValidationError("target_id", "target must be active")
		}
		if target.TargetKind == commercial.TargetKindOAuthPool && commercialStatusOrDefault(target.Status) == "active" && previous.Status != "active" {
			poolsToValidate = append(poolsToValidate, target.TargetID)
		}
	}
	// Different groups can activate the same pools concurrently.
	slices.Sort(poolsToValidate)
	for _, poolID := range poolsToValidate {
		if err := r.validatePoolForGroup(ctx, tx, scope.GroupID, poolID); err != nil {
			return commercial.GroupTargetBatchResult{}, err
		}
	}

	changed := len(current) != len(desired)
	for key, item := range current {
		if _, keep := desired[key]; keep {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ai_group_targets WHERE id = $1::uuid AND group_id = $2`, item.ID, gid); err != nil {
			return commercial.GroupTargetBatchResult{}, err
		}
		changed = true
	}
	for key, target := range desired {
		status := commercialStatusOrDefault(target.Status)
		priority := groupTargetBatchPriority(target)
		if currentItem, exists := current[key]; exists {
			if currentItem.Status == status && currentItem.Priority == priority {
				continue
			}
			changed = true
			if _, err := tx.Exec(ctx, `
				UPDATE ai_group_targets
				SET status = $1, priority = $2, updated_at = now()
				WHERE id = $3::uuid AND group_id = $4
			`, status, priority, currentItem.ID, gid); err != nil {
				return commercial.GroupTargetBatchResult{}, err
			}
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ai_group_targets (group_id, target_kind, target_id, priority, status)
			VALUES ($1, $2, $3::uuid, $4, $5)
		`, gid, string(target.TargetKind), target.TargetID, priority, status); err != nil {
			return commercial.GroupTargetBatchResult{}, err
		}
		changed = true
	}

	version := actualVersion
	if changed {
		if err := tx.QueryRow(ctx, `
			UPDATE ai_groups
			SET route_policy_version = route_policy_version + 1, updated_at = now()
			WHERE id = $1 AND tenant_id = $2
			RETURNING route_policy_version
		`, gid, scope.TenantID).Scan(&version); err != nil {
			return commercial.GroupTargetBatchResult{}, err
		}
	}

	resultRows, err := tx.Query(ctx, `
		SELECT id::text, group_id::text, target_kind, target_id::text, priority, status, created_at, updated_at
		FROM ai_group_targets
		WHERE group_id = $1
		ORDER BY priority ASC, target_kind ASC, target_id ASC
	`, gid)
	if err != nil {
		return commercial.GroupTargetBatchResult{}, err
	}
	targets := make([]commercial.GroupTarget, 0, len(desired))
	for resultRows.Next() {
		item, scanErr := scanCommercialGroupTargetRow(resultRows)
		if scanErr != nil {
			resultRows.Close()
			return commercial.GroupTargetBatchResult{}, scanErr
		}
		targets = append(targets, item)
	}
	if err := resultRows.Err(); err != nil {
		resultRows.Close()
		return commercial.GroupTargetBatchResult{}, err
	}
	resultRows.Close()
	if err := tx.Commit(ctx); err != nil {
		return commercial.GroupTargetBatchResult{}, err
	}
	return commercial.GroupTargetBatchResult{RoutePolicyVersion: version, Targets: targets}, nil
}

func (r *CommercialRepo) ListGroupTargets(ctx context.Context, scope commercial.TenantGroupScope) ([]commercial.GroupTarget, error) {
	items, err := r.group.ListGroupTargets(ctx, scope.TenantID, scope.GroupID)
	if err != nil {
		return nil, err
	}
	out := make([]commercial.GroupTarget, 0)
	for _, item := range items {
		out = append(out, groupTargetBindingToCommercial(item))
	}
	return out, nil
}

func (r *CommercialRepo) ListGroupTargetDetails(ctx context.Context, scope commercial.TenantGroupScope) ([]commercial.GroupTargetDetail, error) {
	items, err := r.group.ListGroupTargetDetails(ctx, scope.TenantID, scope.GroupID)
	if err != nil {
		return nil, err
	}
	out := make([]commercial.GroupTargetDetail, 0, len(items))
	for _, item := range items {
		out = append(out, groupTargetDetailToCommercial(item))
	}
	return out, nil
}

func (r *CommercialRepo) ListGroupTargetsByTarget(ctx context.Context, targetKind commercial.TargetKind, targetID string) ([]commercial.GroupTargetDetail, error) {
	items, err := r.group.ListGroupTargetsByTarget(ctx, string(targetKind), targetID)
	if err != nil {
		return nil, err
	}
	out := make([]commercial.GroupTargetDetail, 0, len(items))
	for _, item := range items {
		out = append(out, groupTargetDetailToCommercial(item))
	}
	return out, nil
}

func (r *CommercialRepo) GetGroupTargetDetail(ctx context.Context, scope commercial.TenantGroupScope, id string) (commercial.GroupTargetDetail, error) {
	item, err := r.group.GetGroupTargetDetail(ctx, scope.TenantID, scope.GroupID, id)
	if err != nil {
		return commercial.GroupTargetDetail{}, err
	}
	return groupTargetDetailToCommercial(item), nil
}

func (r *CommercialRepo) UpdateGroupTarget(ctx context.Context, scope commercial.TenantGroupScope, id string, in commercial.GroupTargetWrite) (commercial.GroupTarget, error) {
	gid, err := akUUID(scope.GroupID)
	if err != nil {
		return commercial.GroupTarget{}, domain.NewValidationError("group_id", "invalid group_id")
	}
	rid, err := akUUID(id)
	if err != nil {
		return commercial.GroupTarget{}, domain.NewValidationError("id", "invalid id")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return commercial.GroupTarget{}, err
	}
	defer tx.Rollback(ctx)
	var lockedID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM ai_groups WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, gid, scope.TenantID).Scan(&lockedID); err != nil {
		return commercial.GroupTarget{}, err
	}
	var existingKind, existingTargetID, existingStatus string
	var existingPriority int32
	if err := tx.QueryRow(ctx, `
		SELECT target_kind, target_id::text, priority, status
		FROM ai_group_targets
		WHERE id = $1 AND group_id = $2
	`, rid, gid).Scan(&existingKind, &existingTargetID, &existingPriority, &existingStatus); err != nil {
		return commercial.GroupTarget{}, err
	}
	if in.TargetKind != "" && string(in.TargetKind) != existingKind {
		return commercial.GroupTarget{}, domain.NewValidationError("target_kind", "group target kind cannot be changed")
	}
	if strings.TrimSpace(in.TargetID) != "" && strings.TrimSpace(in.TargetID) != existingTargetID {
		return commercial.GroupTarget{}, domain.NewValidationError("target_id", "group target id cannot be changed")
	}
	var targetStatus string
	var allowed bool
	if err := tx.QueryRow(ctx, `
		SELECT r.status,
		       r.tenant_access_mode = 'public' OR EXISTS (
		  SELECT 1 FROM ai_upstream_resource_tenant_policies rg
		  WHERE rg.resource_kind = r.resource_kind AND rg.resource_id = r.id AND rg.tenant_id = $3
		    AND rg.access_granted
		)
		FROM ai_upstream_resources r
		WHERE r.resource_kind = $1 AND r.id = $2::uuid
	`, existingKind, existingTargetID, scope.TenantID).Scan(&targetStatus, &allowed); err != nil {
		return commercial.GroupTarget{}, err
	}
	if commercialStatusOrDefault(in.Status) == string(commercial.StatusActive) && targetStatus != string(commercial.StatusActive) {
		return commercial.GroupTarget{}, domain.NewValidationError("target_id", "target must be active")
	}
	if commercialStatusOrDefault(in.Status) == string(commercial.StatusActive) && !allowed {
		return commercial.GroupTarget{}, domain.NewValidationError("target_id", "target is not available to tenant")
	}
	if existingKind == string(commercial.TargetKindOAuthPool) && commercialStatusOrDefault(in.Status) == "active" && existingStatus != "active" {
		if err := r.validatePoolForGroup(ctx, tx, scope.GroupID, existingTargetID); err != nil {
			return commercial.GroupTarget{}, err
		}
	}
	// nil Priority = 保留原值（partial update）；非 nil = 覆盖。
	nextPriority := existingPriority
	if in.Priority != nil {
		nextPriority = *in.Priority
	}
	item, err := scanCommercialGroupTargetRow(tx.QueryRow(ctx, `
		UPDATE ai_group_targets
		SET status = $1, priority = $2, updated_at = now()
		WHERE id = $3 AND group_id = $4
		RETURNING id::text, group_id::text, target_kind, target_id::text, priority, status, created_at, updated_at
	`, commercialStatusOrDefault(in.Status), nextPriority, rid, gid))
	if err != nil {
		return commercial.GroupTarget{}, err
	}
	if err := bumpGroupRoutePolicyVersion(ctx, tx, scope.TenantID, gid); err != nil {
		return commercial.GroupTarget{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return commercial.GroupTarget{}, err
	}
	return item, nil
}

func (r *CommercialRepo) DeleteGroupTarget(ctx context.Context, scope commercial.TenantGroupScope, id string) error {
	rid, err := akUUID(id)
	if err != nil {
		return domain.NewValidationError("id", "invalid id")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var groupID string
	if err := tx.QueryRow(ctx, `
		SELECT gt.group_id::text FROM ai_group_targets gt
		JOIN ai_groups g ON g.id = gt.group_id AND g.tenant_id = $2
		WHERE gt.id = $1
	`, rid, scope.TenantID).Scan(&groupID); err != nil {
		return err
	}
	var lockedID string
	if groupID != scope.GroupID {
		return domain.ErrNotFound
	}
	if err := tx.QueryRow(ctx, `SELECT id::text FROM ai_groups WHERE id = $1::uuid AND tenant_id = $2 FOR UPDATE`, groupID, scope.TenantID).Scan(&lockedID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM ai_group_targets WHERE id = $1 AND group_id = $2`, rid, groupID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	groupUUID, err := akUUID(groupID)
	if err != nil {
		return err
	}
	if err := bumpGroupRoutePolicyVersion(ctx, tx, scope.TenantID, groupUUID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
