package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/runtime"
)

func TestHandleTTSSpeakOpenAICompat(t *testing.T) {
	var seenInput string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenInput, _ = body["input"].(string)
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte("RIFFOK"))
	}))
	defer upstream.Close()

	srv := &Server{rt: &runtime.Runtime{Config: &taijicfg.Config{
		TTS: taijicfg.TTSConfig{
			Backend:  "openai_compat",
			BaseURL:  upstream.URL + "/v1",
			Language: "de",
		},
	}}}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tts/speak", bytes.NewBufferString(`{"text":"**Hallo** Welt"}`))
	rec := httptest.NewRecorder()
	srv.handleTTSSpeak(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "RIFFOK" {
		t.Fatalf("body=%q", rec.Body.String())
	}
	if strings.Contains(seenInput, "**") || seenInput != "Hallo Welt" {
		t.Fatalf("seenInput=%q", seenInput)
	}
}

func TestHandleTTSSpeakBrowserReturnsScript(t *testing.T) {
	srv := &Server{rt: &runtime.Runtime{Config: &taijicfg.Config{
		TTS: taijicfg.TTSConfig{Backend: "browser", Language: "en"},
	}}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tts/speak", bytes.NewBufferString(`{"text":"Hello **world**!"}`))
	rec := httptest.NewRecorder()
	srv.handleTTSSpeak(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["backend"] != "browser" || out["script"] != "Hello world!" {
		t.Fatalf("out=%+v", out)
	}
}

func TestHandleTTSScriptSplitsSentences(t *testing.T) {
	srv := &Server{rt: &runtime.Runtime{Config: &taijicfg.Config{
		TTS: taijicfg.TTSConfig{Backend: "browser", Language: "de"},
	}}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tts/script", bytes.NewBufferString(`{"text":"# Hallo\nErster **Satz** hier. Zweiter Satz folgt."}`))
	rec := httptest.NewRecorder()
	srv.handleTTSScript(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Backend   string   `json:"backend"`
		Script    string   `json:"script"`
		Sentences []string `json:"sentences"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Backend != "browser" || len(out.Sentences) != 2 {
		t.Fatalf("out=%+v", out)
	}
	if out.Sentences[0] != "Hallo. Erster Satz hier." || out.Sentences[1] != "Zweiter Satz folgt." {
		t.Fatalf("sentences=%#v", out.Sentences)
	}
}
