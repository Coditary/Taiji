package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/stt"
	"github.com/coditary/wuji-core/pkg/driver/dummy"
)

const sttMaxStreamDuration = 5 * time.Minute

func newSTTStreamContext(_ context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), sttMaxStreamDuration)
}

type sttToggleResult struct {
	Recording bool   `json:"recording"`
	Text      string `json:"text,omitempty"`
	Error     string `json:"error,omitempty"`
}

func sttCaptureStopResult(text, lastErr string) sttToggleResult {
	text = strings.TrimSpace(text)
	if text != "" {
		return sttToggleResult{Text: text}
	}
	if errText := strings.TrimSpace(lastErr); errText != "" {
		return sttToggleResult{Error: errText}
	}
	return sttToggleResult{Error: "no speech detected"}
}

func sttStreamErrorFatal(err error) bool {
	if err == nil {
		return false
	}
	return !strings.Contains(strings.ToLower(err.Error()), "empty transcription")
}

func sttTerminalStartError(configured, active, statusErr string) string {
	configured = strings.TrimSpace(configured)
	active = strings.TrimSpace(active)
	statusErr = strings.TrimSpace(statusErr)
	if configured == "browser" || active == "browser" {
		if statusErr != "" {
			return statusErr
		}
		return "browser STT is not available in the terminal"
	}
	if active == "" || active == "none" {
		if statusErr != "" {
			return statusErr
		}
		return "no STT backend available"
	}
	return ""
}

func sttTerminalActiveBackend(configured, active string) string {
	if strings.TrimSpace(active) == "browser" {
		return "none"
	}
	return active
}

func (h *runtimeHandle) rememberSTTError(err error) {
	if h == nil || err == nil {
		return
	}
	h.sttMu.Lock()
	h.sttLastErr = err.Error()
	h.sttMu.Unlock()
}

func (h *runtimeHandle) runSTTStream(ctx context.Context) {
	cfg := h.cfg.ResolvedSTT()
	pcmStream, err := stt.StartPCMStream(cfg)
	if err != nil {
		h.rememberSTTError(err)
		h.sttMu.Lock()
		h.sttStreamCancel = nil
		h.sttMu.Unlock()
		h.emitSTTStopped(err.Error())
		return
	}

	// Interrupt ffmpeg when Stop is pressed so any buffered audio drains cleanly
	// and RunLiveStream flushes the final utterance before returning.
	streamExited := make(chan struct{})
	stopDone := make(chan struct{})
	go func() {
		defer close(stopDone)
		select {
		case <-ctx.Done():
			pcmStream.Stop()
		case <-streamExited:
		}
	}()

	tmpDir, err := os.MkdirTemp("", "taiji-stt-live-*")
	if err != nil {
		close(streamExited)
		pcmStream.Stop()
		<-stopDone
		h.rememberSTTError(err)
		return
	}
	defer os.RemoveAll(tmpDir)
	wavPath := filepath.Join(tmpDir, "utterance.wav")

	streamCfg := stt.DefaultLiveStreamConfig(cfg)
	streamCfg.OnLevel = func(level float64, speaking bool) {
		h.emitSTTLevel(level, speaking)
	}
	accum, runErr := stt.RunLiveStream(
		ctx,
		pcmStream.Chunks(),
		pcmStream.SampleRate(),
		streamCfg,
		func(callCtx context.Context, pcm []byte) (string, error) {
			if err := stt.WriteWAVFile(wavPath, pcm, pcmStream.SampleRate()); err != nil {
				return "", err
			}
			return stt.TranscribeFile(callCtx, h.cfg, wavPath)
		},
		func(partial string) {
			h.emitSTTPartial(partial)
		},
	)
	close(streamExited)
	pcmStream.Stop()
	<-stopDone

	if runErr != nil && sttStreamErrorFatal(runErr) {
		h.rememberSTTError(runErr)
	} else if capErr := pcmStream.Err(); capErr != nil {
		h.rememberSTTError(capErr)
	}
	h.sttMu.Lock()
	h.sttAccum = accum
	lastErr := h.sttLastErr
	unexpectedExit := ctx.Err() == nil
	if unexpectedExit {
		h.sttStreamCancel = nil
	}
	h.sttMu.Unlock()
	if unexpectedExit {
		h.emitSTTStopped(lastErr)
	}
}

func (h *runtimeHandle) sttToggle(ctx context.Context) sttToggleResult {
	if h == nil || h.cfg == nil {
		return sttToggleResult{Error: "runtime not ready"}
	}
	if !h.cfg.ResolvedSTT().EnabledOrDefault() {
		return sttToggleResult{Error: "speech input is disabled in settings"}
	}

	h.sttMu.Lock()
	if h.sttStreamCancel != nil {
		cancel := h.sttStreamCancel
		h.sttStreamCancel = nil
		h.sttMu.Unlock()
		cancel()
		if h.sttStreamDone != nil {
			select {
			case <-h.sttStreamDone:
			case <-time.After(30 * time.Second):
			}
		}
		h.sttMu.Lock()
		text := strings.TrimSpace(h.sttAccum)
		lastErr := h.sttLastErr
		h.sttAccum = ""
		h.sttLastErr = ""
		h.sttMu.Unlock()
		out := sttCaptureStopResult(text, lastErr)
		out.Recording = false
		return out
	}

	h.sttMu.Unlock()
	statusCtx, statusCancel := context.WithTimeout(ctx, 8*time.Second)
	status, _ := stt.Status(statusCtx, h.cfg)
	statusCancel()
	configured := h.cfg.ResolvedSTT().BackendOrDefault()
	if msg := sttTerminalStartError(configured, status.ActiveBackend, status.Error); msg != "" {
		return sttToggleResult{Error: msg}
	}

	h.sttMu.Lock()
	if h.sttStreamCancel != nil {
		h.sttMu.Unlock()
		return sttToggleResult{Recording: true}
	}
	streamCtx, cancel := newSTTStreamContext(ctx)
	h.sttStreamCancel = cancel
	h.sttStreamDone = make(chan struct{})
	h.sttAccum = ""
	h.sttLastErr = ""
	h.sttMu.Unlock()

	go func() {
		defer cancel()
		h.runSTTStream(streamCtx)
		close(h.sttStreamDone)
	}()

	return sttToggleResult{Recording: true}
}

func sttRecording(h *runtimeHandle) bool {
	if h == nil {
		return false
	}
	h.sttMu.Lock()
	defer h.sttMu.Unlock()
	return h.sttStreamCancel != nil
}

func fillSTTSettings(h *runtimeHandle, out *settingsPayload) {
	if h == nil || h.cfg == nil || out == nil {
		return
	}
	sttCfg := h.cfg.ResolvedSTT()
	out.STTEnabled = sttCfg.EnabledOrDefault()
	out.STTBackend = sttCfg.BackendOrDefault()
	out.STTBaseURL = strings.TrimSpace(sttCfg.BaseURL)
	out.STTAPIKeyEnv = strings.TrimSpace(sttCfg.APIKeyEnv)
	out.STTCommand = strings.TrimSpace(sttCfg.Command)
	out.STTDriver = strings.TrimSpace(sttCfg.Driver)
	if out.STTDriver == "" || strings.EqualFold(out.STTDriver, "dummy") {
		out.STTDriver = stt.ResolveDriver(h.cfg)
	}
	out.STTModel = strings.TrimSpace(sttCfg.Model)
	out.STTLanguage = strings.TrimSpace(sttCfg.Language)
	if out.STTLanguage == "" {
		out.STTLanguage = "auto"
	}
	out.STTIndicatorMode = sttCfg.IndicatorModeOrDefault()
	out.STTQuality = strings.TrimSpace(sttCfg.Quality)
	out.STTTrimSilence = sttCfg.TrimSilenceOrDefault()
	out.STTSilenceLevel = sttCfg.SilenceLevel
	out.STTCaptureDevice = strings.TrimSpace(sttCfg.CaptureDevice)
	if out.STTCaptureDevice == "" {
		out.STTCaptureDevice = "default"
	}
	out.STTSampleRate = sttCfg.SampleRate
	if out.STTSampleRate <= 0 {
		out.STTSampleRate = 16000
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	status, _ := stt.Status(ctx, h.cfg)
	out.STTActiveBackend = sttTerminalActiveBackend(sttCfg.BackendOrDefault(), status.ActiveBackend)
	if status.DriversError != "" {
		out.STTDriversError = status.DriversError
	} else if status.Error != "" {
		out.STTDriversError = status.Error
	}
	if out.STTActiveBackend == "none" && out.STTDriversError == "" {
		if msg := sttTerminalStartError(sttCfg.BackendOrDefault(), status.ActiveBackend, status.Error); msg != "" {
			out.STTDriversError = msg
		}
	}
	for _, d := range status.Drivers {
		out.STTDriverOptions = append(out.STTDriverOptions, d.ID)
		out.STTDriverLabels = append(out.STTDriverLabels, d.Name)
	}
	if len(status.Models) > 0 {
		out.STTModelOptions = append([]string{""}, status.Models...)
	} else {
		out.STTModelOptions = []string{}
	}
	backend := sttCfg.BackendOrDefault()
	if (backend == "auto" || backend == "wuji") && len(out.STTDriverOptions) == 0 && out.STTDriversError == "" {
		out.STTDriversError = "no speech driver found — configure llama in ~/.wuji/config.yaml and set capability_drivers.text: llama"
	}
	if out.STTDriver == "" || strings.EqualFold(out.STTDriver, "dummy") {
		if pick := stt.ResolveDriver(h.cfg); pick != "" {
			out.STTDriver = pick
		}
	}
}

func applySTTSettings(cfg *taijicfg.Config, payload settingsPayload) {
	if cfg == nil {
		return
	}
	sttCfg := cfg.ResolvedSTT()
	enabled := payload.STTEnabled
	sttCfg.Enabled = &enabled
	if backend := strings.TrimSpace(payload.STTBackend); backend != "" {
		sttCfg.Backend = backend
	}
	sttCfg.Driver = strings.TrimSpace(payload.STTDriver)
	if isUndesiredSTTDriver(sttCfg.Driver) {
		sttCfg.Driver = stt.ResolveDriver(cfg)
	}
	sttCfg.Model = strings.TrimSpace(payload.STTModel)
	sttCfg.BaseURL = strings.TrimSpace(payload.STTBaseURL)
	sttCfg.APIKeyEnv = strings.TrimSpace(payload.STTAPIKeyEnv)
	sttCfg.Command = strings.TrimSpace(payload.STTCommand)
	sttCfg.Language = strings.TrimSpace(payload.STTLanguage)
	if mode := strings.ToLower(strings.TrimSpace(payload.STTIndicatorMode)); mode == "visual" || mode == "text" {
		sttCfg.IndicatorMode = mode
	}
	sttCfg.Quality = strings.TrimSpace(payload.STTQuality)
	trim := payload.STTTrimSilence
	sttCfg.TrimSilence = &trim
	sttCfg.SilenceLevel = payload.STTSilenceLevel
	sttCfg.CaptureDevice = strings.TrimSpace(payload.STTCaptureDevice)
	if payload.STTSampleRate > 0 {
		sttCfg.SampleRate = payload.STTSampleRate
	}
	cfg.STT = sttCfg
}

func isUndesiredSTTDriver(id string) bool {
	id = strings.TrimSpace(id)
	return id == "" || strings.EqualFold(id, dummy.DriverID)
}
