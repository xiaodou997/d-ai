package console

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/filestore"
	"xiaodou/dai/internal/ai/workspace/adapters/local"
	"xiaodou/dai/internal/ai/workspace/adapters/media"
	workspacePG "xiaodou/dai/internal/ai/workspace/adapters/postgres"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/auth"
)

func TestWorkspacePrivateImageRouteRejectsLegacyKeyAndOtherOwners(t *testing.T) {
	f := newAssistantFixture(t)
	ctx := t.Context()
	root := t.TempDir()
	files, e := filestore.New(f.pool, filestore.Config{StorageDir: filepath.Join(root, "files")})
	if e != nil {
		t.Fatal(e)
	}
	blobs, e := local.NewAssetBlobs(filepath.Join(root, "private"))
	if e != nil {
		t.Fatal(e)
	}
	f.console.assetLibrary = application.NewAssetService(workspacePG.NewAssetStore(f.pool), blobs, media.Source{Files: files}, application.AssetLimits{})
	task := uuid.NewString()
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_async_tasks(id,task_type,tenant_id,user_id,model_code,input_payload,status,expires_at) VALUES($1,'console.images.generation','assistant-tenant','assistant-user','model','{}','completed',now()+interval '1 day')`, task); e != nil {
		t.Fatal(e)
	}
	var original bytes.Buffer
	if e := png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	raw, e := files.NormalizeImageResponse(filestore.WithPrivateWebTask(ctx, task), []byte(`{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(original.Bytes())+`"}]}`), "url")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_async_tasks SET result_payload=$2 WHERE id=$1`, task, raw); e != nil {
		t.Fatal(e)
	}
	path := "/runtime/v1/images/tasks/" + task + "/assets/0/original"
	request := httptest.NewRequest("GET", path+"?key=old-known-key", nil)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, request)
	if w.Code != 401 {
		t.Fatal("capability bypass", w.Code)
	}
	w = f.request("GET", path, "", "")
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), original.Bytes()) || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(w.Code, w.Body, w.Header())
	}
	version := strings.Trim(w.Header().Get("ETag"), `"`)
	if len(version) != 64 {
		t.Fatalf("missing file version %q", version)
	}
	batch := fmt.Sprintf(`{"items":[{"task_id":%q,"index":0},{"task_id":%q,"index":1}]}`, task, task)
	check := func() []string {
		t.Helper()
		rec := f.request("POST", "/runtime/v1/images/preview-versions", "", batch)
		var out struct {
			Data []string `json:"data"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Data) != 2 {
			t.Fatal(rec.Code, rec.Body)
		}
		return out.Data
	}
	if v := check(); v[0] != version || v[1] != "" {
		t.Fatalf("preview versions = %v", v)
	}
	originalVerifier := f.console.tokenVerifier
	for _, role := range []int{3, 4, 2} {
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: uuid.NewString(), CredentialVersion: 1, UserType: role, TenantID: "assistant-tenant", UserID: "assistant-peer"}
		if role == 3 {
			claims.UserID = "assistant-tenant-admin"
		}
		f.console.tokenVerifier = workspaceAccessVerifier{claims}
		if role == 4 {
			if v := check(); v[0] != "" {
				t.Fatal("foreign preview approved", v)
			}
		}
		w = f.request("GET", path+"?key=old-known-key", "", "")
		if w.Code != 404 && w.Code != 403 {
			t.Fatal("other owner read", role, w.Code, w.Body)
		}
	}
	f.console.tokenVerifier = originalVerifier
	refs, err := filepath.Glob(filepath.Join(root, "files", "*"))
	if err != nil || len(refs) != 1 {
		t.Fatal(refs, err)
	}
	if err = os.Remove(refs[0]); err != nil {
		t.Fatal(err)
	}
	if v := check(); v[0] != "" {
		t.Fatal("deleted bytes still validated", v)
	}
	public, e := files.PublishBytes(ctx, original.Bytes(), "image/png")
	if e != nil {
		t.Fatal(e)
	}
	link, e := files.IssueURL(ctx, public.Ref)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `UPDATE file_assets SET private_web=true,web_task_id=$2 WHERE id=$1`, strings.TrimPrefix(public.Ref, "media://"), task); e != nil {
		t.Fatal(e)
	}
	// Old links are denied even if a link row survives migration/revocation.
	router := httptest.NewRecorder()
	req := httptest.NewRequest("GET", link.URL, nil)
	fileRouter := chi.NewRouter()
	files.Routes(fileRouter)
	fileRouter.ServeHTTP(router, req)
	if router.Code != 404 {
		t.Fatal("old file capability still serves", router.Code)
	}
}
