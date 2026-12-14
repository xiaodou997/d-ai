package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"mime"
	"strings"
	"time"
	"unicode/utf8"

	_ "github.com/gen2brain/webp"
	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type AssetLimits struct {
	MaxBytes, TextBytes int64
	MaxPixels           int64
}
type AssetService struct {
	store  ports.AssetStore
	blobs  ports.AssetBlobs
	media  ports.AssetSourceMedia
	limits AssetLimits
}

func NewAssetService(store ports.AssetStore, blobs ports.AssetBlobs, media ports.AssetSourceMedia, limits AssetLimits) *AssetService {
	if limits.MaxBytes <= 0 {
		limits.MaxBytes = 32 << 20
	}
	if limits.TextBytes <= 0 {
		limits.TextBytes = 1 << 20
	}
	if limits.MaxPixels <= 0 {
		limits.MaxPixels = 40_000_000
	}
	return &AssetService{store: store, blobs: blobs, media: media, limits: limits}
}

var _ ports.AssetLibrary = (*AssetService)(nil)

func (s *AssetService) PrivateEphemeral(ctx context.Context, id string) (bool, error) {
	return s.store.PrivateEphemeral(ctx, id)
}
func (s *AssetService) TaskImage(ctx context.Context, a domain.Actor, id string, index int, variant string) (ports.FileContent, error) {
	u, err := uuid.Parse(id)
	if err != nil || index < 0 || index > 15 || (variant != "preview" && variant != "original") {
		return ports.FileContent{}, aierrors.ErrNotFound
	}
	in := ports.SaveArtifact{SourceKind: "image_task", SourceID: u.String(), OutputIndex: index}
	snapshot, err := s.store.Source(ctx, a, in)
	if err != nil {
		return ports.FileContent{}, err
	}
	snapshot.Variant = variant
	if s.media == nil {
		return ports.FileContent{}, aierrors.ErrNotFound
	}
	content, err := s.media.Load(ctx, snapshot, false)
	if err != nil {
		return ports.FileContent{}, aierrors.ErrNotFound
	}
	data, typ := content.Data, content.ContentType
	if !strings.HasPrefix(typ, "image/") {
		return ports.FileContent{}, aierrors.ErrNotFound
	}
	if _, _, err = s.validate("image."+strings.TrimPrefix(typ, "image/"), typ, data); err != nil {
		return ports.FileContent{}, aierrors.ErrNotFound
	}
	ref := ports.TaskImageRef{TaskID: u.String(), Index: index}
	remaining, err := s.store.TaskImageSources(ctx, a, []ports.TaskImageRef{ref}, false)
	if err != nil {
		return ports.FileContent{}, err
	}
	if current, ok := remaining[ref]; !ok || !sameImageSource(current, snapshot) {
		return ports.FileContent{}, aierrors.ErrNotFound
	}
	content.Name = "image." + strings.TrimPrefix(typ, "image/")
	content.Version = s.previewVersion(content.Version)
	return content, nil
}

// Include the validation limits so a policy change forces a validated GET.
func (s *AssetService) previewVersion(mediaVersion string) string {
	if mediaVersion == "" {
		return ""
	}
	version := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("image-v1:%d:%d:%s", s.limits.MaxBytes, s.limits.MaxPixels, mediaVersion))))
	if strings.HasPrefix(mediaVersion, "remote-") {
		return "remote-" + version
	}
	return version
}

func sameImageSource(a, b ports.SourceSnapshot) bool {
	return a.Ref == b.Ref && a.URL == b.URL && a.InlineVersion == b.InlineVersion
}

// PreviewVersions returns one opaque validator per input. Missing or expired
// resources return an empty string, including resources owned by another actor.
func (s *AssetService) PreviewVersions(ctx context.Context, a domain.Actor, refs []ports.TaskImageRef) ([]string, error) {
	if len(refs) == 0 || len(refs) > ports.MaxPreviewChecks {
		return nil, aierrors.NewValidationError("items", "invalid preview batch size")
	}
	for i, ref := range refs {
		u, err := uuid.Parse(ref.TaskID)
		if err != nil || ref.Index < 0 || ref.Index > 15 {
			return nil, aierrors.NewValidationError("items", "invalid task image")
		}
		refs[i].TaskID = u.String()
		switch ref.Variant {
		case "":
			refs[i].Variant = "preview"
		case "preview", "original":
		default:
			return nil, aierrors.NewValidationError("items", "invalid image variant")
		}
	}
	sources, err := s.store.TaskImageSources(ctx, a, refs, false)
	if err != nil {
		return nil, err
	}
	versions := make([]string, len(refs))
	for i, ref := range refs {
		snap, ok := sources[ref]
		if !ok || s.media == nil {
			continue
		}
		snap.Variant = ref.Variant
		content, err := s.media.Load(ctx, snap, true)
		// A legacy remote image has no local validator. A single-image
		// check may read it normally; a batch cannot fan out remote fetches.
		if err == nil && content.Version == "" && len(refs) == 1 {
			content, err = s.media.Load(ctx, snap, false)
		}
		if err == nil {
			versions[i] = s.previewVersion(content.Version)
		}
	}
	// Recheck ownership and expiry after storage I/O, as for a full GET.
	current, err := s.store.TaskImageSources(ctx, a, refs, false)
	if err != nil {
		return nil, err
	}
	for i, ref := range refs {
		v, ok := current[ref]
		if !ok || !sameImageSource(v, sources[ref]) {
			versions[i] = ""
		}
	}
	return versions, ctx.Err()
}

func assetOwner(a domain.Actor) (domain.Ownership, error) {
	scope := identity.ScopeTenant
	if a.Role == domain.RoleCustomer {
		scope = identity.ScopeUser
	}
	return CreationOwner(a, domain.KindFile, scope)
}
func (s *AssetService) validate(name, typ string, data []byte) (string, string, error) {
	bad := func() (string, string, error) {
		return "", "", aierrors.NewValidationError("file", "unsupported or invalid file; use PNG, JPEG, WebP, UTF-8 text or Markdown within configured limits")
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 180 || strings.ContainsAny(name, "/\\\r\n\x00") || !utf8.ValidString(name) || int64(len(data)) > s.limits.MaxBytes || len(data) == 0 {
		return bad()
	}
	typ, params, err := mime.ParseMediaType(typ)
	if err != nil {
		return bad()
	}
	if typ == "text/plain" || typ == "text/markdown" {
		if int64(len(data)) > s.limits.TextBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
			return bad()
		}
		return name, typ, nil
	}
	if typ != "image/png" && typ != "image/jpeg" && typ != "image/webp" {
		return bad()
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != typ || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > s.limits.MaxPixels {
		return bad()
	}
	return name, typ, nil
}
func digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func (s *AssetService) Upload(ctx context.Context, a domain.Actor, name, typ string, data []byte, m ports.Mutation) (ports.FileView, error) {
	if _, err := assetOwner(a); err != nil {
		return ports.FileView{}, err
	}
	if err := ValidateMutation(m, false); err != nil {
		return ports.FileView{}, err
	}
	name, typ, err := s.validate(name, typ, data)
	if err != nil {
		return ports.FileView{}, err
	}
	raw, _ := json.Marshal([]string{name, typ, digest(data)})
	scope, _ := RequestScope(a, "file-upload")
	r, err := s.store.Reserve(ctx, a, ports.AssetReservation{Name: name, ContentType: typ, Bytes: int64(len(data)), Checksum: digest(data), Scope: scope, Key: m.IdempotencyKey, Fingerprint: digest(raw)})
	if err != nil {
		return ports.FileView{}, err
	}
	return s.stage(ctx, r, data)
}
func (s *AssetService) stage(ctx context.Context, r ports.AssetRecord, data []byte) (ports.FileView, error) {
	if r.State == "ready" || r.State == "pending" || r.State == "processing" {
		return r.FileView, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := s.blobs.Put(ctx, r.ID, "original", data); err != nil {
		return ports.FileView{}, err
	}
	if err := s.store.Uploaded(ctx, r.ID); err != nil {
		return ports.FileView{}, err
	}
	r.State = "pending"
	return r.FileView, nil
}
func (s *AssetService) Save(ctx context.Context, a domain.Actor, in ports.SaveArtifact, m ports.Mutation) (ports.ArtifactView, error) {
	if _, err := assetOwner(a); err != nil {
		return ports.ArtifactView{}, err
	}
	if err := ValidateMutation(m, false); err != nil {
		return ports.ArtifactView{}, err
	}
	id, err := uuid.Parse(in.SourceID)
	if err != nil || in.OutputIndex < 0 || in.OutputIndex > 15 || (in.SourceKind != "message" && in.SourceKind != "image_task") || (in.SourceKind == "message" && in.OutputIndex != 0) {
		return ports.ArtifactView{}, aierrors.NewValidationError("source", "invalid artifact source")
	}
	in.SourceID = id.String()
	raw, _ := json.Marshal(in)
	fp := digest(raw)
	scope, _ := RequestScope(a, "artifact-save")
	r, err := s.store.FindReservation(ctx, a, scope, m.IdempotencyKey, fp)
	if err == nil && r.State != "uploading" && r.State != "failed" {
		return s.store.ArtifactForFile(ctx, a, r.ID)
	}
	if err == nil {
		// Once captured, the owned bytes are the retry source. Task expiry or
		// deletion must not force another generation or change this snapshot.
		captured, readErr := s.blobs.Read(ctx, r.ID, "original", s.limits.MaxBytes)
		if readErr == nil && digest(captured) == r.Checksum && int64(len(captured)) == r.Bytes {
			if err = s.store.Uploaded(ctx, r.ID); err != nil {
				return ports.ArtifactView{}, err
			}
			return s.store.ArtifactForFile(ctx, a, r.ID)
		}
	}
	if err != nil && !errors.Is(err, aierrors.ErrNotFound) {
		return ports.ArtifactView{}, err
	}
	source, err := s.store.Source(ctx, a, in)
	if err != nil {
		return ports.ArtifactView{}, err
	}
	data, typ, name := []byte(source.Text), "text/markdown", "回答.md"
	if in.SourceKind == "image_task" {
		if s.media == nil {
			return ports.ArtifactView{}, aierrors.ErrNotFound
		}
		var image ports.FileContent
		image, err = s.media.Load(ctx, source, false)
		data, typ = image.Data, image.ContentType
		if err != nil {
			return ports.ArtifactView{}, err
		}
		name = "图片." + strings.TrimPrefix(typ, "image/")
	}
	name, typ, err = s.validate(name, typ, data)
	if err != nil {
		return ports.ArtifactView{}, err
	}
	r, err = s.store.Reserve(ctx, a, ports.AssetReservation{Name: name, ContentType: typ, Bytes: int64(len(data)), Checksum: digest(data), Scope: scope, Key: m.IdempotencyKey, Fingerprint: fp, Source: &in, ExpiresAt: source.ExpiresAt})
	if err != nil {
		return ports.ArtifactView{}, err
	}
	if r.Checksum != digest(data) {
		return ports.ArtifactView{}, aierrors.ErrConflict
	}
	if _, err = s.stage(ctx, r, data); err != nil {
		return ports.ArtifactView{}, err
	}
	return s.store.ArtifactForFile(ctx, a, r.ID)
}
func (s *AssetService) File(ctx context.Context, a domain.Actor, id string) (ports.FileView, error) {
	r, e := s.store.File(ctx, a, id)
	return r.FileView, e
}
func (s *AssetService) Files(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.FileView], error) {
	if _, e := assetOwner(a); e != nil {
		return ports.Page[ports.FileView]{}, e
	}
	return s.store.Files(ctx, a, p)
}
func (s *AssetService) Artifact(ctx context.Context, a domain.Actor, id string) (ports.ArtifactView, error) {
	return s.store.Artifact(ctx, a, id)
}
func (s *AssetService) Artifacts(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.ArtifactView], error) {
	if _, e := assetOwner(a); e != nil {
		return ports.Page[ports.ArtifactView]{}, e
	}
	return s.store.Artifacts(ctx, a, p)
}
func (s *AssetService) DeleteFile(ctx context.Context, a domain.Actor, id string) error {
	return s.store.DeleteFile(ctx, a, id)
}
func (s *AssetService) DeleteArtifact(ctx context.Context, a domain.Actor, id string) error {
	return s.store.DeleteArtifact(ctx, a, id)
}
func (s *AssetService) Read(ctx context.Context, a domain.Actor, id, variant string) (ports.FileContent, error) {
	r, err := s.store.File(ctx, a, id)
	if err != nil {
		return ports.FileContent{}, err
	}
	if r.State != "ready" {
		return ports.FileContent{}, aierrors.ErrConflict
	}
	if variant != "original" && variant != "preview" {
		return ports.FileContent{}, aierrors.ErrNotFound
	}
	typ := r.ContentType
	if variant == "preview" {
		if !strings.HasPrefix(typ, "image/") {
			return ports.FileContent{}, aierrors.ErrNotFound
		}
		typ = "image/jpeg"
		r.Name += ".preview.jpg"
	}
	data, err := s.blobs.Read(ctx, r.ID, variant, s.limits.MaxBytes)
	if err != nil {
		return ports.FileContent{}, err
	}
	// Recheck after storage I/O so a concurrent deletion cannot silently reopen content.
	if _, err := s.store.File(ctx, a, id); err != nil {
		return ports.FileContent{}, err
	}
	return ports.FileContent{Name: r.Name, ContentType: typ, Data: data}, nil
}
func (s *AssetService) ReadText(ctx context.Context, a domain.Actor, id string, maxRunes int) (string, error) {
	c, err := s.Read(ctx, a, id, "original")
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(c.ContentType, "text/") || int64(len(c.Data)) > s.limits.TextBytes || maxRunes <= 0 || utf8.RuneCount(c.Data) > maxRunes {
		return "", aierrors.NewValidationError("context", "file exceeds context budget or is not text")
	}
	return string(c.Data), nil
}

// Process materializes already captured bytes. It never invokes a model or follows a user URL.
func (s *AssetService) Process(ctx context.Context) error {
	for i := 0; i < 20; i++ {
		r, err := s.store.Claim(ctx)
		if errors.Is(err, aierrors.ErrNotFound) {
			break
		}
		if err != nil {
			return err
		}
		jobCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		data, err := s.blobs.Read(jobCtx, r.ID, "original", s.limits.MaxBytes)
		width, height := 0, 0
		if err == nil && (digest(data) != r.Checksum || int64(len(data)) != r.Bytes) {
			err = aierrors.ErrConflict
		}
		if err == nil {
			_, _, err = s.validate(r.Name, r.ContentType, data)
		}
		if err == nil && strings.HasPrefix(r.ContentType, "image/") {
			width, height, err = s.blobs.Preview(jobCtx, r.ID, data)
		}
		if err == nil {
			err = s.store.Complete(jobCtx, r, width, height)
		}
		cancel()
		if err != nil {
			retryCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = s.store.Retry(retryCtx, r)
			done()
		}
	}
	if err := s.store.Purge(ctx); err != nil {
		return err
	}
	for i := 0; i < 50; i++ {
		id, lease, err := s.store.Garbage(ctx)
		if errors.Is(err, aierrors.ErrNotFound) {
			break
		}
		if err != nil {
			return err
		}
		if err = s.blobs.Remove(ctx, id); err != nil {
			return err
		}
		if err = s.store.ForgetGarbage(ctx, id, lease); err != nil {
			return err
		}
	}
	return s.blobs.SweepTemps(ctx)
}
