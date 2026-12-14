package application

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPresentationSamplesAndUnsafeProjects(t *testing.T) {
	for _, name := range []string{"blueprint", "editorial", "business"} {
		raw, e := os.ReadFile("../../../../apps/portal/public/presentation-samples/" + name + ".json")
		if e != nil {
			t.Fatal(e)
		}
		valid, e := ValidatePresentation(string(raw))
		if e != nil || valid.Pages != 3 {
			t.Fatal(name, e)
		}
		var d map[string]any
		_ = json.Unmarshal(raw, &d)
		slides := d["slides"].([]any)
		elements := slides[0].(map[string]any)["elements"].([]any)
		el := elements[0].(map[string]any)
		for _, bad := range []map[string]any{{"type": "video"}, {"type": "text", "content": "<img src=x onerror=alert(1)>"}, {"type": "text", "content": "<p style=\"background:url(https://example.test)\">bad</p>"}, {"type": "image", "src": "data:image/svg+xml;base64,PHN2Zz4="}, {"left": 10001}} {
			copy := map[string]any{}
			for k, v := range el {
				copy[k] = v
			}
			for k, v := range bad {
				el[k] = v
			}
			b, _ := json.Marshal(d)
			if _, e = ValidatePresentation(string(b)); e == nil {
				t.Fatal("unsafe document admitted", bad)
			}
			for k := range el {
				delete(el, k)
			}
			for k, v := range copy {
				el[k] = v
			}
		}
	}
}
func TestPresentationPlanBoundedAndHTMLFree(t *testing.T) {
	raw, e := os.ReadFile("../../../../apps/portal/src/features/ai/presentations/demo-plan.json")
	if e != nil {
		t.Fatal(e)
	}
	plan, e := ParsePresentationPlan(string(raw))
	if e != nil {
		t.Fatal(e)
	}
	if len(plan.Pages) != 10 {
		t.Fatal("missing pages")
	}
	if _, e = ParsePresentationPlan("```json\n" + string(raw) + "\n```"); e != nil {
		t.Fatal(e)
	}
	plan.Pages[2].Points[0].Body = strings.Repeat("文", 81)
	bad, _ := json.Marshal(plan)
	if _, e = ParsePresentationPlan(string(bad)); e == nil {
		t.Fatal("overflow admitted")
	}
	for _, s := range []string{`{"text":"<script>"}`, `{"text":"ok","command":"delete"}`, `{"text":"ok"} {}`, `{"text":""}`} {
		if _, e = ParsePresentationRewrite(s); e == nil {
			t.Fatal("unsafe rewrite", s)
		}
	}
}

func TestPresentationBrowserV2Contract(t *testing.T) {
	raw, e := os.ReadFile("../../../../docs/fixtures/presentations/compiled-v2.json")
	if e != nil {
		t.Fatal(e)
	}
	raw = []byte(strings.Replace(string(raw), "内容导览", "https://example.test/report", 1))
	doc, e := ValidatePresentation(string(raw))
	if e != nil || doc.Pages != 10 || doc.StyleID != "business" {
		t.Fatal(doc.Pages, doc.StyleID, e)
	}
	var v map[string]any
	_ = json.Unmarshal(raw, &v)
	v["design"].(map[string]any)["bindings"] = nil
	bad, _ := json.Marshal(v)
	if _, e = ValidatePresentation(string(bad)); e == nil {
		t.Fatal("invalid v2 metadata admitted")
	}
}

func TestPresentationRewriteUsesBrowserPlainTextSemantics(t *testing.T) {
	raw := `{"slides":[{"id":"s","elements":[{"id":"e","type":"text","content":"<p>第一段</p><p><br></p><p><br></p><p>最后一行  </p>"}]}]}`
	got, e := PresentationText(raw, "s", "e")
	if e != nil || got != "第一段\n\n最后一行" {
		t.Fatal(got, e)
	}
}

func TestPresentationDesignVersionCompatibility(t *testing.T) {
	for _, version := range []string{"1.1", "1.2"} {
		current, err := os.ReadFile("../../../../docs/fixtures/presentations/compiled-design-" + version + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if doc, e := ValidatePresentation(string(current)); e != nil || doc.Pages != 10 || doc.StyleID != "editorial" {
			t.Fatal(e, doc)
		}
	}
	raw, err := os.ReadFile("../../../../docs/fixtures/presentations/compiled-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	design := doc["design"].(map[string]any)
	design["styleVersion"], design["compilerVersion"] = "1.1.0", "1.1.0"
	design["layouts"] = []any{"image-cover", "focus", "photo-notes", "timeline", "section", "split", "columns", "steps", "list", "closing"}
	valid, _ := json.Marshal(doc)
	if _, err = ValidatePresentation(string(valid)); err != nil {
		t.Fatal(err)
	}
	design["styleVersion"], design["compilerVersion"] = "1.2.0", "1.2.0"
	design["layouts"] = []any{"image-cover", "editorial-feature", "editorial-atlas", "editorial-route", "editorial-chapter", "editorial-dialogue", "editorial-gallery", "editorial-index", "editorial-manifesto", "editorial-chapter"}
	valid, _ = json.Marshal(doc)
	if _, err = ValidatePresentation(string(valid)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []any{[]any{"unknown"}, []any{map[string]any{"script": "bad"}}, "image-cover"} {
		design["layouts"] = bad
		invalid, _ := json.Marshal(doc)
		if _, err = ValidatePresentation(string(invalid)); err == nil {
			t.Fatal("invalid layout metadata admitted")
		}
	}
	delete(design, "layouts")
	design["compilerVersion"] = "9.0.0"
	invalid, _ := json.Marshal(doc)
	if _, err = ValidatePresentation(string(invalid)); err == nil {
		t.Fatal("unknown compiler version admitted")
	}
}

func TestPresentationBrowserCreationContract(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/fixtures/presentations/compiled-creation.json")
	if err != nil {
		t.Fatal(err)
	}
	valid, err := ValidatePresentation(string(raw))
	if err != nil || valid.Pages != 10 || valid.StyleID != "editorial" {
		t.Fatal(err, valid.Pages, valid.StyleID)
	}
	var roundtrip map[string]any
	if err = json.Unmarshal([]byte(valid.Document), &roundtrip); err != nil {
		t.Fatal(err)
	}
	creation := roundtrip["design"].(map[string]any)["creation"].(map[string]any)
	pages := creation["pages"].([]any)
	preset := creation["preset"].(map[string]any)
	revision := preset["revision"].(map[string]any)
	if len(pages) != 10 || pages[1].(map[string]any)["goal"] != "说明内容、结构和设计需要一起规划" || revision["name"] != "文字版" {
		t.Fatal("browser planning and selected style snapshot were not retained")
	}
}

func TestPresentationCreationMetadata(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/fixtures/presentations/compiled-design-1.2.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	packs, err := os.ReadFile("../../../../apps/portal/src/features/ai/presentations/style-packs.json")
	if err != nil {
		t.Fatal(err)
	}
	var styles []map[string]any
	if err = json.Unmarshal(packs, &styles); err != nil {
		t.Fatal(err)
	}
	style := styles[1]
	definition := map[string]any{"baseStyleId": "editorial", "baseVersion": "1.2.0", "colors": style["colors"], "fonts": style["fonts"], "imagePolicy": "none", "layouts": map[string]any{"statement": []any{"editorial-feature", "focus"}}}
	creation := map[string]any{"version": 1, "audience": "产品团队", "purpose": "确认方案", "pages": []any{map[string]any{"slideId": "p1", "goal": "解释创作流程", "visual": "text", "imageBrief": "暖色纸张"}}, "preset": map[string]any{"id": "personal-style", "name": "个人风格", "revision": map[string]any{"id": "v1", "name": "初版", "createdAt": "2026-10-20T00:00:00.000Z", "definition": definition}}}
	doc["design"].(map[string]any)["creation"] = creation
	encoded, _ := json.Marshal(doc)
	if _, err := ValidatePresentation(string(encoded)); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(){
		func() { definition["imagePolicy"] = "javascript" },
		func() { definition["baseStyleId"] = "business" },
		func() { definition["layouts"] = map[string]any{"process": []any{"image-cover"}} },
		func() { style["fonts"].(map[string]any)["title"] = "external-font" },
	} {
		var next map[string]any
		if err := json.Unmarshal(encoded, &next); err != nil {
			t.Fatal(err)
		}
		// Restore the valid fixture before each independent invalid mutation.
		creation = next["design"].(map[string]any)["creation"].(map[string]any)
		definition = creation["preset"].(map[string]any)["revision"].(map[string]any)["definition"].(map[string]any)
		style["fonts"] = definition["fonts"]
		change()
		invalid, _ := json.Marshal(next)
		if _, err := ValidatePresentation(string(invalid)); err == nil {
			t.Fatal("invalid creation metadata admitted")
		}
	}
}
