package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func openaiCompatConfigured(cfg taijicfg.TTSConfig) bool {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return false
	}
	if env := strings.TrimSpace(cfg.APIKeyEnv); env != "" && strings.TrimSpace(os.Getenv(env)) == "" {
		return false
	}
	return true
}

func synthesizeOpenAICompat(ctx context.Context, cfg *taijicfg.Config, script string) ([]byte, string, string, error) {
	ttsCfg := cfg.ResolvedTTS()
	base := strings.TrimRight(strings.TrimSpace(ttsCfg.BaseURL), "/")
	if base == "" {
		return nil, "", "", fmt.Errorf("tts.base_url not configured")
	}
	model := strings.TrimSpace(ttsCfg.Model)
	if model == "" {
		model = "tts-1"
	}
	voice := strings.TrimSpace(ttsCfg.Voice)
	if voice == "" {
		voice = "alloy"
	}
	payload := map[string]any{
		"model":           model,
		"input":           script,
		"voice":           voice,
		"response_format": "wav",
		"speed":           ttsCfg.SpeedOrDefault(),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, "", "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, base+"/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if env := strings.TrimSpace(ttsCfg.APIKeyEnv); env != "" {
		key := strings.TrimSpace(os.Getenv(env))
		if key == "" {
			return nil, "", "", fmt.Errorf("tts.api_key_env %s is empty", env)
		}
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", "", fmt.Errorf("tts request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	if err != nil {
		return nil, "", "", fmt.Errorf("read tts response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 240 {
			msg = msg[:240]
		}
		return nil, "", "", fmt.Errorf("tts HTTP %d: %s", resp.StatusCode, msg)
	}
	ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if ct == "" {
		ct = "audio/wav"
	}
	format := "wav"
	if strings.Contains(ct, "mpeg") || strings.Contains(ct, "mp3") {
		format = "mp3"
	} else if strings.Contains(ct, "ogg") {
		format = "ogg"
	}
	return data, ct, format, nil
}
