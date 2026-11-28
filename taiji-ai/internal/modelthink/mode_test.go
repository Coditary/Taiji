package modelthink

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActiveModeUsesTemplateWhenItNamesAMode(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "gemma4_e2b.gguf"), "gemma4",
		"{%- if not enable_thinking | default(false) -%}x{%- endif -%}")
	got := ActiveMode(dir, "gemma4_e2b", func(string) string { return "medium" })
	if got != "off" {
		t.Fatalf("mode = %q", got)
	}
}

func TestActiveModeUsesCardWhenTemplateHasNoMode(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "qwen3.8_27b.gguf"), "qwen35", "{{ .Prompt }}")
	writeManifest(t, dir, map[string]string{"qwen3.8_27b": "qwen3.8:27b"})
	var asked string
	got := ActiveMode(dir, "qwen3.8_27b", func(model string) string {
		asked = model
		return "medium"
	})
	if got != "medium" || asked != "qwen3.8:27b" {
		t.Fatalf("mode = %q, asked %q", got, asked)
	}
}

func TestActiveModeEmptyWhenNeitherSourceNamesAMode(t *testing.T) {
	dir := t.TempDir()
	if got := ActiveMode(dir, "missing", func(string) string { return "" }); got != "" {
		t.Fatalf("mode = %q", got)
	}
	if got := ActiveMode(dir, "qwen3.8:27b", nil); got != "" {
		t.Fatalf("nil card = %q", got)
	}
}

func TestOllamaModelReadsManifestAndKeepsTags(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, map[string]string{
		"qwen3.8_27b":            "qwen3.8:27b",
		"ollama/gemma4_e2b.gguf": "gemma4:e2b",
	})
	if got := OllamaModel(dir, "qwen3.8_27b"); got != "qwen3.8:27b" {
		t.Fatalf("display = %q", got)
	}
	if got := OllamaModel(dir, "gemma4_e2b"); got != "gemma4:e2b" {
		t.Fatalf("storage = %q", got)
	}
	if got := OllamaModel(dir, "already:tagged"); got != "already:tagged" {
		t.Fatalf("tag = %q", got)
	}
}

func TestOllamaModelMissingManifest(t *testing.T) {
	dir := t.TempDir()
	if got := OllamaModel(dir, "qwen3.8_27b"); got != "" {
		t.Fatalf("missing = %q", got)
	}
}

func TestFetchThinkingLabelStringAndBool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/show" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode: %v", err)
		}
		switch body.Model {
		case "qwen3.8:27b":
			_, _ = w.Write([]byte(`{"thinking":{"values":[false,"low","medium","xhigh"],"default":"medium"}}`))
		case "gemma4:e2b":
			_, _ = w.Write([]byte(`{"thinking":{"values":[false,true],"default":true}}`))
		default:
			_, _ = w.Write([]byte(`{"thinking":null}`))
		}
	}))
	defer srv.Close()

	if got := FetchThinkingLabel(srv.URL, "qwen3.8:27b"); got != "medium" {
		t.Fatalf("string default = %q", got)
	}
	if got := FetchThinkingLabel(srv.URL, "gemma4:e2b"); got != "on" {
		t.Fatalf("bool default = %q", got)
	}
}

func TestFetchThinkingLabelAbsentOrUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"thinking":null}`))
	}))
	defer srv.Close()
	if got := FetchThinkingLabel(srv.URL, "gemma3:4b"); got != "" {
		t.Fatalf("null = %q", got)
	}
	if got := FetchThinkingLabel("http://127.0.0.1:1", "qwen3.8:27b"); got != "" {
		t.Fatalf("down = %q", got)
	}
	if got := FetchThinkingLabel(srv.URL, " "); got != "" {
		t.Fatalf("blank = %q", got)
	}
}

func TestThinkingValuesUsesTemplateStepsWhenTheTemplateNamesThem(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "gemma4_e2b.gguf"), "gemma4",
		"{%- if not enable_thinking | default(false) -%}x{%- endif -%}")
	got := ThinkingValues(dir, "gemma4_e2b", func(string) []string {
		return []string{"low", "medium", "xhigh"}
	})
	if strings.Join(got, ",") != "off,on" {
		t.Fatalf("values = %#v", got)
	}
}

func TestThinkingValuesUsesCardWhenTemplateHasNoSteps(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "qwen3.8_27b.gguf"), "qwen35", "{{ .Prompt }}")
	writeManifest(t, dir, map[string]string{"qwen3.8_27b": "qwen3.8:27b"})
	var asked string
	got := ThinkingValues(dir, "qwen3.8_27b", func(model string) []string {
		asked = model
		return []string{"none", "low", "medium"}
	})
	if strings.Join(got, ",") != "none,low,medium" || asked != "qwen3.8:27b" {
		t.Fatalf("values = %#v, asked %q", got, asked)
	}
}

func TestThinkingValuesEmptyWhenNeitherSourceNamesSteps(t *testing.T) {
	dir := t.TempDir()
	if got := ThinkingValues(dir, "missing", func(string) []string { return nil }); len(got) != 0 {
		t.Fatalf("values = %#v", got)
	}
	if got := ThinkingValues(dir, "qwen3.8:27b", nil); len(got) != 0 {
		t.Fatalf("nil card = %#v", got)
	}
}

func TestFetchThinkingValuesKeepsModelOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode: %v", err)
		}
		switch body.Model {
		case "qwen3.8:27b":
			_, _ = w.Write([]byte(`{"thinking":{"values":[false,"low","medium","xhigh"],"default":"medium"}}`))
		case "gemma4:e2b":
			_, _ = w.Write([]byte(`{"thinking":{"values":["none","high"],"default":"none"}}`))
		default:
			_, _ = w.Write([]byte(`{"thinking":null}`))
		}
	}))
	defer srv.Close()

	if got := strings.Join(FetchThinkingValues(srv.URL, "qwen3.8:27b"), ","); got != "off,low,medium,xhigh" {
		t.Fatalf("bool and strings = %q", got)
	}
	if got := strings.Join(FetchThinkingValues(srv.URL, "gemma4:e2b"), ","); got != "none,high" {
		t.Fatalf("strings = %q", got)
	}
}

func TestFetchThinkingValuesAbsentOrUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"thinking":{"default":true}}`))
	}))
	defer srv.Close()
	if got := FetchThinkingValues(srv.URL, "gemma3:4b"); len(got) != 0 {
		t.Fatalf("no values = %#v", got)
	}
	if got := FetchThinkingValues("http://127.0.0.1:1", "qwen3.8:27b"); len(got) != 0 {
		t.Fatalf("down = %#v", got)
	}
	if got := FetchThinkingValues(srv.URL, " "); len(got) != 0 {
		t.Fatalf("blank = %#v", got)
	}
}

func writeManifest(t *testing.T, modelsDir string, entries map[string]string) {
	t.Helper()
	dir := filepath.Join(modelsDir, "ollama")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte("{")
	first := true
	for k, v := range entries {
		if !first {
			raw = append(raw, ',')
		}
		first = false
		raw = append(raw, '"')
		raw = append(raw, k...)
		raw = append(raw, '"', ':', '"')
		raw = append(raw, v...)
		raw = append(raw, '"')
	}
	raw = append(raw, '}')
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestModeForNameDefaultOff(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "gemma4_e2b.gguf"), "gemma4",
		"{%- if not enable_thinking | default(false) -%}x{%- endif -%}")
	if got := ModeForName(dir, "gemma4_e2b"); got != "off" {
		t.Fatalf("mode = %q", got)
	}
}

func TestModeForNameDefaultOn(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "ollama", "nemotron.gguf"), "nemotron",
		"{%- set enable_thinking = enable_thinking if enable_thinking is defined else true %}")
	if got := ModeForName(dir, "nemotron"); got != "on" {
		t.Fatalf("mode = %q", got)
	}
}

func TestModeForNameAlwaysOnTag(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "qwq.gguf"), "qwen2", "<|START_THINKING|>reason")
	if got := ModeForName(dir, "qwq"); got != "on" {
		t.Fatalf("mode = %q", got)
	}
}

func TestModeForNameWithoutDefaultIsEmpty(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "qwen.gguf"), "qwen35",
		"{%- if enable_thinking is defined and enable_thinking is false %}x{% endif %}")
	if got := ModeForName(dir, "qwen"); got != "" {
		t.Fatalf("mode = %q, want empty when the template does not name a default", got)
	}
}

func TestModeForNameNoneAndMissing(t *testing.T) {
	dir := t.TempDir()
	writeModeGGUF(t, filepath.Join(dir, "gemma3_4b.gguf"), "gemma3", "{{ .Prompt }}")
	if got := ModeForName(dir, "gemma3_4b"); got != "" {
		t.Fatalf("mode = %q", got)
	}
	if got := ModeForName(dir, "missing"); got != "" {
		t.Fatalf("missing = %q", got)
	}
	if got := ModeForName(dir, "  "); got != "" {
		t.Fatalf("blank = %q", got)
	}
}

func writeModeGGUF(t *testing.T, path, architecture, template string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf []byte
	appendU32 := func(v uint32) {
		buf = append(buf, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	appendU64 := func(v uint64) {
		buf = append(buf,
			byte(v), byte(v>>8), byte(v>>16), byte(v>>24),
			byte(v>>32), byte(v>>40), byte(v>>48), byte(v>>56))
	}
	appendStr := func(s string) {
		appendU64(uint64(len(s)))
		buf = append(buf, s...)
	}
	buf = append(buf, 'G', 'G', 'U', 'F')
	appendU32(3)
	appendU64(0)
	appendU64(3)
	appendStr("general.alignment")
	appendU32(4)
	appendU32(32)
	appendStr("general.architecture")
	appendU32(8)
	appendStr(architecture)
	appendStr("tokenizer.chat_template")
	appendU32(8)
	appendStr(template)
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}
