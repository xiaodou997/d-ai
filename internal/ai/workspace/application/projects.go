package application

import (
	"context"
	"github.com/google/uuid"
	"strings"
	"time"
	"unicode/utf8"
	errors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type ProjectService struct {
	store  ports.ProjectStore
	blobs  ports.AssetBlobs
	limits AssetLimits
}

func NewProjectService(s ports.ProjectStore, b ports.AssetBlobs, l AssetLimits) *ProjectService {
	if l.MaxBytes <= 0 {
		l.MaxBytes = 32 << 20
	}
	if l.TextBytes <= 0 {
		l.TextBytes = 1 << 20
	}
	return &ProjectService{s, b, l}
}

var _ ports.ProjectLibrary = (*ProjectService)(nil)

func personal(a domain.Actor) error {
	if !a.Valid() || a.Role != domain.RoleCustomer {
		return errors.ErrForbidden
	}
	return nil
}
func contentID(id string) error {
	if _, e := uuid.Parse(id); e != nil {
		return errors.ErrNotFound
	}
	return nil
}
func (s *ProjectService) apply(ctx context.Context, a domain.Actor, c ports.ContentCommand, m ports.Mutation, revision bool) (ports.ContentResult, error) {
	if e := personal(a); e != nil {
		return ports.ContentResult{}, e
	}
	if c.ID != "" {
		if e := contentID(c.ID); e != nil {
			return ports.ContentResult{}, e
		}
	}
	c.ExpectedRevision = m.ExpectedRevision
	key, e := PrepareMutation(a, "content:"+c.Operation+":"+c.Kind+":"+c.ID, m, c, revision)
	if e != nil {
		return ports.ContentResult{}, e
	}
	return s.store.Apply(ctx, a, c, key)
}
func projectTitle(in ports.CreateProject) (string, error) {
	title := strings.TrimSpace(in.Title)
	if !utf8.ValidString(title) || utf8.RuneCountInString(title) < 1 || utf8.RuneCountInString(title) > 120 {
		return "", errors.NewValidationError("title", "must contain 1 to 120 characters")
	}
	return title, nil
}
func (s *ProjectService) CreateProject(ctx context.Context, a domain.Actor, in ports.CreateProject, m ports.Mutation) (ports.ProjectSummary, error) {
	title, e := projectTitle(in)
	if e != nil {
		return ports.ProjectSummary{}, e
	}
	r, e := s.apply(ctx, a, ports.ContentCommand{Operation: "create", Title: title}, m, false)
	if e != nil {
		return ports.ProjectSummary{}, e
	}
	return *r.Project, nil
}
func (s *ProjectService) RenameProject(ctx context.Context, a domain.Actor, id string, in ports.CreateProject, m ports.Mutation) (ports.ProjectSummary, error) {
	title, e := projectTitle(in)
	if e != nil {
		return ports.ProjectSummary{}, e
	}
	r, e := s.apply(ctx, a, ports.ContentCommand{Operation: "rename", ID: id, Title: title}, m, true)
	if e != nil {
		return ports.ProjectSummary{}, e
	}
	return *r.Project, nil
}
func (s *ProjectService) SetProjectState(ctx context.Context, a domain.Actor, id, state string, m ports.Mutation) (ports.ProjectSummary, error) {
	if state != "active" && state != "archived" && state != "deleted" {
		return ports.ProjectSummary{}, errors.ErrInvalidFieldValue
	}
	r, e := s.apply(ctx, a, ports.ContentCommand{Operation: "state", ID: id, State: state}, m, true)
	if e != nil {
		return ports.ProjectSummary{}, e
	}
	return *r.Project, nil
}
func (s *ProjectService) Projects(ctx context.Context, a domain.Actor, state string, p ports.PageRequest) (ports.Page[ports.ProjectSummary], error) {
	if e := personal(a); e != nil {
		return ports.Page[ports.ProjectSummary]{}, e
	}
	if state == "" {
		state = "active"
	}
	if state != "active" && state != "archived" {
		return ports.Page[ports.ProjectSummary]{}, errors.ErrInvalidFieldValue
	}
	return s.store.Projects(ctx, a, state, p)
}
func (s *ProjectService) Project(ctx context.Context, a domain.Actor, id string) (ports.ProjectSummary, error) {
	if e := personal(a); e != nil {
		return ports.ProjectSummary{}, e
	}
	if e := contentID(id); e != nil {
		return ports.ProjectSummary{}, e
	}
	return s.store.Project(ctx, a, id)
}
func (s *ProjectService) ProjectItems(ctx context.Context, a domain.Actor, id string, p ports.PageRequest) (ports.Page[ports.ProjectItem], error) {
	if e := personal(a); e != nil {
		return ports.Page[ports.ProjectItem]{}, e
	}
	if e := contentID(id); e != nil {
		return ports.Page[ports.ProjectItem]{}, e
	}
	return s.store.ProjectItems(ctx, a, id, p)
}
func (s *ProjectService) LinkProject(ctx context.Context, a domain.Actor, id string, ref ports.ProjectReference, remove bool, m ports.Mutation) (ports.ProjectSummary, error) {
	if ref.Kind != "thread" && ref.Kind != "artifact" && ref.Kind != "file" {
		return ports.ProjectSummary{}, errors.ErrInvalidFieldValue
	}
	if e := contentID(ref.ResourceID); e != nil {
		return ports.ProjectSummary{}, e
	}
	op := "link"
	if remove {
		op = "unlink"
	}
	r, e := s.apply(ctx, a, ports.ContentCommand{Operation: op, ID: id, Reference: ref}, m, true)
	if e != nil {
		return ports.ProjectSummary{}, e
	}
	return *r.Project, nil
}
func validateShare(a domain.Actor, in ports.ShareArtifact) error {
	if e := personal(a); e != nil {
		return e
	}
	if e := contentID(in.ArtifactID); e != nil {
		return e
	}
	if in.ProjectID != "" {
		if e := contentID(in.ProjectID); e != nil {
			return e
		}
	}
	if in.RecipientUserID == "" || in.RecipientUserID == a.UserID || len(in.RecipientUserID) > 128 || strings.TrimSpace(in.RecipientUserID) != in.RecipientUserID {
		return errors.ErrInvalidFieldValue
	}
	if in.ExpiresInDays != 1 && in.ExpiresInDays != 7 && in.ExpiresInDays != 30 {
		return errors.ErrInvalidFieldValue
	}
	return nil
}
func (s *ProjectService) Share(ctx context.Context, a domain.Actor, in ports.ShareArtifact, m ports.Mutation) (ports.ArtifactGrantView, error) {
	if e := validateShare(a, in); e != nil {
		return ports.ArtifactGrantView{}, e
	}
	r, e := s.apply(ctx, a, ports.ContentCommand{Operation: "share", Share: in}, m, false)
	if e != nil {
		return ports.ArtifactGrantView{}, e
	}
	return *r.Grant, nil
}
func (s *ProjectService) Grants(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.ArtifactGrantView], error) {
	if e := personal(a); e != nil {
		return ports.Page[ports.ArtifactGrantView]{}, e
	}
	return s.store.Grants(ctx, a, p)
}
func (s *ProjectService) RevokeShare(ctx context.Context, a domain.Actor, id string, m ports.Mutation) (ports.ArtifactGrantView, error) {
	r, e := s.apply(ctx, a, ports.ContentCommand{Operation: "revoke", ID: id}, m, true)
	if e != nil {
		return ports.ArtifactGrantView{}, e
	}
	return *r.Grant, nil
}
func shareView(r ports.ShareRecord) ports.SharedArtifact {
	return ports.SharedArtifact{ID: r.Grant.ID, Kind: r.Kind, ExpiresAt: r.Grant.ExpiresAt, Attachments: []ports.SharedAttachment{{ID: r.File.ID, ContentType: r.File.ContentType, Bytes: r.File.Bytes}}}
}
func (s *ProjectService) PreviewShare(ctx context.Context, a domain.Actor, in ports.ShareArtifact) (ports.SharePreview, error) {
	if e := validateShare(a, in); e != nil {
		return ports.SharePreview{}, e
	}
	r, e := s.store.PreviewShare(ctx, a, in)
	if e != nil {
		return ports.SharePreview{}, e
	}
	v := shareView(r)
	if r.Kind == "text" {
		data, e := s.blobs.Read(ctx, r.File.ID, "original", s.limits.TextBytes)
		if e != nil {
			return ports.SharePreview{}, e
		}
		v.Text = string(data)
	}
	fresh, e := s.store.PreviewShare(ctx, a, in)
	if e != nil {
		return ports.SharePreview{}, e
	}
	v.ExpiresAt = fresh.Grant.ExpiresAt
	return ports.SharePreview{RecipientUserID: in.RecipientUserID, Artifact: v, Notice: "接收者只能查看这份成果。撤回会停止后续访问，已下载的副本无法远程收回。生成图片仍按原到期时间清理。"}, nil
}
func (s *ProjectService) Shared(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.SharedArtifact], error) {
	if e := personal(a); e != nil {
		return ports.Page[ports.SharedArtifact]{}, e
	}
	return s.store.Shared(ctx, a, p)
}
func authorizeShared(a domain.Actor, r ports.ShareRecord) error {
	artifact := domain.Resource{ID: r.Grant.ArtifactID, Kind: domain.KindArtifact, Owner: r.File.Owner, State: domain.StateActive}
	file := domain.Resource{ID: r.File.ID, Kind: domain.KindFile, Owner: r.File.Owner, State: domain.StateActive}
	return AuthorizeFileRead(a, file, artifact, domain.Attachment{ArtifactID: artifact.ID, FileID: file.ID}, r.Grant, time.Now())
}
func (s *ProjectService) SharedArtifact(ctx context.Context, a domain.Actor, id string) (ports.SharedArtifact, error) {
	if e := personal(a); e != nil {
		return ports.SharedArtifact{}, e
	}
	if e := contentID(id); e != nil {
		return ports.SharedArtifact{}, e
	}
	r, e := s.store.SharedRecord(ctx, a, id)
	if e != nil {
		return ports.SharedArtifact{}, e
	}
	if e = authorizeShared(a, r); e != nil {
		return ports.SharedArtifact{}, e
	}
	v := shareView(r)
	if r.Kind == "text" {
		c, e := s.ReadShared(ctx, a, id, r.File.ID, "original")
		if e != nil {
			return ports.SharedArtifact{}, e
		}
		v.Text = string(c.Data)
	}
	return v, nil
}
func (s *ProjectService) ReadShared(ctx context.Context, a domain.Actor, id, fileID, variant string) (ports.FileContent, error) {
	if e := personal(a); e != nil {
		return ports.FileContent{}, e
	}
	if e := contentID(id); e != nil {
		return ports.FileContent{}, e
	}
	if e := contentID(fileID); e != nil {
		return ports.FileContent{}, e
	}
	if variant != "original" && variant != "preview" {
		return ports.FileContent{}, errors.ErrInvalidFieldValue
	}
	r, e := s.store.SharedRecord(ctx, a, id)
	if e != nil {
		return ports.FileContent{}, e
	}
	if r.File.ID != fileID {
		return ports.FileContent{}, errors.ErrNotFound
	}
	if e = authorizeShared(a, r); e != nil {
		return ports.FileContent{}, e
	}
	typ, name, limit := r.File.ContentType, "成果.txt", s.limits.MaxBytes
	if r.Kind == "text" {
		limit = s.limits.TextBytes
	}
	if variant == "preview" {
		if r.Kind != "image" {
			return ports.FileContent{}, errors.ErrNotFound
		}
		typ = "image/jpeg"
	}
	if strings.HasPrefix(typ, "image/") {
		name = "成果." + strings.TrimPrefix(typ, "image/")
	}
	data, e := s.blobs.Read(ctx, fileID, variant, limit)
	if e != nil {
		return ports.FileContent{}, e
	}
	fresh, e := s.store.SharedRecord(ctx, a, id)
	if e != nil {
		return ports.FileContent{}, e
	}
	if fresh.File.ID != fileID {
		return ports.FileContent{}, errors.ErrNotFound
	}
	if e = authorizeShared(a, fresh); e != nil {
		return ports.FileContent{}, e
	}
	return ports.FileContent{Name: name, ContentType: typ, Data: data}, nil
}
func (s *ProjectService) Trash(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.TrashItem], error) {
	if e := personal(a); e != nil {
		return ports.Page[ports.TrashItem]{}, e
	}
	return s.store.Trash(ctx, a, p)
}
func (s *ProjectService) Restore(ctx context.Context, a domain.Actor, kind, id string, m ports.Mutation) error {
	if kind != "project" && kind != "artifact" && kind != "file" {
		return errors.ErrInvalidFieldValue
	}
	_, e := s.apply(ctx, a, ports.ContentCommand{Operation: "restore", Kind: kind, ID: id}, m, kind == "project")
	return e
}
func (s *ProjectService) RequestOrigin(ctx context.Context, a domain.Actor, id string) (ports.RequestProjectOrigin, error) {
	if e := personal(a); e != nil {
		return ports.RequestProjectOrigin{}, e
	}
	if !validRequestID(id) {
		return ports.RequestProjectOrigin{}, errors.ErrNotFound
	}
	return s.store.RequestOrigin(ctx, a, id)
}
