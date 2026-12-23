package tts

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func commandConfigured(cfg taijicfg.TTSConfig) bool {
	return strings.TrimSpace(cfg.Command) != ""
}

func synthesizeCommand(ctx context.Context, cfg *taijicfg.Config, script string) ([]byte, string, string, error) {
	ttsCfg := cfg.ResolvedTTS()
	rawCmd := strings.TrimSpace(ttsCfg.Command)
	if rawCmd == "" {
		return nil, "", "", fmt.Errorf("tts.command not configured")
	}
	parts := splitArgs(rawCmd)
	if len(parts) == 0 {
		return nil, "", "", fmt.Errorf("tts.command is empty")
	}
	tmp, err := os.CreateTemp("", "taiji-tts-*.wav")
	if err != nil {
		return nil, "", "", err
	}
	outPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(outPath)

	usesOutputFile := false
	args := make([]string, len(parts)-1)
	speedStr := strconv.FormatFloat(float64(ttsCfg.SpeedOrDefault()), 'f', 2, 32)
	for i, part := range parts[1:] {
		if strings.Contains(part, "{output}") {
			usesOutputFile = true
		}
		part = strings.ReplaceAll(part, "{text}", script)
		part = strings.ReplaceAll(part, "{output}", outPath)
		part = strings.ReplaceAll(part, "{voice}", strings.TrimSpace(ttsCfg.Voice))
		part = strings.ReplaceAll(part, "{language}", strings.TrimSpace(ttsCfg.Language))
		part = strings.ReplaceAll(part, "{model}", strings.TrimSpace(ttsCfg.Model))
		part = strings.ReplaceAll(part, "{speed}", speedStr)
		args[i] = part
	}
	cmd := exec.CommandContext(ctx, parts[0], args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if !strings.Contains(rawCmd, "{text}") {
		cmd.Stdin = strings.NewReader(script)
	}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, "", "", fmt.Errorf("tts command: %w (%s)", err, msg)
		}
		return nil, "", "", fmt.Errorf("tts command: %w", err)
	}
	if usesOutputFile {
		data, err := os.ReadFile(outPath)
		if err != nil || len(data) == 0 {
			return nil, "", "", fmt.Errorf("tts command produced no output file")
		}
		return data, "audio/wav", "wav", nil
	}
	if stdout.Len() == 0 {
		return nil, "", "", fmt.Errorf("tts command produced no audio")
	}
	return stdout.Bytes(), "audio/wav", "wav", nil
}

func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			continue
		}
		if r == ' ' || r == '\t' {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
