package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/tts"
)

type ttsSpeakResult struct {
	Speaking bool   `json:"speaking"`
	Key      string `json:"key,omitempty"`
	Backend  string `json:"backend,omitempty"`
	Driver   string `json:"driver,omitempty"`
	Error    string `json:"error,omitempty"`
}

func (h *runtimeHandle) ttsStop() {
	if h == nil {
		return
	}
	h.ttsMu.Lock()
	cancel := h.ttsCancel
	h.ttsCancel = nil
	h.ttsKey = ""
	h.ttsLastErr = ""
	h.ttsMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (h *runtimeHandle) ttsStatus() ttsSpeakResult {
	if h == nil {
		return ttsSpeakResult{}
	}
	h.ttsMu.Lock()
	errText := h.ttsLastErr
	if errText != "" && h.ttsCancel == nil {
		h.ttsLastErr = ""
	}
	res := ttsSpeakResult{
		Speaking: h.ttsCancel != nil,
		Key:      h.ttsKey,
		Error:    errText,
	}
	h.ttsMu.Unlock()
	return res
}

func (h *runtimeHandle) ttsSpeak(_ context.Context, text, key string) ttsSpeakResult {
	if h == nil || h.cfg == nil {
		return ttsSpeakResult{Error: "runtime not ready"}
	}
	if !h.cfg.ResolvedTTS().EnabledOrDefault() {
		return ttsSpeakResult{Error: "text-to-speech is disabled in settings"}
	}
	key = strings.TrimSpace(key)
	// Toggle off if the same turn is already playing.
	h.ttsMu.Lock()
	alreadySame := h.ttsCancel != nil && key != "" && h.ttsKey == key
	prevCancel := h.ttsCancel
	h.ttsCancel = nil
	h.ttsKey = ""
	h.ttsLastErr = ""
	h.ttsMu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	if alreadySame {
		return ttsSpeakResult{Speaking: false, Key: key}
	}

	if strings.TrimSpace(text) == "" {
		return ttsSpeakResult{Error: "nothing to read aloud"}
	}

	playCtx, playCancel := context.WithCancel(context.Background())
	h.ttsMu.Lock()
	h.ttsCancel = playCancel
	h.ttsKey = key
	h.ttsLastErr = ""
	h.ttsMu.Unlock()

	// Stream sentence-by-sentence with prefetch so audio starts immediately on sentence 1.
	go func() {
		err := tts.StreamSynthesize(playCtx, h.cfg, text, func(_ int, res tts.SynthResult) error {
			if playCtx.Err() != nil {
				return playCtx.Err()
			}
			if res.Backend == "browser" {
				return fmt.Errorf("browser TTS is not available in the terminal")
			}
			return tts.PlayAudioBytes(playCtx, res.Audio, res.Format)
		})
		playCancel()
		h.ttsMu.Lock()
		if h.ttsKey == key {
			h.ttsCancel = nil
			h.ttsKey = ""
			if err != nil && playCtx.Err() == nil {
				h.ttsLastErr = err.Error()
			}
		}
		h.ttsMu.Unlock()
	}()

	return ttsSpeakResult{
		Speaking: true,
		Key:      key,
	}
}

func fillTTSSettings(h *runtimeHandle, out *settingsPayload) {
	if h == nil || h.cfg == nil || out == nil {
		return
	}
	ttsCfg := h.cfg.ResolvedTTS()
	out.TTSEnabled = ttsCfg.EnabledOrDefault()
	out.TTSBackend = ttsCfg.BackendOrDefault()
	out.TTSDriver = strings.TrimSpace(ttsCfg.Driver)
	out.TTSModel = strings.TrimSpace(ttsCfg.Model)
	out.TTSVoice = strings.TrimSpace(ttsCfg.Voice)
	out.TTSLanguage = strings.TrimSpace(ttsCfg.Language)
	if out.TTSLanguage == "" {
		out.TTSLanguage = "auto"
	}
	out.TTSSpeed = ttsCfg.SpeedOrDefault()
	out.TTSBaseURL = strings.TrimSpace(ttsCfg.BaseURL)
	out.TTSAPIKeyEnv = strings.TrimSpace(ttsCfg.APIKeyEnv)
	out.TTSCommand = strings.TrimSpace(ttsCfg.Command)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	status, _ := tts.Status(ctx, h.cfg)
	out.TTSActiveBackend = sttTerminalActiveBackend(ttsCfg.BackendOrDefault(), status.ActiveBackend)
	if out.TTSDriver == "" {
		out.TTSDriver = status.Driver
	}
	if status.DriversError != "" {
		out.TTSDriversError = status.DriversError
	} else if status.Error != "" {
		out.TTSDriversError = status.Error
	}
	for _, d := range status.Drivers {
		out.TTSDriverOptions = append(out.TTSDriverOptions, d.ID)
		out.TTSDriverLabels = append(out.TTSDriverLabels, d.Name)
	}
	if len(status.Models) > 0 {
		out.TTSModelOptions = append([]string{""}, status.Models...)
	} else {
		out.TTSModelOptions = []string{}
	}
	if len(status.Voices) > 0 {
		out.TTSVoiceOptions = append([]string{""}, status.Voices...)
	} else {
		out.TTSVoiceOptions = []string{}
	}
}

func applyTTSSettings(cfg *taijicfg.Config, payload settingsPayload) {
	if cfg == nil {
		return
	}
	ttsCfg := cfg.ResolvedTTS()
	enabled := payload.TTSEnabled
	ttsCfg.Enabled = &enabled
	if backend := strings.TrimSpace(payload.TTSBackend); backend != "" {
		ttsCfg.Backend = backend
	}
	ttsCfg.Driver = strings.TrimSpace(payload.TTSDriver)
	ttsCfg.Model = strings.TrimSpace(payload.TTSModel)
	ttsCfg.Voice = strings.TrimSpace(payload.TTSVoice)
	ttsCfg.Language = strings.TrimSpace(payload.TTSLanguage)
	if payload.TTSSpeed > 0 {
		ttsCfg.Speed = payload.TTSSpeed
	}
	ttsCfg.BaseURL = strings.TrimSpace(payload.TTSBaseURL)
	ttsCfg.APIKeyEnv = strings.TrimSpace(payload.TTSAPIKeyEnv)
	ttsCfg.Command = strings.TrimSpace(payload.TTSCommand)
	cfg.TTS = ttsCfg
}
