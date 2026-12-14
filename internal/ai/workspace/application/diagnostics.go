package application

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	errors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type DiagnosticService struct {
	store    ports.DiagnosticStore
	blobs    ports.AssetBlobs
	maxBytes int64
}

func NewDiagnosticService(s ports.DiagnosticStore, b ports.AssetBlobs, maxBytes int64) *DiagnosticService {
	if maxBytes <= 0 {
		maxBytes = 32 << 20
	}
	return &DiagnosticService{s, b, maxBytes}
}

var _ ports.DiagnosticLibrary = (*DiagnosticService)(nil)

func diagnosticOwner(a domain.Actor) error {
	if !a.Valid() || (a.Role != domain.RoleTenant && a.Role != domain.RoleCustomer) {
		return errors.ErrForbidden
	}
	return nil
}
func (s *DiagnosticService) Create(ctx context.Context, a domain.Actor, in ports.DiagnosticConsent, m ports.Mutation) (ports.DiagnosticGrantView, error) {
	if e := diagnosticOwner(a); e != nil {
		return ports.DiagnosticGrantView{}, e
	}
	if e := contentID(in.TargetID); e != nil {
		return ports.DiagnosticGrantView{}, e
	}
	switch in.TargetKind {
	case "thread", "task", "file", "artifact":
	default:
		return ports.DiagnosticGrantView{}, errors.ErrInvalidFieldValue
	}
	in.Purpose = strings.TrimSpace(in.Purpose)
	if !utf8.ValidString(in.Purpose) || len(in.Purpose) == 0 || utf8.RuneCountInString(in.Purpose) > 240 || in.AdminID == "" || len(in.AdminID) > 128 || strings.TrimSpace(in.AdminID) != in.AdminID {
		return ports.DiagnosticGrantView{}, errors.ErrInvalidFieldValue
	}
	if in.Minutes == 0 {
		in.Minutes = 30
	}
	if in.Minutes < 1 || in.Minutes > 60 {
		return ports.DiagnosticGrantView{}, errors.ErrInvalidFieldValue
	}
	key, e := PrepareMutation(a, "diagnostic:create", m, in, false)
	if e != nil {
		return ports.DiagnosticGrantView{}, e
	}
	return s.store.Create(ctx, a, in, key)
}
func (s *DiagnosticService) Grants(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.DiagnosticGrantView], error) {
	if !a.Valid() {
		return ports.Page[ports.DiagnosticGrantView]{}, errors.ErrForbidden
	}
	return s.store.Grants(ctx, a, p)
}
func (s *DiagnosticService) Revoke(ctx context.Context, a domain.Actor, id string, m ports.Mutation) (ports.DiagnosticGrantView, error) {
	if e := diagnosticOwner(a); e != nil {
		return ports.DiagnosticGrantView{}, e
	}
	if e := contentID(id); e != nil {
		return ports.DiagnosticGrantView{}, e
	}
	key, e := PrepareMutation(a, "diagnostic:revoke:"+id, m, id, true)
	if e != nil {
		return ports.DiagnosticGrantView{}, e
	}
	return s.store.Revoke(ctx, a, id, m, key)
}
func (s *DiagnosticService) Events(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.ContentAccessEvent], error) {
	if !a.Valid() {
		return ports.Page[ports.ContentAccessEvent]{}, errors.ErrForbidden
	}
	return s.store.Events(ctx, a, p)
}
func authorizeDiagnosticRead(a domain.Actor, r ports.DiagnosticRecord) error {
	return AuthorizeDiagnostic(a, domain.Resource{ID: r.Grant.TargetID, Kind: r.Grant.TargetKind, Owner: r.Grant.Owner, State: domain.StateActive}, r.Grant, time.Now())
}
func (s *DiagnosticService) read(ctx context.Context, a domain.Actor, id, request, action string) (ports.DiagnosticRead, error) {
	if !a.IsPlatform() {
		return ports.DiagnosticRead{}, errors.ErrForbidden
	}
	if e := contentID(id); e != nil {
		return ports.DiagnosticRead{}, e
	}
	r, e := s.store.Read(ctx, a, id, request, action)
	if e != nil {
		return r, e
	}
	return r, authorizeDiagnosticRead(a, r.Record)
}
func (s *DiagnosticService) Content(ctx context.Context, a domain.Actor, id string) (ports.DiagnosticContent, error) {
	r, e := s.read(ctx, a, id, "", "read")
	if e != nil {
		return ports.DiagnosticContent{}, e
	}
	out := ports.DiagnosticContent{GrantID: id, Kind: r.Record.View.TargetKind, ExpiresAt: r.Record.Grant.ExpiresAt}
	if r.File != nil {
		out.File = &ports.SharedAttachment{ID: r.File.ID, ContentType: r.File.ContentType, Bytes: r.File.Bytes}
	} else {
		out.Content = ScrubDiagnosticJSON(r.Content)
	}
	if e = s.store.ConfirmRead(ctx, a, id, "read"); e != nil {
		return ports.DiagnosticContent{}, e
	}
	return out, nil
}
func (s *DiagnosticService) ReadFile(ctx context.Context, a domain.Actor, id, fileID, variant string) (ports.FileContent, error) {
	if variant != "original" && variant != "preview" {
		return ports.FileContent{}, errors.ErrInvalidFieldValue
	}
	r, e := s.read(ctx, a, id, fileID, "download")
	if e != nil {
		return ports.FileContent{}, e
	}
	if r.File == nil || r.File.ID != fileID {
		return ports.FileContent{}, errors.ErrNotFound
	}
	typ := r.File.ContentType
	if variant == "preview" {
		if !strings.HasPrefix(typ, "image/") {
			return ports.FileContent{}, errors.ErrNotFound
		}
		typ = "image/jpeg"
	}
	data, e := s.blobs.Read(ctx, fileID, variant, s.maxBytes)
	if e != nil {
		return ports.FileContent{}, e
	}
	if e = s.store.ConfirmRead(ctx, a, id, "download"); e != nil {
		return ports.FileContent{}, e
	}
	return ports.FileContent{Name: "授权文件", ContentType: typ, Data: data}, nil
}
func (s *DiagnosticService) RequestPayload(ctx context.Context, a domain.Actor, id, request string) (json.RawMessage, error) {
	if !validRequestID(request) {
		return nil, errors.ErrNotFound
	}
	r, e := s.read(ctx, a, id, request, "read")
	if e != nil {
		return nil, e
	}
	raw := ScrubDiagnosticJSON(r.Content)
	if e = s.store.ConfirmRead(ctx, a, id, "read"); e != nil {
		return nil, e
	}
	return raw, nil
}

var diagnosticSecrets = regexp.MustCompile(`(?i)(bearer\s+[^\s"',;]+|sk-[A-Za-z0-9_-]{12,}|data:[^\s"'<>]+|https?://[^\s"'<>]+)`)

// Diagnostics never copy image bytes/capability URLs, credentials or hidden
// assistant system instructions into the separately retained debug snapshot.
func ScrubDiagnosticJSON(raw []byte) json.RawMessage {
	var value any
	if len(raw) > 1<<20 || json.Unmarshal(raw, &value) != nil {
		return json.RawMessage(`{"content_omitted":"内容超过 1 MiB 或不支持预览"}`)
	}
	var clean func(any) any
	clean = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if role, _ := x["role"].(string); role == "system" || role == "developer" {
				return map[string]any{"content_omitted": "system instructions"}
			}
			typ, _ := x["type"].(string)
			if strings.Contains(typ, "image") || strings.Contains(typ, "audio") || strings.Contains(typ, "video") || typ == "base64" {
				return map[string]any{"content_omitted": "media"}
			}
			for k, v := range x {
				key := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(k, "_", ""), "-", ""))
				switch key {
				case "authorization", "proxyauthorization", "apikey", "accesstoken", "refreshtoken", "password", "cookie", "setcookie", "clientsecret", "secret", "system", "systeminstruction", "instructions":
					x[k] = "[REDACTED]"
				case "url", "originalurl", "previewurl", "displayurl", "imageurl", "b64json", "inlinedata", "bytesbase64encoded", "assetref", "mediarefs":
					x[k] = "[MEDIA OMITTED]"
				default:
					x[k] = clean(v)
				}
			}
			return x
		case []any:
			for i := range x {
				x[i] = clean(x[i])
			}
			return x
		case string:
			return diagnosticSecrets.ReplaceAllString(x, "[REDACTED]")
		default:
			return v
		}
	}
	result, e := json.Marshal(clean(value))
	if e != nil {
		return json.RawMessage(`{}`)
	}
	return result
}
