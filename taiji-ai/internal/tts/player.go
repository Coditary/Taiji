package tts

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

// PlayAudioFile plays a WAV/MP3 audio file using the first available host player
// and blocks until playback finishes or ctx is canceled.
func PlayAudioFile(ctx context.Context, path string) error {
	name, args, err := findAudioPlayer(path)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("audio playback (%s): %w", name, err)
	}
	return nil
}

// PlayAudioBytes writes audio bytes to a temp file and plays them.
func PlayAudioBytes(ctx context.Context, data []byte, format string) error {
	if len(data) == 0 {
		return fmt.Errorf("empty audio data")
	}
	ext := ".wav"
	switch format {
	case "mp3":
		ext = ".mp3"
	case "ogg":
		ext = ".ogg"
	}
	tmp, err := os.CreateTemp("", "taiji-tts-play-*"+ext)
	if err != nil {
		return err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return PlayAudioFile(ctx, path)
}

func findAudioPlayer(path string) (string, []string, error) {
	candidates := []struct {
		bin  string
		args []string
	}{
		{"paplay", []string{path}},
		{"pw-play", []string{path}},
		{"ffplay", []string{"-nodisp", "-autoexit", "-loglevel", "quiet", path}},
		{"aplay", []string{"-q", path}},
		{"afplay", []string{path}},
	}
	for _, c := range candidates {
		if p, err := exec.LookPath(c.bin); err == nil {
			return p, c.args, nil
		}
	}
	return "", nil, fmt.Errorf("no audio player found (install paplay, pw-play, ffplay, or aplay)")
}
