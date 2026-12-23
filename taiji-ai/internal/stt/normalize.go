package stt

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// EnsureWAV returns a WAV path for STT backends. WAV inputs are reused as-is.
// The cleanup function removes any converted temp file.
func EnsureWAV(ctx context.Context, audioPath string, sampleRate int) (string, func(), error) {
	noop := func() {}
	audioPath = strings.TrimSpace(audioPath)
	if audioPath == "" {
		return "", noop, fmt.Errorf("empty audio path")
	}
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	if strings.EqualFold(filepath.Ext(audioPath), ".wav") {
		return audioPath, noop, nil
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return "", noop, fmt.Errorf("ffmpeg not found in PATH (required to convert %s audio for STT)", filepath.Ext(audioPath))
	}
	dir, err := os.MkdirTemp("", "taiji-stt-wav-*")
	if err != nil {
		return "", noop, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	out := filepath.Join(dir, "audio.wav")
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", audioPath,
		"-ac", "1",
		"-ar", strconv.Itoa(sampleRate),
		out,
	)
	if raw, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		msg := strings.TrimSpace(string(raw))
		if msg != "" {
			return "", noop, fmt.Errorf("convert audio to wav: %w (%s)", err, truncateSTT(msg, 240))
		}
		return "", noop, fmt.Errorf("convert audio to wav: %w", err)
	}
	return out, cleanup, nil
}
