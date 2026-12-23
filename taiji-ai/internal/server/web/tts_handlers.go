package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/tts"
	taijicfg "github.com/coditary/taiji/internal/config"
)

func fillWebTTSSettings(cfg *taijicfg.Config, out *WebSettings) {
	if cfg == nil || out == nil {
		return
	}
	ttsCfg := cfg.ResolvedTTS()
	out.TTSEnabled = ttsCfg.EnabledOrDefault()
	out.TTSBackend = ttsCfg.BackendOrDefault()
	out.TTSDriver = ttsCfg.Driver
	out.TTSModel = ttsCfg.Model
	out.TTSVoice = ttsCfg.Voice
	out.TTSLanguage = ttsCfg.Language
	out.TTSSpeed = ttsCfg.SpeedOrDefault()
	out.TTSBaseURL = ttsCfg.BaseURL
	out.TTSAPIKeyEnv = ttsCfg.APIKeyEnv
	out.TTSCommand = ttsCfg.Command
	out.TTSDriverOptions = []string{}
	out.TTSModelOptions = []string{}
	out.TTSVoiceOptions = []string{}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	status, _ := tts.Status(ctx, cfg)
	out.TTSActiveBackend = status.ActiveBackend
	if out.TTSActiveBackend == "" {
		out.TTSActiveBackend = "none"
	}
	out.TTSDriversError = status.DriversError
	if status.Error != "" && out.TTSDriversError == "" {
		out.TTSDriversError = status.Error
	}
	for _, d := range status.Drivers {
		if id := strings.TrimSpace(d.ID); id != "" {
			out.TTSDriverOptions = append(out.TTSDriverOptions, id)
		}
	}
	if len(status.Models) > 0 {
		out.TTSModelOptions = append([]string{""}, status.Models...)
	}
	if len(status.Voices) > 0 {
		out.TTSVoiceOptions = append([]string{""}, status.Voices...)
	}
	if out.TTSDriver != "" {
		found := false
		for _, id := range out.TTSDriverOptions {
			if id == out.TTSDriver {
				found = true
				break
			}
		}
		if !found {
			out.TTSDriverOptions = append(out.TTSDriverOptions, out.TTSDriver)
		}
	}
}

func clearWebTTSAdminFields(out *WebSettings) {
	if out == nil {
		return
	}
	out.TTSDriver = ""
	out.TTSModel = ""
	out.TTSDriverOptions = []string{}
	out.TTSModelOptions = []string{}
	out.TTSVoiceOptions = []string{}
	out.TTSBackend = ""
	out.TTSBaseURL = ""
	out.TTSAPIKeyEnv = ""
	out.TTSCommand = ""
	out.TTSDriversError = ""
	out.TTSActiveBackend = ""
}

type ttsSpeakRequest struct {
	Text     string  `json:"text"`
	Language string  `json:"language,omitempty"`
	Voice    string  `json:"voice,omitempty"`
	Speed    float32 `json:"speed,omitempty"`
}

func (s *Server) handleTTSStatus(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.rt == nil || s.rt.Config == nil {
		writeJSON(w, http.StatusServiceUnavailable, APIError{Error: "runtime not ready", Code: "unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	status, err := tts.Status(ctx, s.rt.Config)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "tts_status"})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleTTSScript(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.rt == nil || s.rt.Config == nil {
		writeJSON(w, http.StatusServiceUnavailable, APIError{Error: "runtime not ready", Code: "unavailable"})
		return
	}
	var req ttsSpeakRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid request body", Code: "bad_request"})
		return
	}
	ttsCfg := s.rt.Config.ResolvedTTS()
	lang := strings.TrimSpace(req.Language)
	if lang == "" {
		lang = ttsCfg.Language
	}
	script := tts.ToSpokenScript(req.Text, lang)
	sentences := tts.SplitSpokenSentences(script)
	if sentences == nil {
		sentences = []string{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	status, _ := tts.Status(ctx, s.rt.Config)
	cancel()
	writeJSON(w, http.StatusOK, map[string]any{
		"backend":   status.ActiveBackend,
		"script":    script,
		"sentences": sentences,
	})
}

func (s *Server) handleTTSSpeak(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.rt == nil || s.rt.Config == nil {
		writeJSON(w, http.StatusServiceUnavailable, APIError{Error: "runtime not ready", Code: "unavailable"})
		return
	}
	var req ttsSpeakRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid request body", Code: "bad_request"})
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "missing text", Code: "bad_request"})
		return
	}

	cfgCopy := *s.rt.Config
	ttsCfg := cfgCopy.ResolvedTTS()
	if lang := strings.TrimSpace(req.Language); lang != "" {
		ttsCfg.Language = lang
	}
	if voice := strings.TrimSpace(req.Voice); voice != "" {
		ttsCfg.Voice = voice
	}
	if req.Speed > 0 {
		ttsCfg.Speed = req.Speed
	}
	cfgCopy.TTS = ttsCfg

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, err := tts.Synthesize(ctx, &cfgCopy, req.Text)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, APIError{Error: err.Error(), Code: "tts_failed"})
		return
	}
	if res.Backend == "browser" {
		writeJSON(w, http.StatusOK, map[string]string{
			"backend": "browser",
			"script":  res.Script,
		})
		return
	}
	ct := res.ContentType
	if ct == "" {
		ct = "audio/wav"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Taiji-TTS-Backend", res.Backend)
	if res.Driver != "" {
		w.Header().Set("X-Taiji-TTS-Driver", res.Driver)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Audio)
}
