package application

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	errors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

// PagePosition is a keyset position, ordered by (created_at DESC, id DESC).
// The cursor is only a position. Repositories must still restrict every query
// to the verified actor and current grants, including after a cursor is decoded.
type PagePosition struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id"`
}

type cursorEnvelope struct {
	Version  int          `json:"v"`
	Scope    string       `json:"scope"`
	Position PagePosition `json:"position"`
}

func NormalizePage(request ports.PageRequest, scope string) (int, *PagePosition, error) {
	if scope == "" {
		return 0, nil, errors.ErrForbidden
	}
	limit := request.Limit
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return 0, nil, errors.NewValidationError("limit", "must be between 1 and 100")
	}
	if request.Cursor == "" {
		return limit, nil, nil
	}
	invalid := errors.NewValidationError("cursor", "invalid cursor for this query")
	if len(request.Cursor) > 2048 {
		return 0, nil, invalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(request.Cursor)
	if err != nil {
		return 0, nil, invalid
	}
	var cursor cursorEnvelope
	if err := json.Unmarshal(raw, &cursor); err != nil || cursor.Version != 1 || cursor.Scope != scope ||
		cursor.Position.CreatedAt.IsZero() || !validRequestID(cursor.Position.ID) {
		return 0, nil, invalid
	}
	return limit, &cursor.Position, nil
}

func EncodeCursor(scope string, position PagePosition) (string, error) {
	if scope == "" || position.CreatedAt.IsZero() || !validRequestID(position.ID) {
		return "", errors.NewValidationError("cursor", "invalid cursor position")
	}
	raw, err := json.Marshal(cursorEnvelope{Version: 1, Scope: scope, Position: position})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// RequestScope binds keys/cursors to an actor and a specific operation/query.
// Pass a canonical operation including resource IDs and query filters; never
// reuse a scope across list, search, shared or deleted-resource views.
func RequestScope(actor domain.Actor, operation string) (string, error) {
	if !actor.Valid() {
		return "", errors.ErrForbidden
	}
	if strings.TrimSpace(operation) == "" {
		return "", errors.NewValidationError("operation", "operation is required")
	}
	data, err := json.Marshal(struct {
		Actor     domain.Actor
		Operation string
	}{actor, operation})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func ValidateMutation(mutation ports.Mutation, requireRevision bool) error {
	key := mutation.IdempotencyKey
	if len(key) < 1 || len(key) > 128 {
		return errors.NewValidationError("idempotency_key", "must contain 1 to 128 visible ASCII characters")
	}
	for _, c := range key {
		if c < '!' || c > '~' {
			return errors.NewValidationError("idempotency_key", "must contain only visible ASCII characters")
		}
	}
	if (requireRevision && mutation.ExpectedRevision < 1) || mutation.ExpectedRevision < 0 {
		return errors.NewValidationError("expected_revision", "a positive revision is required for updates")
	}
	return nil
}

func PrepareMutation(actor domain.Actor, operation string, mutation ports.Mutation, payload any, requireRevision bool) (ports.MutationIdentity, error) {
	scope, err := RequestScope(actor, operation)
	if err != nil {
		return ports.MutationIdentity{}, err
	}
	if err := ValidateMutation(mutation, requireRevision); err != nil {
		return ports.MutationIdentity{}, err
	}
	// Marshal the validated typed command, including its optimistic revision.
	// Do not hash raw JSON whose whitespace or field order can differ on retry.
	raw, err := json.Marshal(struct {
		Revision int64
		Payload  any
	}{mutation.ExpectedRevision, payload})
	if err != nil {
		return ports.MutationIdentity{}, errors.NewValidationError("payload", "cannot encode mutation")
	}
	fingerprint := sha256.Sum256(raw)
	return ports.MutationIdentity{Scope: scope, Key: mutation.IdempotencyKey, Fingerprint: hex.EncodeToString(fingerprint[:])}, nil
}

func CheckReplay(request, stored ports.MutationIdentity) error {
	if request.Scope == "" || request.Key == "" || request.Fingerprint == "" || request != stored {
		return errors.ErrConflict
	}
	return nil
}

// CheckRevision runs only after access checks and within the write transaction.
// It does not return the stored revision or any private object data on conflict.
func CheckRevision(expected, actual int64) error {
	if expected < 1 || actual < 1 || expected != actual {
		return errors.ErrConflict
	}
	return nil
}

func validRequestID(s string) bool { return s != "" && len(s) <= 128 && strings.TrimSpace(s) == s }
