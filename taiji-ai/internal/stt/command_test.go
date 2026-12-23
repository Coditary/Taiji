package stt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func writeSTTHelper(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stt-helper.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCommandBackendReplacesPlaceholders(t *testing.T) {
	helper := writeSTTHelper(t, `printf 'lang=%s model=%s file=%s' "$1" "$2" "$3"`)
	audio := writeTempAudio(t, "speech.wav", []byte("RIFF"))
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		STT: taijicfg.STTConfig{
			Backend:  "command",
			Command:  helper + " {language} {model} {audio}",
			Language: "fr",
			Model:    "tiny",
		},
	}
	text, err := TranscribeFile(context.Background(), cfg, audio)
	if err != nil {
		t.Fatal(err)
	}
	want := "lang=fr model=tiny file=" + audio
	if text != want {
		t.Fatalf("got %q want %q", text, want)
	}
}

func TestCommandBackendDoesNotUseShellInterpolation(t *testing.T) {
	helper := writeSTTHelper(t, `printf 'ARGC=%s ARG1=%s' "$#" "$1"`)
	audio := writeTempAudio(t, "clip;echo-pwned.wav", []byte("RIFF"))
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		STT: taijicfg.STTConfig{
			Backend: "command",
			Command: helper + " {audio}",
		},
	}
	text, err := TranscribeFile(context.Background(), cfg, audio)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "ARGC=1") {
		t.Fatalf("shell split the audio path: %q", text)
	}
	if !strings.Contains(text, "clip;echo-pwned.wav") {
		t.Fatalf("placeholder not passed literally: %q", text)
	}
	if strings.Contains(text, "pwned") && !strings.Contains(text, "echo-pwned") {
		t.Fatalf("shell executed injected command: %q", text)
	}
}

func TestCommandBackendExitCodeAndMissingCommand(t *testing.T) {
	audio := writeTempAudio(t, "a.wav", []byte("RIFF"))
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		STT:  taijicfg.STTConfig{Backend: "command"},
	}
	if _, err := TranscribeFile(context.Background(), cfg, audio); err == nil || !strings.Contains(err.Error(), "command") {
		t.Fatalf("missing command: %v", err)
	}

	helper := writeSTTHelper(t, `echo fail-out; echo fail-err >&2; exit 7`)
	cfg.STT.Command = helper
	_, err := TranscribeFile(context.Background(), cfg, audio)
	if err == nil {
		t.Fatal("expected exit code error")
	}
	if !strings.Contains(err.Error(), "7") && !strings.Contains(strings.ToLower(err.Error()), "exit") {
		t.Fatalf("exit error=%v", err)
	}
}

func TestCommandBackendHonorsContextCancel(t *testing.T) {
	helper := writeSTTHelper(t, `exec sleep 5`)
	audio := writeTempAudio(t, "a.wav", []byte("RIFF"))
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		STT: taijicfg.STTConfig{
			Backend: "command",
			Command: helper,
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := TranscribeFile(ctx, cfg, audio)
	if err == nil {
		t.Fatal("expected cancel/timeout error")
	}
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "wuji") {
		t.Fatalf("cancel test hit Wuji instead of command backend: %v", err)
	}
	if !strings.Contains(low, "context") && !strings.Contains(low, "cancel") && !strings.Contains(low, "deadline") && !strings.Contains(low, "killed") && !strings.Contains(low, "signal") {
		t.Fatalf("expected cancel/timeout, got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("command ignored cancel, took %s", time.Since(start))
	}
}
