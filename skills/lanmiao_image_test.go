package skills_test

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"xiaodou/dai/internal/ai/core/catalog"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/core/runtime"
	"xiaodou/dai/internal/ai/core/surface"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/formats"
	"xiaodou/dai/internal/ai/gateway"
	"xiaodou/dai/internal/ai/imageassets"
	"xiaodou/dai/internal/ai/imageedit"
)

//go:embed lanmiao-image/scripts/image.py
var imageScript []byte

const testKey = "sk-local-test-only"
const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScL/lAAAAABJRU5ErkJggg=="

// Run the standalone client outside the repository with an isolated home.
func runSkill(t *testing.T, address string, wantSuccess bool, args ...string) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("image skill requires Python 3")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "image.py")
	if err := os.WriteFile(script, imageScript, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), python, append([]string{script}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "USERPROFILE=" + dir, "PYTHONUTF8=1", "no_proxy=*", "LANMIAO_IMAGE_BASE_URL=" + address, "LANMIAO_IMAGE_API_KEY=" + testKey}
	cmd.Stdin = strings.NewReader("海边灯塔\n文字原样保留")
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), testKey) || strings.Contains(string(out), pixel) {
		t.Fatal("skill exposed credentials or base64")
	}
	if (err == nil) != wantSuccess || strings.Contains(string(out), "Traceback") {
		t.Fatalf("skill returned %v: %s", err, out)
	}
	return string(out)
}

type imageEngine struct {
	t      *testing.T
	assets *imageassets.Service
}

// Exercise the gateway's actual request validation and response normalization.
// The upstream is a fixed fixture, so the test needs no account or billing.
func (e imageEngine) Execute(ctx context.Context, in runtime.ExecutionInput) (runtime.Result, error) {
	req := in.Request
	if req.ClientSurface != surface.OpenAIImages || !req.Stream {
		e.t.Errorf("unexpected surface %s or stream %v", req.ClientSurface, req.Stream)
	}
	if got := in.Envelope.HTTPRequest.Header.Get("Accept"); got != "text/event-stream" {
		e.t.Errorf("image request Accept = %q", got)
	}
	var body struct {
		Prompt string
		N      int
		Size   string
		Format string `json:"response_format"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return runtime.Result{}, err
	}
	if body.Format != "b64_json" {
		e.t.Errorf("response format = %q", body.Format)
	}
	eventName := "image_generation.completed"
	switch req.Capability {
	case catalog.CapabilityImageGeneration:
		if req.RequestedModel != "gpt-image-2" || body.Size != "1024x1024" || body.Prompt != "海边灯塔\n文字原样保留" || body.N != 1 {
			e.t.Errorf("unexpected generation request: %s", req.Body)
		}
	case catalog.CapabilityImageEdit:
		eventName = "image_edit.completed"
		edit, err := imageedit.Decode(req.Body, imageedit.TransportJSON)
		if err != nil || !edit.Stream || edit.Model != "custom-image" || edit.Size != "1024x1536" || edit.N != 2 ||
			len(edit.Images) != 2 || edit.Mask == nil || edit.OutputFormat != "png" || edit.Background != "transparent" {
			e.t.Errorf("unexpected edit request: %s, %v", req.Body, err)
		}
	default:
		e.t.Errorf("unexpected capability %s", req.Capability)
	}
	data := make([]map[string]string, body.N)
	for i := range data {
		data[i] = map[string]string{"url": "data:image/png;base64," + pixel}
	}
	upstream, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return runtime.Result{}, err
	}
	result, err := e.assets.NormalizeOpenAIResponse(ctx, upstream, body.Format)
	if err != nil {
		return runtime.Result{}, err
	}
	stream, err := formats.EncodeOpenAIImageCompletedSSE(result, eventName)
	if err != nil {
		return runtime.Result{}, err
	}
	in.Envelope.ResponseWriter.Header().Set("Content-Type", "text/event-stream")
	_, err = in.Envelope.ResponseWriter.Write(stream)
	return runtime.Result{ResponseCommitted: true, StatusCode: http.StatusOK}, err
}

func TestImageSkillGateway(t *testing.T) {
	engine := imageEngine{t, imageassets.New(imageassets.Config{StorageDir: t.TempDir()}, nil)}
	gw := gateway.New(gateway.Deps{Logger: zap.NewNop(), RuntimeEngine: engine})
	subject := &identity.Subject{TenantID: "test", AuthMethod: identity.AuthMethodAPIKey}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.UserAgent(), "LanMiao-Image/") {
			http.Error(w, "missing skill user agent", http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			http.Error(w, "missing key", http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			if r.Header.Get("Accept") != "application/json" {
				t.Error("model check must request JSON")
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image-2"}]}`))
		case "POST /v1/images/generations", "POST /v1/images/edits":
			gw.ExecuteRuntime(w, r, domain.CapabilityImage, gateway.RuntimeOverride{}, subject, false)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var check struct{ Listed bool }
	if err := json.Unmarshal([]byte(runSkill(t, server.URL+"/v1/", true, "--check")), &check); err != nil || !check.Listed {
		t.Fatalf("check returned %+v, %v", check, err)
	}
	var gen, edit struct{ Files []string }
	if err := json.Unmarshal([]byte(runSkill(t, server.URL, true, "--prompt", "-")), &gen); err != nil || len(gen.Files) != 1 {
		t.Fatalf("generation returned %+v, %v", gen, err)
	}
	ref := gen.Files[0]
	result := runSkill(t, server.URL+"/v1/images/generations", true, "--prompt", "保留主体", "--image", ref, "--image", ref, "--mask", ref,
		"--model", "custom-image", "--n", "2", "--size", "1024x1536", "--format", "png", "--background", "transparent", "--output-dir", "输出")
	if err := json.Unmarshal([]byte(result), &edit); err != nil || len(edit.Files) != 2 || edit.Files[0] == edit.Files[1] {
		t.Fatalf("edit returned %+v, %v", edit, err)
	}
	want, _ := base64.StdEncoding.DecodeString(pixel)
	for _, path := range append(gen.Files, edit.Files...) {
		got, err := os.ReadFile(path)
		if err != nil || filepath.Ext(path) != ".png" || !bytes.Equal(got, want) {
			t.Fatalf("invalid output %s, %v", path, err)
		}
	}
}

func TestImageSkillSavesEachCompletedEventBeforeStreamEnds(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = w.Write([]byte(": heartbeat\r\n\r\nevent: image_generation.partial_image\r\ndata: {\"b64_json\":\"ignore\"}\r\n\r\n"))
		_, _ = w.Write([]byte("event: image_generation.completed\r\ndata: {\r\ndata: \"b64_json\":\"" + pixel + "\"}\r\n\r\n"))
		w.(http.Flusher).Flush()
		// Hold the second event until the client has written the first file.
		deadline := time.Now().Add(3 * time.Second)
		for {
			entries, err := os.ReadDir(dir)
			if err == nil && len(entries) == 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Error("first image was not saved while the stream was open")
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		_, _ = w.Write([]byte("data: {\"object\":\"image.generation.result\",\"data\":[{\"b64_json\":\"" + pixel + "\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer server.Close()
	runSkill(t, server.URL, true, "--prompt", "test", "--n", "2", "--output-dir", dir)
}

func TestImageSkillFailure(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		switch r.URL.Path {
		case "/redirect/v1/images/generations":
			http.Redirect(w, r, "/other", http.StatusFound)
		case "/invalid/v1/images/generations":
			_, _ = w.Write([]byte("data: {\"type\":\"image_generation.completed\",\"b64_json\":\"broken!\"}\n\n"))
		case "/sync/v1/images/generations":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + pixel + `"}]}`))
		case "/error/v1/images/generations":
			_, _ = w.Write([]byte("event: error\ndata: {\"message\":\"" + testKey + "\"}\n\n"))
		case "/truncated/v1/images/generations":
			_, _ = w.Write([]byte("event: image_generation.completed\ndata: {\"b64_json\":"))
		case "/empty/v1/images/generations":
			_, _ = w.Write([]byte(": heartbeat\n\ndata: [DONE]\n\n"))
		default:
			http.Error(w, testKey, http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	for _, args := range [][]string{{"--n", "11"}, {"--size", "4096x4096"}, {"--mask", "missing.png"}, {"--image", "missing.png"}} {
		runSkill(t, server.URL, false, append([]string{"--prompt", "test"}, args...)...)
	}
	if calls.Load() != 0 {
		t.Fatal("invalid inputs reached the server")
	}
	failures := map[string]string{
		"/redirect": "302", "/invalid": "Base64", "": "401", "/sync": "SSE",
		"/error": "生图流返回错误", "/truncated": "未接收完整", "/empty": "实际保存 0 张",
	}
	for prefix, hint := range failures {
		got := runSkill(t, server.URL+prefix, false, "--prompt", "test")
		if !strings.Contains(got, hint) {
			t.Errorf("missing %q in %q", hint, got)
		}
	}
	if int(calls.Load()) != len(failures) {
		t.Fatalf("unexpected retries or redirects, got %d calls", calls.Load())
	}
}

func TestImageSkillKeepsCompletedImageOnInterruption(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: image_generation.completed\ndata: {\"b64_json\":\"" + pixel + "\"}\n\n"))
		_, _ = w.Write([]byte("event: image_generation.completed\ndata: {\"b64_json\":"))
	}))
	defer server.Close()

	out := runSkill(t, server.URL, false, "--prompt", "test", "--n", "2", "--output-dir", dir)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !strings.Contains(out, entries[0].Name()) || !strings.Contains(out, "未接收完整") {
		t.Fatalf("expected one reported file and a stream error, got %q, %v", out, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	want, _ := base64.StdEncoding.DecodeString(pixel)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("completed image was not preserved: %v", err)
	}
}
