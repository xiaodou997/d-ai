package serving

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRedactedDiagnosticTruncatesAtRuneBoundary(t *testing.T) {
	got := RedactInternalErrorDetail(strings.Repeat("中", internalErrorDetailMaxLen/3+1))
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "...[truncated]") {
		t.Fatal("invalid or unmarked diagnostic")
	}
}
