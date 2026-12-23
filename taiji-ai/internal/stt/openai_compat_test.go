package stt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func writeTempAudio(t *testing.T, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenAICompatTranscribeSendsMultipartAndBearer(t *testing.T) {
	var gotAuth, gotModel, gotLang, gotFileName string
	var gotFile []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method=%s", r.Method)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
			http.Error(w, "bad multipart", 400)
			return
		}
		gotModel = r.FormValue("model")
		gotLang = r.FormValue("language")
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Errorf("file: %v", err)
			http.Error(w, "missing file", 400)
			return
		}
		defer f.Close()
		gotFileName = hdr.Filename
		gotFile, _ = io.ReadAll(f)
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "hello from openai"})
	}))
	defer srv.Close()

	t.Setenv("TAIJI_TEST_STT_KEY", "secret-token-xyz")
	audio := writeTempAudio(t, "clip.wav", []byte("RIFFDATA"))
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		STT: taijicfg.STTConfig{
			Backend:   "openai_compat",
			BaseURL:   srv.URL + "/v1",
			APIKeyEnv: "TAIJI_TEST_STT_KEY",
			Model:     "whisper-1",
			Language:  "de",
		},
	}
	text, err := TranscribeFile(context.Background(), cfg, audio)
	if err != nil {
		t.Fatal(err)
	}
	if text != "hello from openai" {
		t.Fatalf("text=%q", text)
	}
	if gotAuth != "Bearer secret-token-xyz" {
		t.Fatalf("auth=%q", gotAuth)
	}
	if gotModel != "whisper-1" || gotLang != "de" {
		t.Fatalf("model=%q lang=%q", gotModel, gotLang)
	}
	if gotFileName != "clip.wav" || string(gotFile) != "RIFFDATA" {
		t.Fatalf("file name=%q body=%q", gotFileName, gotFile)
	}
}

func TestOpenAICompatOmitsAutoLanguageAndWorksWithoutKey(t *testing.T) {
	var gotLang string
	var sawAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			sawAuth = true
		}
		_ = r.ParseMultipartForm(1 << 20)
		gotLang = r.FormValue("language")
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "auto lang ok"})
	}))
	defer srv.Close()

	audio := writeTempAudio(t, "a.wav", []byte("RIFF"))
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		STT: taijicfg.STTConfig{
			Backend:  "openai_compat",
			BaseURL:  srv.URL + "/v1",
			Language: "auto",
			Model:    "local-whisper",
		},
	}
	text, err := TranscribeFile(context.Background(), cfg, audio)
	if err != nil {
		t.Fatal(err)
	}
	if text != "auto lang ok" {
		t.Fatalf("text=%q", text)
	}
	if gotLang != "" {
		t.Fatalf("auto language should be omitted, got %q", gotLang)
	}
	if sawAuth {
		t.Fatal("unexpected Authorization header")
	}
}

func TestOpenAICompatHTTPErrorsAndMissingBaseURL(t *testing.T) {
	audio := writeTempAudio(t, "a.wav", []byte("RIFF"))
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		STT:  taijicfg.STTConfig{Backend: "openai_compat"},
	}
	if _, err := TranscribeFile(context.Background(), cfg, audio); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url: %v", err)
	}

	for _, code := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream boom", code)
		}))
		cfg.STT.BaseURL = srv.URL + "/v1"
		cfg.STT.APIKeyEnv = "TAIJI_TEST_STT_KEY"
		t.Setenv("TAIJI_TEST_STT_KEY", "super-secret-key-value")
		_, err := TranscribeFile(context.Background(), cfg, audio)
		srv.Close()
		if err == nil {
			t.Fatalf("expected error for HTTP %d", code)
		}
		if strings.Contains(err.Error(), "super-secret-key-value") {
			t.Fatalf("API key leaked in error: %v", err)
		}
		if !strings.Contains(err.Error(), "401") && !strings.Contains(err.Error(), "500") && !strings.Contains(strings.ToLower(err.Error()), "status") {
			t.Fatalf("error should mention status, got %v", err)
		}
	}
}
