package console

import (
	"context"
	"errors"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/asynctask"
)

type recordingConsoleTaskAssets struct {
	taskID string
	err    error
}

func (a *recordingConsoleTaskAssets) DeleteTaskAssets(taskID string) (int, error) {
	a.taskID = taskID
	return 2, a.err
}

func TestConsoleImageTaskHandlerRemovesAssetsOnExpire(t *testing.T) {
	t.Parallel()

	assets := &recordingConsoleTaskAssets{}
	handler := &consoleImageTaskHandler{assets: assets}
	if err := handler.OnExpire(context.Background(), asynctask.Task{ID: "task-1"}); err != nil {
		t.Fatalf("OnExpire: %v", err)
	}
	if assets.taskID != "task-1" {
		t.Fatalf("deleted task id = %q, want task-1", assets.taskID)
	}
}

func TestConsoleImageTaskHandlerPropagatesAssetCleanupFailure(t *testing.T) {
	t.Parallel()

	want := errors.New("storage unavailable")
	handler := &consoleImageTaskHandler{assets: &recordingConsoleTaskAssets{err: want}}
	if err := handler.OnExpire(context.Background(), asynctask.Task{ID: "task-1"}); !errors.Is(err, want) {
		t.Fatalf("OnExpire error = %v, want %v", err, want)
	}
}

func TestConsoleImageTaskRetentionIsReadAtSubmission(t *testing.T) {
	ttl := 12 * time.Hour
	h := consoleImageTaskHandler{resolver: stubConsoleImageTaskResolver{}, ttl: func(context.Context) (time.Duration, error) { return ttl, nil }}
	first, e := h.Prepare(t.Context(), asynctask.Submission{})
	if e != nil || first.TTL != 12*time.Hour {
		t.Fatal(first, e)
	}
	ttl = time.Hour
	next, e := h.Prepare(t.Context(), asynctask.Submission{})
	if e != nil || next.TTL != time.Hour || first.TTL != 12*time.Hour {
		t.Fatal(first, next, e)
	}
	h.ttl = func(context.Context) (time.Duration, error) { return 0, errors.New("settings unavailable") }
	if _, e = h.Prepare(t.Context(), asynctask.Submission{}); e == nil {
		t.Fatal("submission ignored unavailable retention policy")
	}
}
