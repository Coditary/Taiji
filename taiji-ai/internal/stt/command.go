package stt

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"unicode"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func commandConfigured(stt taijicfg.STTConfig) bool {
	return strings.TrimSpace(stt.Command) != ""
}

func transcribeCommand(ctx context.Context, cfg *taijicfg.Config, audioPath string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config not loaded")
	}
	stt := cfg.ResolvedSTT()
	cmdline := strings.TrimSpace(stt.Command)
	if cmdline == "" {
		return "", fmt.Errorf("stt.command not configured")
	}
	args, err := splitCommandLine(cmdline)
	if err != nil {
		return "", err
	}
	if len(args) == 0 {
		return "", fmt.Errorf("stt.command not configured")
	}
	language := TranscriptionLanguage(stt.Language)
	model := strings.TrimSpace(stt.Model)
	for i, arg := range args {
		args[i] = replaceSTTPlaceholders(arg, audioPath, language, model)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if text != "" {
			return "", fmt.Errorf("stt command failed: %w (%s)", err, truncateSTT(text, 240))
		}
		return "", fmt.Errorf("stt command failed: %w", err)
	}
	if text == "" {
		return "", fmt.Errorf("empty transcription")
	}
	return text, nil
}

func replaceSTTPlaceholders(arg, audio, language, model string) string {
	arg = strings.ReplaceAll(arg, "{audio}", audio)
	arg = strings.ReplaceAll(arg, "{language}", language)
	arg = strings.ReplaceAll(arg, "{model}", model)
	return arg
}

func splitCommandLine(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inQuote := rune(0)
	escaped := false
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		args = append(args, cur.String())
		cur.Reset()
	}
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && inQuote != '\'' {
			escaped = true
			continue
		}
		if inQuote != 0 {
			if r == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteRune(r)
			continue
		}
		if r == '\'' || r == '"' {
			inQuote = r
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	if escaped || inQuote != 0 {
		return nil, fmt.Errorf("stt.command has unterminated quote")
	}
	flush()
	return args, nil
}

func truncateSTT(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
