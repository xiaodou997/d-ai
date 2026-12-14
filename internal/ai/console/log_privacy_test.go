package console

import (
	"errors"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"testing"
)

func TestConsoleLogsExcludePrivateErrorsAndBodies(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)
	logger.Warn("operation failed", consoleLogFields(t.Context(), zap.Error(errors.New("private sentinel")), zap.Any("error", map[string]string{"prompt": "private sentinel"}), zap.String("body", "private sentinel"), zap.Int("http_status", 500))...)
	fields := logs.All()[0].ContextMap()
	for _, key := range []string{"error", "body"} {
		if _, ok := fields[key]; ok {
			t.Fatal("private field logged", key)
		}
	}
	if fields["http_status"] != int64(500) {
		t.Fatal("missing metadata", fields)
	}
}
