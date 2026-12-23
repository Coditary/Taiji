package stt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

const openaiCompatTimeout = 60 * time.Second

func openaiCompatConfigured(stt taijicfg.STTConfig) bool {
	if strings.TrimSpace(stt.BaseURL) == "" {
		return false
	}
	if env := strings.TrimSpace(stt.APIKeyEnv); env != "" && strings.TrimSpace(os.Getenv(env)) == "" {
		return false
	}
	return true
}

func transcribeOpenAICompat(ctx context.Context, cfg *taijicfg.Config, audioPath string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config not loaded")
	}
	stt := cfg.ResolvedSTT()
	base := strings.TrimRight(strings.TrimSpace(stt.BaseURL), "/")
	if base == "" {
		return "", fmt.Errorf("stt.base_url not configured")
	}
	apiKey := ""
	if env := strings.TrimSpace(stt.APIKeyEnv); env != "" {
		apiKey = strings.TrimSpace(os.Getenv(env))
		if apiKey == "" {
			return "", fmt.Errorf("stt.api_key_env %s is empty", env)
		}
	}

	file, err := os.Open(audioPath)
	if err != nil {
		return "", fmt.Errorf("audio file: %w", err)
	}
	defer file.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filepath.Base(audioPath))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, file); err != nil {
		return "", err
	}
	model := strings.TrimSpace(stt.Model)
	if model == "" {
		model = "whisper-1"
	}
	if err := writer.WriteField("model", model); err != nil {
		return "", err
	}
	if lang := TranscriptionLanguage(stt.Language); lang != "" {
		if err := writer.WriteField("language", lang); err != nil {
			return "", err
		}
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	reqCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, openaiCompatTimeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, base+"/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("openai_compat request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(raw))
		if len(snippet) > 240 {
			snippet = snippet[:240]
		}
		if apiKey != "" {
			snippet = strings.ReplaceAll(snippet, apiKey, "[redacted]")
		}
		return "", fmt.Errorf("openai_compat status %d: %s", resp.StatusCode, snippet)
	}
	text := parseOpenAICompatText(raw)
	if text == "" {
		return "", fmt.Errorf("empty transcription")
	}
	return text, nil
}

func parseOpenAICompatText(raw []byte) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}
	var payload struct {
		Text       string `json:"text"`
		Transcript string `json:"transcript"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil {
		if t := strings.TrimSpace(payload.Text); t != "" {
			return t
		}
		if t := strings.TrimSpace(payload.Transcript); t != "" {
			return t
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		return ""
	}
	return trimmed
}
