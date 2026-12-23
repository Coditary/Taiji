package stt

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeSineWAV(t *testing.T, path string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required to synthesize test audio")
	}
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.3",
		"-ac", "1", "-ar", "16000", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg wav: %v (%s)", err, out)
	}
}

func transcodeWithFFmpeg(t *testing.T, src, dst string) {
	t.Helper()
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-i", src, dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %s: %v (%s)", dst, err, out)
	}
}

func TestEnsureWAVLeavesWAVUnchanged(t *testing.T) {
	dir := t.TempDir()
	wav := filepath.Join(dir, "clip.wav")
	writeSineWAV(t, wav)

	got, cleanup, err := EnsureWAV(context.Background(), wav, 16000)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if got != wav {
		t.Fatalf("wav path changed: %q", got)
	}
}

func TestEnsureWAVConvertsWebMAndOGG(t *testing.T) {
	dir := t.TempDir()
	wav := filepath.Join(dir, "clip.wav")
	writeSineWAV(t, wav)

	webm := filepath.Join(dir, "clip.webm")
	ogg := filepath.Join(dir, "clip.ogg")
	transcodeWithFFmpeg(t, wav, webm)
	transcodeWithFFmpeg(t, wav, ogg)

	for _, src := range []string{webm, ogg} {
		got, cleanup, err := EnsureWAV(context.Background(), src, 16000)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got == src || !strings.HasSuffix(strings.ToLower(got), ".wav") {
			cleanup()
			t.Fatalf("%s converted path=%q", src, got)
		}
		raw, err := os.ReadFile(got)
		cleanup()
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) < 12 || string(raw[:4]) != "RIFF" {
			t.Fatalf("%s conversion is not WAV", src)
		}
	}
}

func TestEnsureWAVRejectsInvalidAudio(t *testing.T) {
	bogus := writeTempAudio(t, "clip.webm", []byte("not-audio"))
	_, cleanup, err := EnsureWAV(context.Background(), bogus, 16000)
	if cleanup != nil {
		cleanup()
	}
	if err == nil {
		t.Fatal("expected conversion error for invalid webm")
	}
}
