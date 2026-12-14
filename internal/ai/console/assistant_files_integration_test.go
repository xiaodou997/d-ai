package console

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/domain"
	workspaceLocal "xiaodou/dai/internal/ai/workspace/adapters/local"
	workspacePG "xiaodou/dai/internal/ai/workspace/adapters/postgres"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func TestAssistantOwnedTextFilesRecheckedBeforePaidAttempt(t *testing.T) {
	for _, scenario := range []string{"owned", "foreign", "deleted-while-queued", "deleted-before-upstream", "over-budget"} {
		t.Run(scenario, func(t *testing.T) {
			var library *workspaceapp.AssetService
			f := newAssistantFixture(t, func(f *assistantFixture) {
				blobs, err := workspaceLocal.NewAssetBlobs(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				library = workspaceapp.NewAssetService(workspacePG.NewAssetStore(f.pool), blobs, nil, workspaceapp.AssetLimits{})
				f.console.assetLibrary = library
			})
			ctx := t.Context()
			owner := f.actor
			if scenario == "foreign" {
				owner.UserID = "assistant-peer"
			}
			text := "PRIVATE OWNED REFERENCE"
			if scenario == "over-budget" {
				text = strings.Repeat("x", 12000)
			}
			file, err := library.Upload(ctx, owner, "notes.txt", "text/plain", []byte(text), ports.Mutation{IdempotencyKey: "file-upload"})
			if err != nil {
				t.Fatal(err)
			}
			if err = library.Process(ctx); err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(`{"content":"summarize","file_ids":[%q]}`, file.ID)
			path := "/runtime/v1/chat/sessions/" + f.session.ID + "/tasks"
			if scenario == "foreign" || scenario == "over-budget" {
				response := f.request("POST", path, "file-turn", body)
				expected := 404
				if scenario == "over-budget" {
					expected = 400
				}
				if response.Code != expected || f.replayer.count() != 0 {
					t.Fatalf("invalid input admitted: %d %s", response.Code, response.Body)
				}
				var count int
				if err = f.pool.QueryRow(ctx, `SELECT count(*) FROM ai_async_tasks`).Scan(&count); err != nil || count != 0 {
					t.Fatal("invalid file created task", count, err)
				}
				return
			}
			id := f.submit(t, "file-turn", body)
			if scenario == "deleted-while-queued" {
				if err = library.DeleteFile(ctx, owner, file.ID); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "deleted-before-upstream" {
				f.replayer.beforeCheck = func() {
					if err := library.DeleteFile(ctx, owner, file.ID); err != nil {
						t.Error(err)
					}
				}
			}
			f.start(t)
			task := f.wait(t, id)
			if scenario != "owned" {
				if task.Status != domain.TaskFailed || task.CallerCharge != 0 || f.replayer.count() != 0 {
					t.Fatal("removed file reached paid upstream", task.Status, task.CallerCharge, f.replayer.count())
				}
				return
			}
			if task.Status != domain.TaskCompleted || f.replayer.count() != 1 {
				t.Fatal("owned file failed", task.Status, f.replayer.count())
			}
			var payload struct{ Messages []consoleChatMessage }
			if err = json.Unmarshal(f.replayer.input(0).Body, &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload.Messages) != 2 || payload.Messages[0].Role != "system" || payload.Messages[1].Role != "user" || !strings.Contains(payload.Messages[1].Content, text) {
				t.Fatal("file not assembled as user data", payload)
			}
			if replay := f.submit(t, "file-turn", body); replay != id || f.replayer.count() != 1 {
				t.Fatal("duplicate file task", replay)
			}
		})
	}
}
