package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSTTStreamContextOutlivesToggleCall(t *testing.T) {
	callerCtx, callerCancel := context.WithCancel(context.Background())
	streamCtx, streamCancel := newSTTStreamContext(callerCtx)
	defer streamCancel()

	callerCancel()
	select {
	case <-streamCtx.Done():
		t.Fatal("stream context was cancelled when the toggle call returned")
	case <-time.After(10 * time.Millisecond):
	}
}

func TestSTTCaptureStopResultReturnsBackendError(t *testing.T) {
	got := sttCaptureStopResult("", "no STT backend available")
	if got.Error != "no STT backend available" {
		t.Fatalf("error=%q", got.Error)
	}
	if got.Text != "" {
		t.Fatalf("text=%q", got.Text)
	}

	got = sttCaptureStopResult("", "ffmpeg not found in PATH (required for microphone capture)")
	if !strings.Contains(got.Error, "ffmpeg") {
		t.Fatalf("error=%q", got.Error)
	}
}

func TestSTTCaptureStopResultPrefersTranscript(t *testing.T) {
	got := sttCaptureStopResult("hello there", "temporary glitch")
	if got.Text != "hello there" || got.Error != "" {
		t.Fatalf("got=%+v", got)
	}

	got = sttCaptureStopResult("second clip", "")
	if got.Text != "second clip" || got.Error != "" {
		t.Fatalf("got=%+v", got)
	}
}

func TestSTTCaptureStopResultNoSpeechWithoutError(t *testing.T) {
	got := sttCaptureStopResult("", "")
	if got.Error != "no speech detected" {
		t.Fatalf("error=%q", got.Error)
	}
}

func TestSTTTerminalActiveBackendHidesBrowserFallback(t *testing.T) {
	if got := sttTerminalActiveBackend("auto", "browser"); got != "none" {
		t.Fatalf("auto browser fallback shown as %q", got)
	}
	if got := sttTerminalActiveBackend("browser", "browser"); got != "none" {
		t.Fatalf("explicit browser shown as %q", got)
	}
	if got := sttTerminalActiveBackend("command", "command"); got != "command" {
		t.Fatalf("command backend=%q", got)
	}
	if got := sttTerminalActiveBackend("wuji", "wuji"); got != "wuji" {
		t.Fatalf("wuji backend=%q", got)
	}
}

func TestSTTStreamContinuesOnEmptyTranscription(t *testing.T) {
	if sttStreamErrorFatal(errString("empty transcription")) {
		t.Fatal("empty transcription must not abort the listen loop")
	}
	if sttStreamErrorFatal(errString("wuji: empty transcription")) {
		t.Fatal("wrapped empty transcription must not abort the listen loop")
	}
}

func TestSTTStreamStopsOnFatalBackendError(t *testing.T) {
	if !sttStreamErrorFatal(errString("no STT backend available")) {
		t.Fatal("missing backend must abort the listen loop")
	}
	if !sttStreamErrorFatal(errString("ffmpeg not found in PATH")) {
		t.Fatal("recorder failure must abort the listen loop")
	}
	if sttStreamErrorFatal(nil) {
		t.Fatal("nil error is not fatal")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestSTTTerminalBackendRejectsBrowserFallback(t *testing.T) {
	if err := sttTerminalStartError("auto", "browser", "no STT backend available"); err == "" {
		t.Fatal("auto browser fallback must be an error in the TUI")
	}
	if err := sttTerminalStartError("browser", "browser", ""); err == "" {
		t.Fatal("explicit browser backend must be an error in the TUI")
	}
	if err := sttTerminalStartError("command", "command", ""); err != "" {
		t.Fatalf("command backend should start, got %q", err)
	}
	if err := sttTerminalStartError("wuji", "wuji", ""); err != "" {
		t.Fatalf("wuji backend should start, got %q", err)
	}
}
