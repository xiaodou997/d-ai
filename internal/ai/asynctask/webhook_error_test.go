package asynctask

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"go.uber.org/zap"
	"xiaodou/dai/internal/ai/domain"
)

func TestWebhookErrorTextIsBoundedDatabaseText(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"plain 中文", "plain 中文"},
		{strings.Repeat("a", 1020) + "🚀!", strings.Repeat("a", 1020) + "🚀"},
		{strings.Repeat("中", 360), strings.Repeat("中", 341) + "?"},
		{"bad\xff\x00ok", "bad??ok"},
	} {
		got := webhookErrorText(test.input)
		if got != test.want || len(got) > 1024 || !utf8.ValidString(got) {
			t.Fatalf("stored error: %q", got)
		}
	}
}

func TestLongWebhookFailureReleasesLeaseAndKeepsTaskComplete(t *testing.T) {
	s, pool := openStore(t, 2)
	ctx := context.Background()
	id := seedTask(t, s, "tenant-a", func(r *insertRecord) { r.WebhookURL = "https://example.invalid/task-events" })
	task, ok, err := s.claim(ctx, []string{probeType}, 10, "task-worker", claimLease)
	if err != nil || !ok {
		t.Fatalf("claim task: %v ok=%v", err, ok)
	}
	if done, err := s.complete(ctx, task.ID, "task-worker", Result{Status: domain.TaskCompleted, Output: []byte("{}")}); err != nil || !done {
		t.Fatalf("complete task: %v ok=%v", err, done)
	}
	d, ok, err := s.claimDelivery(ctx, "delivery-worker", claimLease)
	if err != nil || !ok {
		t.Fatalf("claim delivery: %v ok=%v", err, ok)
	}
	e := &Engine{store: s, logger: zap.NewNop(), workerID: "delivery-worker"}
	e.finishWebhookDelivery(ctx, d, classifyWebhookResult(1, 5, 0, errors.New(strings.Repeat("中", 360))))
	var ds, ts, msg string
	var released bool
	if err = pool.QueryRow(ctx, `SELECT d.status,t.status,d.last_error, d.worker_id IS NULL AND d.lease_expires_at IS NULL AND d.available_at > now()
 FROM ai_async_task_deliveries d JOIN ai_async_tasks t ON t.id=d.task_id WHERE d.task_id=$1::uuid`, id).Scan(&ds, &ts, &msg, &released); err != nil {
		t.Fatal(err)
	}
	if ds != "pending" || ts != "completed" || !released || !utf8.ValidString(msg) || len(msg) > 1024 {
		t.Fatalf("delivery=%s task=%s released=%t bytes=%d", ds, ts, released, len(msg))
	}
}
