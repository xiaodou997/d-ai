package postgres

import (
	"testing"

	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
)

func TestCodexCatalogHonorsBoundGroupRoutesAndAliases(t *testing.T) {
	pool, ctx := openWorkspaceRepoTestPool(t)
	book, group, account := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO ai_price_book_entries(price_book_id,model_code,capability_type,token_price_tiers) VALUES ($1,'public-model','chat','[{"input_per_token":0.01,"output_per_token":0.02}]')`, book)
	exec(`INSERT INTO ai_groups(id,tenant_id,name,retail_price_book_id,user_default_visible,allow_protocol_conversion) VALUES ($1,'tenant-a','codex',$2,false,false)`, group, book)
	exec(`INSERT INTO ai_upstream_accounts(id,name,tenant_display_name,api_key_ciphertext,tenant_access_mode,price_book_id,status) VALUES ($1,'target','target','x','public',$2,'active')`, account, book)
	exec(`INSERT INTO ai_upstream_account_endpoints(account_id,api_format,base_url) VALUES ($1,'openai_responses','https://example.test')`, account)
	exec(`INSERT INTO ai_group_targets(group_id,target_kind,target_id) VALUES ($1,'direct_upstream',$2)`, group, account)
	exec(`INSERT INTO ai_upstream_models(upstream_kind,upstream_id,model_code,capability_type,upstream_model_name,config_json) VALUES ('direct_upstream',$1,'public-model','chat','private-upstream-name','{"codex":{"context_window":48000,"image_input":"text_image"}}')`, account)
	exec(`INSERT INTO ai_group_model_dispatch_rules(group_id,client_surface,match_type,match_value,target_model_code,priority) VALUES ($1,'openai_responses','exact','assistant','public-model',1)`, group)
	c := NewCodexCatalog(NewGroupAccessReader(pool), NewRouteInspector(pool), NewCommercialRepo(nil, pool), nil)
	subject := identity.Subject{TenantID: "tenant-a", GroupID: group, AllowedModels: []string{"public-model"}}
	list := func() []domain.CodexCatalogEntry {
		t.Helper()
		entries, err := c.ListCodexModels(ctx, subject)
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}
	if got := list(); len(got) != 2 || got[0].Slug != "assistant" || got[1].Slug != "public-model" || got[0].Limits.ContextWindow != 48000 || !got[0].Limits.ImageInput {
		t.Fatalf("unexpected catalog %+v", got)
	}
	subject.AllowedModels = []string{"other"}
	if got := list(); len(got) != 0 {
		t.Fatalf("denied model or alias returned: %+v", got)
	}
	subject.AllowedModels = nil
	subject.TenantID = "tenant-b"
	if got := list(); len(got) != 0 {
		t.Fatalf("cross-tenant catalog: %+v", got)
	}
	subject.TenantID = "tenant-a"
	subject.UserID = "unbound-user"
	if got := list(); len(got) != 0 {
		t.Fatalf("private group: %+v", got)
	}
	subject.UserID = ""
	exec(`UPDATE ai_upstream_account_endpoints SET api_format='anthropic_messages' WHERE account_id=$1`, account)
	if got := list(); len(got) != 0 {
		t.Fatalf("wrong protocol returned: %+v", got)
	}
}
