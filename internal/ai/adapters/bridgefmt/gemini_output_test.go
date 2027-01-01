package bridgefmt

import (
	"encoding/json"
	"strings"
	"testing"

	corebridge "xiaodou/dai/internal/ai/core/bridge"
)

func TestGeminiImageRelayKeepsFinalCandidates(t *testing.T) {
	const frame = `{"candidates":[{"index":0,"content":{"parts":[{"thought":true,"text":"private"},{"thought":true,"inlineData":{"mimeType":"image/png","data":"hidden"}},{"inlineData":{"mimeType":"image/png","data":"AQID"}},{"fileData":{"mimeType":"image/png","fileUri":"gs://fixture/final"}}]}},{"index":2,"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"AQID"}}]}}]}`
	raw := "data: " + frame + "\n\n"
	combined, err := aggregateGeminiImageStreamBody(nil, []byte(raw+raw))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(combined), "AQID") != 2 || strings.Count(string(combined), "gs://fixture/final") != 1 || !strings.Contains(string(combined), `"index":2`) {
		t.Fatalf("incorrect aggregation: %s", combined)
	}
	for _, body := range [][]byte{[]byte(frame), combined} {
		converted, err := buildOpenAIImageResponseFromGemini(corebridge.ResponseEnvelope{}, body)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Data []map[string]any `json:"data"`
		}
		if json.Unmarshal(converted, &doc) != nil || len(doc.Data) != 2 || strings.Contains(string(converted), "hidden") || strings.Contains(string(converted), "private") || strings.Contains(string(converted), "gs://") {
			t.Fatalf("unexpected output %s", converted)
		}
	}
}

func TestGeminiReferenceOnlyStreamIsNotAnInlineImage(t *testing.T) {
	const file = `{"candidates":[{"content":{"parts":[{"file_data":{"mime_type":"image/png","file_uri":"gs://fixture/final"}}]}}]}`
	combined, err := aggregateGeminiImageStreamBody(nil, []byte("data: "+file+"\n\n"))
	if err != nil || !strings.Contains(string(combined), "gs://fixture/final") {
		t.Fatalf("body=%s err=%v", combined, err)
	}
	if _, err := buildOpenAIImageResponseFromGemini(corebridge.ResponseEnvelope{}, combined); err == nil {
		t.Fatal("reference presented as delivered pixels")
	}
}
