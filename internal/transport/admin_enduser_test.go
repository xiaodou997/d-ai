package transport

import (
	"context"
	"testing"

	"xiaodou/dai/internal/auth"
	userports "xiaodou/dai/internal/user/ports"
)

func TestNormalizedOptionalText(t *testing.T) {
	t.Run("omitted", func(t *testing.T) {
		set, value := normalizedOptionalText(nil)
		if set || value != "" {
			t.Fatalf("expected omitted value, got set=%v value=%q", set, value)
		}
	})

	t.Run("trimmed", func(t *testing.T) {
		input := "  tenant note  "
		set, value := normalizedOptionalText(&input)
		if !set || value != "tenant note" {
			t.Fatalf("expected trimmed value, got set=%v value=%q", set, value)
		}
	})

	t.Run("explicit empty", func(t *testing.T) {
		input := "   "
		set, value := normalizedOptionalText(&input)
		if !set || value != "" {
			t.Fatalf("expected explicit empty value, got set=%v value=%q", set, value)
		}
	})
}

func TestAdminEndUserMutationScopeUsesActorClaims(t *testing.T) {
	if got := adminEndUserTenantScope(auth.NewActor("admin", "", int(auth.UserTypePlatformAdmin))); got != "" {
		t.Fatalf("platform admin scope = %q, want global scope", got)
	}
	if got := adminEndUserTenantScope(auth.NewActor("tenant-user", "tenant-a", int(auth.UserTypeTenant))); got != "tenant-a" {
		t.Fatalf("tenant scope = %q, want tenant-a", got)
	}
}

type exactEndUserReader struct {
	filter userports.AdminEndUserListFilter
}

func (r *exactEndUserReader) ListEndUsers(_ context.Context, filter userports.AdminEndUserListFilter) (userports.AdminEndUserPage, error) {
	r.filter = filter
	return userports.AdminEndUserPage{Page: filter.Page, Size: filter.Size}, nil
}

func TestEndUserLookupIncludesActorScopeAndExactID(t *testing.T) {
	reader := &exactEndUserReader{}
	handler := &adminHandlers{endUserRepo: reader}
	for _, tc := range []struct {
		role  int
		scope string
	}{{3, "tenant-1"}, {2, "selected-tenant"}, {1, "selected-tenant"}} {
		_, err := handler.listEndUsers(accountClaims(tc.role), &listEndUsersInput{
			UserID: "exact-account", TenantID: "selected-tenant", Page: 1, Size: 1,
		})
		if err != nil || reader.filter.TenantID != tc.scope || reader.filter.UserID != "exact-account" || reader.filter.Size != 1 {
			t.Fatalf("role %d filter = %#v, err = %v", tc.role, reader.filter, err)
		}
	}
}
