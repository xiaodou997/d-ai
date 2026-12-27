package postgres

import (
	"context"
	"errors"
	"testing"

	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/dbtest"
)

func TestAccountRepoDeleteAccountCleansBindings(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2})
	if err != nil {
		t.Skipf("database unavailable: %v", err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	repo := NewAccountRepo(dbgen.New(pool), pool)

	const (
		accountID = "11111111-1111-1111-1111-111111111111"
		groupID   = "33333333-3333-3333-3333-333333333333"
	)

	if _, err := pool.Exec(ctx, `INSERT INTO ai_groups (id, tenant_id, name, retail_price_book_id)
		VALUES ($1::uuid, 'tenant-1', 'group-1', gen_random_uuid())`, groupID); err != nil {
		t.Fatalf("insert group: %v", err)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO ai_upstream_accounts (id, name, tenant_display_name, api_key_ciphertext, status)
		VALUES ($1::uuid, 'account-1', 'Account 1', 'test-cipher', 'disabled')
	`, accountID); err != nil {
		t.Fatalf("insert upstream account: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ai_upstream_account_endpoints (id, account_id, api_format, base_url)
		VALUES ('55555555-5555-5555-5555-555555555555'::uuid, $1::uuid, 'openai_responses', 'https://example.test')
	`, accountID); err != nil {
		t.Fatalf("insert upstream endpoint: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ai_group_targets (id, group_id, target_kind, target_id)
		VALUES (
			'22222222-2222-2222-2222-222222222222'::uuid,
				$2::uuid,
				'direct_upstream',
				$1::uuid
			)
	`, accountID, groupID); err != nil {
		t.Fatalf("insert group target: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ai_upstream_models (id, upstream_kind, upstream_id, model_code, capability_type, upstream_model_name)
		VALUES (
			'44444444-4444-4444-4444-444444444444'::uuid,
			'direct_upstream',
			$1::uuid, 'model-1', 'chat', 'upstream-1'
		)
	`, accountID); err != nil {
		t.Fatalf("insert upstream model binding: %v", err)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO ai_upstream_resource_tenant_policies (resource_kind, resource_id, tenant_id, access_granted)
		VALUES ('direct_upstream', $1::uuid, 'tenant-1', true)
	`, accountID); err != nil {
		t.Fatalf("insert account policy: %v", err)
	}

	if err := repo.DeleteAccount(ctx, accountID); err != nil {
		t.Fatalf("DeleteAccount() error = %v", err)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_upstream_resource_tenant_policies WHERE resource_kind = 'direct_upstream' AND resource_id = $1::uuid`, accountID).Scan(&count); err != nil {
		t.Fatalf("count tenant policies: %v", err)
	}
	if count != 0 {
		t.Fatalf("tenant policy rows = %d, want 0", count)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_upstream_accounts WHERE id = $1::uuid`, accountID).Scan(&count); err != nil {
		t.Fatalf("count upstream accounts: %v", err)
	}
	if count != 0 {
		t.Fatalf("upstream account rows = %d, want 0", count)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_group_targets WHERE target_kind = 'direct_upstream' AND target_id = $1::uuid`, accountID).Scan(&count); err != nil {
		t.Fatalf("count group targets: %v", err)
	}
	if count != 0 {
		t.Fatalf("group target rows = %d, want 0", count)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_upstream_models WHERE upstream_kind = 'direct_upstream' AND upstream_id = $1::uuid`, accountID).Scan(&count); err != nil {
		t.Fatalf("count upstream models: %v", err)
	}
	if count != 0 {
		t.Fatalf("upstream model rows = %d, want 0", count)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_upstream_account_endpoints WHERE account_id = $1::uuid`, accountID).Scan(&count); err != nil {
		t.Fatalf("count upstream endpoints: %v", err)
	}
	if count != 0 {
		t.Fatalf("upstream endpoint rows = %d, want 0", count)
	}
}

func TestAccountSecretFromRowMapsManagementFields(t *testing.T) {
	row := dbgen.AiUpstreamAccount{
		ApiKeyCiphertext:  "ciphertext",
		TenantDisplayName: "Shared Claude",
		TenantAccessMode:  "allow_all",
		Status:            "active",
	}

	got := accountSecretFromRow(row)
	if got.Ciphertext != row.ApiKeyCiphertext {
		t.Fatalf("secret transport fields = %#v", got)
	}
	if got.TenantDisplayName != row.TenantDisplayName || got.TenantAccessMode != row.TenantAccessMode || got.Status != row.Status {
		t.Fatalf("secret account metadata = %#v", got)
	}
}

func TestAccountRepoSerializesEndpointAvailabilityInvariant(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 4})
	if err != nil {
		t.Skipf("open endpoint invariant test pool: %v", err)
	}
	defer func() { _ = cleanup(ctx) }()
	repo := NewAccountRepo(NewQueries(pool), pool)

	const (
		deleteAccountID   = "71000000-0000-0000-0000-000000000001"
		deleteActiveID    = "71000000-0000-0000-0000-000000000002"
		raceAccountID     = "72000000-0000-0000-0000-000000000001"
		raceFirstID       = "72000000-0000-0000-0000-000000000002"
		activateAccountID = "73000000-0000-0000-0000-000000000001"
	)
	if _, err := pool.Exec(ctx, `
		INSERT INTO ai_upstream_accounts (id, name, tenant_display_name, api_key_ciphertext, status)
		VALUES
			($1::uuid, 'delete-invariant', 'Delete Invariant', 'cipher', 'active'),
			($2::uuid, 'race-invariant', 'Race Invariant', 'cipher', 'disabled'),
			($3::uuid, 'activate-invariant', 'Activate Invariant', 'cipher', 'disabled')
	`, deleteAccountID, raceAccountID, activateAccountID); err != nil {
		t.Fatalf("seed endpoint invariant accounts: %v", err)
	}
	if _, err := pool.Exec(ctx, `
        INSERT INTO ai_upstream_account_endpoints (id, account_id, api_format, base_url, status)
        VALUES ($2::uuid, $1::uuid, 'openai_responses', 'https://example.test', 'active'),
               ($4::uuid, $3::uuid, 'openai_responses', 'https://example.test', 'active'),
               (gen_random_uuid(), $5::uuid, 'openai_responses', 'https://example.test', 'active')
    `, deleteAccountID, deleteActiveID, raceAccountID, raceFirstID, activateAccountID); err != nil {
		t.Fatalf("seed endpoint invariant endpoints: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ai_upstream_models (upstream_kind, upstream_id, model_code, capability_type, upstream_model_name, status)
		VALUES ('direct_upstream', $1::uuid, 'image-model', 'image', 'image-model', 'active')
	`, activateAccountID); err != nil {
		t.Fatalf("seed endpoint invariant model: %v", err)
	}

	if err := repo.DeleteEndpoint(ctx, deleteAccountID, deleteActiveID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("DeleteEndpoint(last active) error = %v, want validation", err)
	}

	results := make(chan error, 2)
	go func() {
		_, err := repo.UpdateAccountStatus(ctx, raceAccountID, domain.UpstreamAccountStatusActive)
		results <- err
	}()
	go func() {
		_, err := repo.UpdateEndpoint(ctx, raceAccountID, raceFirstID, domain.UpstreamAccountEndpointWrite{
			APIFormat: domain.ProtocolOpenAIResponses, BaseURL: "https://example.test",
			AuthScheme: domain.EndpointAuthFormatDefault, ExtraHeaders: []byte(`{}`), Status: domain.EndpointStatusDisabled,
		})
		results <- err
	}()
	var succeeded, rejected int
	for range 2 {
		if err := <-results; err == nil {
			succeeded++
		} else if errors.Is(err, domain.ErrValidation) {
			rejected++
		} else {
			t.Fatalf("concurrent UpdateEndpoint() error = %v", err)
		}
	}
	if succeeded != 1 || rejected != 1 {
		t.Fatalf("concurrent endpoint updates succeeded/rejected = %d/%d, want 1/1", succeeded, rejected)
	}
	var unsafe int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_upstream_accounts a
        JOIN ai_upstream_account_endpoints e ON e.account_id=a.id
        WHERE a.id=$1 AND a.status='active' AND e.status<>'active'`, raceAccountID).Scan(&unsafe); err != nil {
		t.Fatal(err)
	}
	if unsafe != 0 {
		t.Fatal("concurrent updates left an active account with a disabled endpoint")
	}
	if _, err := repo.UpdateAccountStatus(ctx, activateAccountID, domain.UpstreamAccountStatusActive); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("UpdateAccountStatus(incompatible bindings) error = %v, want validation", err)
	}
}
