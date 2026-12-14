package application

import (
	"errors"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
)

var (
	owner    = domain.Actor{UserID: "user-a", TenantID: "tenant-a", Role: domain.RoleCustomer}
	peer     = domain.Actor{UserID: "user-b", TenantID: "tenant-a", Role: domain.RoleCustomer}
	outsider = domain.Actor{UserID: "user-c", TenantID: "tenant-b", Role: domain.RoleCustomer}
	tenant   = domain.Actor{UserID: "tenant-account", TenantID: "tenant-a", Role: domain.RoleTenant}
	admin    = domain.Actor{UserID: "admin-a", Role: domain.RolePlatformAdmin}
	super    = domain.Actor{UserID: "admin-root", Role: domain.RoleSuperAdmin}
	instant  = time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
)

func privateResource(kind domain.ResourceKind, id string) domain.Resource {
	return domain.Resource{ID: id, Kind: kind, Owner: domain.Ownership{Scope: identity.ScopeUser, TenantID: owner.TenantID, UserID: owner.UserID}, State: domain.StateActive}
}

func TestPrivateContentDoesNotInheritAccountAdministration(t *testing.T) {
	for _, kind := range []domain.ResourceKind{domain.KindAssistant, domain.KindAssistantVersion, domain.KindProject, domain.KindThread, domain.KindArtifact, domain.KindFile, domain.KindArtifactGrant, domain.KindDiagnosticGrant} {
		for _, action := range []Action{ActionRead, ActionManage} {
			t.Run(string(kind)+"/"+string(action), func(t *testing.T) {
				resource := privateResource(kind, "private-resource")
				if err := AuthorizeOwned(owner, action, resource); err != nil {
					t.Fatal(err)
				}
				for _, actor := range []domain.Actor{peer, outsider, tenant, admin, super} {
					if err := AuthorizeOwned(actor, action, resource); !errors.Is(err, aierrors.ErrNotFound) {
						t.Fatalf("actor %+v read private %s: %v", actor, kind, err)
					}
				}
			})
		}
	}
}

func TestCreationScopeComesOnlyFromValidActor(t *testing.T) {
	cases := []struct {
		actor   domain.Actor
		scope   identity.Scope
		allowed bool
	}{
		{owner, identity.ScopeUser, true}, {owner, identity.ScopeTenant, false}, {owner, identity.ScopePlatform, false},
		{tenant, identity.ScopeTenant, true}, {tenant, identity.ScopeUser, false},
		{admin, identity.ScopePlatform, true}, {admin, identity.ScopeUser, false}, {super, identity.ScopePlatform, true},
		{domain.Actor{}, identity.ScopeUser, false},
		{domain.Actor{UserID: "x", TenantID: "a", Role: 260}, identity.ScopeUser, false},
		{domain.Actor{UserID: "x", TenantID: "a", Role: domain.RolePlatformAdmin}, identity.ScopePlatform, false},
		{domain.Actor{UserID: "x", TenantID: " ", Role: domain.RoleCustomer}, identity.ScopeUser, false},
		{domain.Actor{UserID: " ", TenantID: "a", Role: domain.RoleCustomer}, identity.ScopeUser, false},
		{domain.Actor{UserID: "admin", TenantID: "a", Role: domain.RoleTenant, Delegated: true}, identity.ScopeTenant, false},
	}
	for _, tc := range cases {
		got, err := CreationOwner(tc.actor, domain.KindAssistant, tc.scope)
		if (err == nil) != tc.allowed {
			t.Fatalf("%+v -> %s: owner %+v err %v", tc.actor, tc.scope, got, err)
		}
		if tc.allowed && !got.OwnedBy(tc.actor) {
			t.Fatalf("created owner %+v is not owned by %+v", got, tc.actor)
		}
	}
	for _, actor := range []domain.Actor{admin, super, tenant} {
		if _, err := CreationOwner(actor, domain.KindProject, identity.ScopeUser); !errors.Is(err, aierrors.ErrForbidden) {
			t.Fatalf("non-customer project: %v", err)
		}
	}
}

func TestOwnershipRejectsMalformedAndDeletedResources(t *testing.T) {
	for _, mutate := range []func(*domain.Resource){
		func(r *domain.Resource) { r.Owner.UserID = "" },
		func(r *domain.Resource) { r.Owner.TenantID = "" },
		func(r *domain.Resource) { r.Owner.Scope = identity.ScopeTenant },
		func(r *domain.Resource) { r.Owner.Scope = identity.ScopePlatform },
		func(r *domain.Resource) { r.State = "" },
		func(r *domain.Resource) { r.State = domain.StateDeleted },
		func(r *domain.Resource) { r.ID = "" },
		func(r *domain.Resource) { r.Kind = "unknown" },
	} {
		r := privateResource(domain.KindProject, "p")
		mutate(&r)
		if err := AuthorizeOwned(owner, ActionRead, r); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatalf("malformed/deleted resource %+v: %v", r, err)
		}
	}
	r := privateResource(domain.KindProject, "p")
	r.State = domain.StateDeleted
	if err := AuthorizeOwned(owner, ActionRestore, r); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeOwned(peer, ActionRestore, r); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
	if err := AuthorizeOwned(owner, ActionManage, r); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
	r.State = domain.StateActive
	if err := AuthorizeOwned(owner, ActionShare, r); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("project must not grant all its contents")
	}
	if err := AuthorizeOwned(owner, "unknown", r); !errors.Is(err, aierrors.ErrForbidden) {
		t.Fatal(err)
	}
}

func officialAssistant() (domain.Assistant, domain.AssistantVersion, domain.OfficialAccess) {
	a := domain.Assistant{Resource: domain.Resource{ID: "official", Kind: domain.KindAssistant, Owner: domain.Ownership{Scope: identity.ScopePlatform}, State: domain.StateActive}, CurrentVersionID: "v2", Audience: domain.AudienceSelectedTenants}
	v := domain.AssistantVersion{ID: "v1", AssistantID: a.ID, Number: 1}
	g := domain.OfficialAccess{AssistantID: a.ID, TenantID: owner.TenantID, Granted: true, Enabled: true, AcceptedVersionID: v.ID}
	return a, v, g
}

func TestOfficialAssistantRequiresCurrentTenantConsentAndPinnedVersion(t *testing.T) {
	a, v, g := officialAssistant()
	if err := AuthorizeAssistantUse(owner, a, v, g); err != nil {
		t.Fatal("accepted v1 must remain usable after v2 is published:", err)
	}
	for _, actor := range []domain.Actor{outsider, admin, super} {
		if err := AuthorizeAssistantUse(actor, a, v, g); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatal(err)
		}
	}
	mutations := []func(*domain.Assistant, *domain.AssistantVersion, *domain.OfficialAccess){
		func(a *domain.Assistant, _ *domain.AssistantVersion, _ *domain.OfficialAccess) {
			a.State = domain.StateDisabled
		},
		func(a *domain.Assistant, _ *domain.AssistantVersion, _ *domain.OfficialAccess) {
			a.Audience = domain.AudiencePrivate
		},
		func(_ *domain.Assistant, v *domain.AssistantVersion, _ *domain.OfficialAccess) { v.ID = "v2" },
		func(_ *domain.Assistant, v *domain.AssistantVersion, _ *domain.OfficialAccess) {
			v.AssistantID = "other"
		},
		func(_ *domain.Assistant, v *domain.AssistantVersion, _ *domain.OfficialAccess) {
			v.RevokedAt = &instant
		},
		func(_ *domain.Assistant, _ *domain.AssistantVersion, g *domain.OfficialAccess) { g.Enabled = false },
		func(_ *domain.Assistant, _ *domain.AssistantVersion, g *domain.OfficialAccess) { g.Granted = false },
		func(_ *domain.Assistant, _ *domain.AssistantVersion, g *domain.OfficialAccess) {
			g.AssistantID = "other"
		},
		func(_ *domain.Assistant, _ *domain.AssistantVersion, g *domain.OfficialAccess) {
			g.TenantID = outsider.TenantID
		},
	}
	for i, mutate := range mutations {
		a, v, g := officialAssistant()
		mutate(&a, &v, &g)
		if err := AuthorizeAssistantUse(owner, a, v, g); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatalf("mutation %d: %v", i, err)
		}
	}
	a.Audience = domain.AudienceAllTenants
	g.Granted = false
	if err := AuthorizeAssistantUse(owner, a, v, g); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeAssistantUse(owner, a, v, domain.OfficialAccess{}); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("global publication must not imply enablement")
	}
}

func TestUseAndDefinitionPermissionsAreSeparate(t *testing.T) {
	a, v, g := officialAssistant()
	foreignVersion := v
	foreignVersion.AssistantID = "someone-else"
	if err := AuthorizeAssistantDefinition(admin, a, foreignVersion, g); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("maintainer must not substitute a version from another assistant")
	}
	if err := AuthorizeAssistantDefinition(owner, a, v, g); !errors.Is(err, aierrors.ErrForbidden) {
		t.Fatal(err)
	}
	a.AllowCopy = true
	if err := AuthorizeAssistantDefinition(owner, a, v, g); err != nil {
		t.Fatal(err)
	}
	a.State = domain.StateDisabled
	if err := AuthorizeAssistantDefinition(owner, a, v, g); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
	if err := AuthorizeAssistantDefinition(admin, a, v, g); err != nil {
		t.Fatal("maintainer must be able to edit disabled draft:", err)
	}
	a.Resource = privateResource(domain.KindAssistant, "private")
	a.CurrentVersionID = "v1"
	a.Audience = domain.AudiencePrivate
	v.AssistantID = a.ID
	if err := AuthorizeAssistantUse(owner, a, v, g); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeAssistantDefinition(peer, a, v, g); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("copy license must not publish a private assistant")
	}
	a.Owner = domain.Ownership{Scope: identity.ScopeTenant, TenantID: tenant.TenantID}
	a.Audience = domain.AudienceTenant
	if err := AuthorizeAssistantUse(peer, a, v, g); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeAssistantUse(outsider, a, v, g); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
	if err := AuthorizeAssistantDefinition(admin, a, v, g); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("platform cannot export tenant config")
	}
}

func artifactGrant() domain.ArtifactGrant {
	return domain.ArtifactGrant{ID: "grant", ArtifactID: "result-v1", OriginProjectID: "p", TenantID: owner.TenantID, GrantorUserID: owner.UserID, GranteeUserID: peer.UserID, CreatedAt: instant.Add(-time.Minute), ExpiresAt: instant.Add(time.Hour)}
}

func TestArtifactGrantIsExactReadOnlyAndExpires(t *testing.T) {
	r := privateResource(domain.KindArtifact, "result-v1")
	g := artifactGrant()
	if err := AuthorizeArtifactRead(peer, r, g, instant); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []domain.Actor{outsider, tenant, admin, super} {
		if err := AuthorizeArtifactRead(actor, r, g, instant); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatal(err)
		}
	}
	for _, action := range []Action{ActionManage, ActionShare} {
		if err := AuthorizeOwned(peer, action, r); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatal("grant cannot edit or reshare")
		}
	}
	for _, mutate := range []func(*domain.ArtifactGrant){
		func(g *domain.ArtifactGrant) { g.ID = "" },
		func(g *domain.ArtifactGrant) { g.ArtifactID = "result-v2" },
		func(g *domain.ArtifactGrant) { g.TenantID = outsider.TenantID },
		func(g *domain.ArtifactGrant) { g.GrantorUserID = peer.UserID },
		func(g *domain.ArtifactGrant) { g.GranteeUserID = owner.UserID },
		func(g *domain.ArtifactGrant) { g.ExpiresAt = instant },
		func(g *domain.ArtifactGrant) { g.CreatedAt = instant.Add(time.Second) },
		func(g *domain.ArtifactGrant) { g.RevokedAt = &instant },
	} {
		g := artifactGrant()
		mutate(&g)
		if err := AuthorizeArtifactRead(peer, r, g, instant); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatalf("invalid grant %+v: %v", g, err)
		}
	}
	r.State = domain.StateDeleted
	if err := AuthorizeArtifactRead(peer, r, g, instant); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestFileAccessRequiresAttachmentToTheGrantedVersion(t *testing.T) {
	f := privateResource(domain.KindFile, "file")
	r := privateResource(domain.KindArtifact, "result-v1")
	g := artifactGrant()
	link := domain.Attachment{ArtifactID: r.ID, FileID: f.ID}
	if err := AuthorizeFileRead(peer, f, r, link, g, instant); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeFileRead(owner, f, domain.Resource{}, domain.Attachment{}, domain.ArtifactGrant{}, instant); err != nil {
		t.Fatal(err)
	}
	link.FileID = "other-file"
	if err := AuthorizeFileRead(peer, f, r, link, g, instant); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
	link.FileID = f.ID
	link.ArtifactID = "result-v2"
	if err := AuthorizeFileRead(peer, f, r, link, g, instant); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
	link.ArtifactID = r.ID
	f.Owner.UserID = "someone-else"
	if err := AuthorizeFileRead(peer, f, r, link, g, instant); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestDiagnosticGrantDoesNotConferGeneralAdminContentAccess(t *testing.T) {
	r := privateResource(domain.KindThread, "thread")
	g := domain.DiagnosticGrant{ID: "d", Owner: r.Owner, TargetKind: r.Kind, TargetID: r.ID, GranteeAdminID: admin.UserID, Purpose: "investigate request", CreatedAt: instant.Add(-time.Minute), ExpiresAt: instant.Add(29 * time.Minute)}
	if err := AuthorizeDiagnostic(admin, r, g, instant); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeDiagnostic(super, r, g, instant); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("grant to admin must not admit superadmin")
	}
	if err := AuthorizeOwned(admin, ActionRead, r); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("debug grant must not affect normal reads")
	}
	for _, mutate := range []func(*domain.DiagnosticGrant){
		func(g *domain.DiagnosticGrant) { g.TargetID = "other" },
		func(g *domain.DiagnosticGrant) { g.TargetKind = domain.KindFile },
		func(g *domain.DiagnosticGrant) { g.Owner.UserID = peer.UserID },
		func(g *domain.DiagnosticGrant) { g.Purpose = "" },
		func(g *domain.DiagnosticGrant) { g.ExpiresAt = instant },
		func(g *domain.DiagnosticGrant) { g.ExpiresAt = g.CreatedAt.Add(time.Hour + time.Second) },
		func(g *domain.DiagnosticGrant) { g.RevokedAt = &instant },
	} {
		changed := g
		mutate(&changed)
		if err := AuthorizeDiagnostic(admin, r, changed, instant); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatalf("invalid diagnostic %+v: %v", changed, err)
		}
	}
}

func TestAnonymousActorCannotUseAnyContentAccessPath(t *testing.T) {
	a, v, g := officialAssistant()
	r := privateResource(domain.KindArtifact, "result-v1")
	f := privateResource(domain.KindFile, "file")
	checks := []error{
		AuthorizeOwned(domain.Actor{}, ActionRead, r),
		AuthorizeAssistantUse(domain.Actor{}, a, v, g),
		AuthorizeAssistantDefinition(domain.Actor{}, a, v, g),
		AuthorizeArtifactRead(domain.Actor{}, r, artifactGrant(), instant),
		AuthorizeFileRead(domain.Actor{}, f, r, domain.Attachment{ArtifactID: r.ID, FileID: f.ID}, artifactGrant(), instant),
		AuthorizeDiagnostic(domain.Actor{}, r, domain.DiagnosticGrant{}, instant),
	}
	for _, err := range checks {
		if !errors.Is(err, aierrors.ErrForbidden) {
			t.Fatalf("anonymous path: %v", err)
		}
	}
}
