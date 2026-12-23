package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/stt"
	"github.com/coditary/taiji/internal/tts"
)

const (
	callStateIdle         = "idle"
	callStateListening    = "listening"
	callStateTranscribing = "transcribing"
	callStateThinking     = "thinking"
	callStateSpeaking     = "speaking"

	callMaxDuration     = 60 * time.Minute
	callLevelThrottle   = 60 * time.Millisecond
	callCaptionThrottle = 90 * time.Millisecond
	callChimeThrottle   = 900 * time.Millisecond
	callEchoCooldown    = 550 * time.Millisecond
	callInterruptGuard  = 180 * time.Millisecond
)

func isEchoCancelledDevice(device string) bool {
	lower := strings.ToLower(strings.TrimSpace(device))
	return strings.Contains(lower, "echo-cancel") || strings.Contains(lower, "echo_cancel") ||
		strings.Contains(lower, "webrtc-aec") || strings.Contains(lower, "aec")
}

func resolveCallAutoBargeIn(mode, captureDevice string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "on":
		return true
	case "off":
		return false
	default:
		return isEchoCancelledDevice(captureDevice)
	}
}

func fillCallSettings(h *runtimeHandle, out *settingsPayload) {
	if h == nil || h.cfg == nil || out == nil {
		return
	}
	cc := h.cfg.ResolvedCall()
	enabled := cc.EnabledOrDefault()
	chime := cc.ToolChimeOrDefault()
	prompt := cc.VoicePromptOrDefault()
	cooldown := cc.EchoCooldownMSOrDefault()
	out.CallEnabled = &enabled
	out.CallSilenceMS = cc.SilenceMSOrDefault()
	out.CallBargeIn = cc.BargeInOrDefault()
	out.CallEchoCooldownMS = &cooldown
	out.CallToolChime = &chime
	out.CallVoicePrompt = &prompt
}

func applyCallSettings(cfg *taijicfg.Config, payload settingsPayload) {
	if cfg == nil {
		return
	}
	cc := cfg.ResolvedCall()
	if payload.CallEnabled != nil {
		v := *payload.CallEnabled
		cc.Enabled = &v
	}
	if payload.CallSilenceMS > 0 {
		ms := payload.CallSilenceMS
		if ms < taijicfg.MinCallSilenceMS {
			ms = taijicfg.MinCallSilenceMS
		} else if ms > taijicfg.MaxCallSilenceMS {
			ms = taijicfg.MaxCallSilenceMS
		}
		cc.SilenceMS = ms
	}
	if b := strings.ToLower(strings.TrimSpace(payload.CallBargeIn)); b == "auto" || b == "on" || b == "off" {
		cc.BargeIn = b
	}
	if payload.CallEchoCooldownMS != nil {
		ms := *payload.CallEchoCooldownMS
		if ms < taijicfg.MinCallEchoCooldownMS {
			ms = taijicfg.MinCallEchoCooldownMS
		} else if ms > taijicfg.MaxCallEchoCooldownMS {
			ms = taijicfg.MaxCallEchoCooldownMS
		}
		cc.EchoCooldownMS = &ms
	}
	if payload.CallToolChime != nil {
		v := *payload.CallToolChime
		cc.ToolChime = &v
	}
	if payload.CallVoicePrompt != nil {
		v := *payload.CallVoicePrompt
		cc.VoicePrompt = &v
	}
	cfg.Call = cc
}

type callActionResult struct {
	Active bool   `json:"active"`
	State  string `json:"state"`
	Muted  bool   `json:"muted,omitempty"`
	Error  string `json:"error,omitempty"`
}

func (h *runtimeHandle) isCallActive() bool {
	if h == nil {
		return false
	}
	h.callMu.Lock()
	defer h.callMu.Unlock()
	return h.callCancel != nil && h.callState != "" && h.callState != callStateIdle
}

func (h *runtimeHandle) callCurrentState() (string, bool) {
	if h == nil {
		return callStateIdle, false
	}
	h.callMu.Lock()
	defer h.callMu.Unlock()
	if h.callState == "" {
		return callStateIdle, h.callMuted
	}
	return h.callState, h.callMuted
}

func (h *runtimeHandle) emitCallState(state string, muted bool, caption, errMsg string) {
	if h == nil {
		return
	}
	if state == "" {
		state = callStateIdle
	}
	h.emitCallEvent(map[string]any{
		"type":    "call_state",
		"state":   state,
		"muted":   muted,
		"caption": strings.TrimSpace(caption),
		"error":   strings.TrimSpace(errMsg),
	})
}

func (h *runtimeHandle) emitCallLevel(level float64, speaking bool) {
	if h == nil {
		return
	}
	h.emitCallEvent(map[string]any{
		"type":     "call_level",
		"level":    level,
		"speaking": speaking,
	})
}

func (h *runtimeHandle) emitCallUtterance(text string) {
	text = strings.TrimSpace(text)
	if h == nil || text == "" {
		return
	}
	h.emitCallEvent(map[string]any{
		"type": "call_utterance",
		"text": text,
	})
}

func truncateCallCaption(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	if maxRunes <= 0 {
		maxRunes = 72
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[len(runes)-maxRunes:])
}

func (h *runtimeHandle) callStart(ctx context.Context) callActionResult {
	if h == nil || h.cfg == nil {
		return callActionResult{State: callStateIdle, Error: "runtime not ready"}
	}
	callCfg := h.cfg.ResolvedCall()
	if !callCfg.EnabledOrDefault() {
		return callActionResult{State: callStateIdle, Error: "voice calls are disabled in settings"}
	}
	if !h.cfg.ResolvedSTT().EnabledOrDefault() {
		return callActionResult{State: callStateIdle, Error: "speech input is disabled in settings"}
	}

	h.callMu.Lock()
	if h.callCancel != nil {
		st := h.callState
		muted := h.callMuted
		h.callMu.Unlock()
		return callActionResult{Active: true, State: st, Muted: muted}
	}
	h.callMu.Unlock()

	statusCtx, statusCancel := context.WithTimeout(ctx, 8*time.Second)
	status, _ := stt.Status(statusCtx, h.cfg)
	statusCancel()
	configured := h.cfg.ResolvedSTT().BackendOrDefault()
	if msg := sttTerminalStartError(configured, status.ActiveBackend, status.Error); msg != "" {
		return callActionResult{State: callStateIdle, Error: msg}
	}

	// Ensure no competing dictation stream or standalone TTS playback owns audio.
	h.sttMu.Lock()
	sttCancel := h.sttStreamCancel
	h.sttStreamCancel = nil
	sttDone := h.sttStreamDone
	h.sttMu.Unlock()
	if sttCancel != nil {
		sttCancel()
		if sttDone != nil {
			select {
			case <-sttDone:
			case <-time.After(2 * time.Second):
			}
		}
	}
	h.ttsStop()

	sttCfg := h.cfg.ResolvedSTT()
	sampleRate := sttCfg.SampleRate
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	frameBytes := int(float64(sampleRate)*stt.VADFrameDuration.Seconds()) * 2
	if frameBytes < 128 {
		frameBytes = 960
	}
	pcmStream, err := stt.StartPCMStreamWithChunk(sttCfg, frameBytes)
	if err != nil {
		return callActionResult{State: callStateIdle, Error: err.Error()}
	}

	streamCfg := stt.DefaultLiveStreamConfig(sttCfg)
	vad := stt.NewAdaptiveVAD(pcmStream.SampleRate(), stt.VADConfig{
		CommitSilence: time.Duration(callCfg.SilenceMSOrDefault()) * time.Millisecond,
		PreRoll:       210 * time.Millisecond,
		MinUtterance:  280 * time.Millisecond,
		MinVoiced:     180 * time.Millisecond,
		MinSpeechRMS:  streamCfg.MinSpeechRMS,
		OnsetFrames:   4,
		BargeInFrames: 6,
		BargeInBoost:  2.4,
	})

	callCtx, callCancel := context.WithTimeout(context.Background(), callMaxDuration)
	doneCh := make(chan struct{})

	h.callMu.Lock()
	if h.callCancel != nil {
		st := h.callState
		muted := h.callMuted
		h.callMu.Unlock()
		callCancel()
		pcmStream.Stop()
		return callActionResult{Active: true, State: st, Muted: muted}
	}
	h.callCancel = callCancel
	h.callDone = doneCh
	h.callState = callStateListening
	h.callMuted = false
	h.callAutoBargeIn = resolveCallAutoBargeIn(callCfg.BargeInOrDefault(), sttCfg.CaptureDevice)
	h.callEchoGuardUntil = time.Time{}
	h.callVAD = vad
	h.callQueue = nil
	h.callCaption = ""
	h.callRawCaption = ""
	h.callMu.Unlock()

	h.emitCallState(callStateListening, false, "", "")

	go func() {
		defer close(doneCh)
		defer callCancel()
		h.runCallLoop(callCtx, pcmStream, vad)
	}()

	return callActionResult{Active: true, State: callStateListening}
}

func (h *runtimeHandle) callStop() callActionResult {
	if h == nil {
		return callActionResult{State: callStateIdle}
	}
	h.callMu.Lock()
	cancel := h.callCancel
	done := h.callDone
	queue := h.callQueue
	state := h.callState
	h.callCancel = nil
	h.callDone = nil
	h.callQueue = nil
	h.callVAD = nil
	h.callState = callStateIdle
	h.callMuted = false
	h.callCaption = ""
	h.callRawCaption = ""
	h.callMu.Unlock()

	if queue != nil {
		queue.Stop()
	}
	if cancel != nil {
		cancel()
	}
	if state == callStateThinking || state == callStateSpeaking {
		h.mu.Lock()
		runCancel := h.cancel
		h.mu.Unlock()
		if runCancel != nil {
			runCancel()
		}
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	h.emitCallState(callStateIdle, false, "", "")
	return callActionResult{Active: false, State: callStateIdle}
}

func (h *runtimeHandle) callSetMuted(muted bool) callActionResult {
	if h == nil {
		return callActionResult{State: callStateIdle}
	}
	h.callMu.Lock()
	if h.callCancel == nil {
		h.callMu.Unlock()
		return callActionResult{State: callStateIdle}
	}
	h.callMuted = muted
	if muted && h.callVAD != nil {
		h.callVAD.Reset()
	}
	st := h.callState
	capText := h.callCaption
	h.callMu.Unlock()
	h.emitCallState(st, muted, capText, "")
	if muted {
		h.emitCallLevel(0, false)
	}
	return callActionResult{Active: true, State: st, Muted: muted}
}

func (h *runtimeHandle) callForceSend() callActionResult {
	if h == nil {
		return callActionResult{State: callStateIdle}
	}
	h.callMu.Lock()
	if h.callCancel == nil || h.callVAD == nil {
		h.callMu.Unlock()
		return callActionResult{State: callStateIdle}
	}
	st := h.callState
	muted := h.callMuted
	if st == callStateThinking || st == callStateSpeaking {
		h.callMu.Unlock()
		h.callBargeIn()
		return callActionResult{Active: true, State: callStateListening, Muted: muted}
	}
	if st != callStateListening || muted {
		h.callMu.Unlock()
		return callActionResult{Active: true, State: st, Muted: muted}
	}
	pcm := h.callVAD.ForceFlush()
	rate := 16000
	if h.cfg != nil && h.cfg.ResolvedSTT().SampleRate > 0 {
		rate = h.cfg.ResolvedSTT().SampleRate
	}
	h.callMu.Unlock()

	if len(pcm) > 0 {
		go h.handleCallUtterance(context.Background(), pcm, rate)
	}
	return callActionResult{Active: true, State: st, Muted: muted}
}

func (h *runtimeHandle) processCallPCMFrame(ctx context.Context, chunk []byte, sampleRate int, vad stt.VoiceDetector) bool {
	h.callMu.Lock()
	state := h.callState
	muted := h.callMuted
	active := h.callCancel != nil
	autoBargeIn := h.callAutoBargeIn
	echoGuardUntil := h.callEchoGuardUntil
	h.callMu.Unlock()
	if !active || muted {
		return false
	}
	now := time.Now()
	switch state {
	case callStateListening:
		if !echoGuardUntil.IsZero() && now.Before(echoGuardUntil) {
			return false
		}
		ev := vad.Push(chunk, false)
		if len(ev.Utterance) > 0 {
			go h.handleCallUtterance(ctx, ev.Utterance, sampleRate)
			return true
		}
		return false
	case callStateThinking, callStateSpeaking:
		if !autoBargeIn {
			return false
		}
		ev := vad.Push(chunk, true)
		if ev.BargeIn {
			h.callBargeIn()
			return true
		}
		return false
	default:
		return false
	}
}

func (h *runtimeHandle) runCallLoop(ctx context.Context, pcmStream *stt.PCMStream, vad stt.VoiceDetector) {
	stopDone := make(chan struct{})
	exitCh := make(chan struct{})
	go func() {
		defer close(stopDone)
		select {
		case <-ctx.Done():
			pcmStream.Stop()
		case <-exitCh:
		}
	}()

	var lastLevelEmit time.Time
	for chunk := range pcmStream.Chunks() {
		if ctx.Err() != nil {
			break
		}
		h.callMu.Lock()
		state := h.callState
		muted := h.callMuted
		active := h.callCancel != nil
		autoBargeIn := h.callAutoBargeIn
		echoGuardUntil := h.callEchoGuardUntil
		h.callMu.Unlock()
		if !active {
			break
		}

		now := time.Now()
		if muted || ((state == callStateThinking || state == callStateSpeaking) && !autoBargeIn) ||
			(state == callStateListening && !echoGuardUntil.IsZero() && now.Before(echoGuardUntil)) {
			// During AI speaking, PlayAudioBytesWithLevels emits the real TTS waveform.
			// Do not overwrite those levels with zeros from the muted mic path.
			if state != callStateSpeaking && now.Sub(lastLevelEmit) >= callLevelThrottle {
				lastLevelEmit = now
				h.emitCallLevel(0, false)
			}
			continue
		}

		switch state {
		case callStateListening:
			ev := vad.Push(chunk, false)
			if now.Sub(lastLevelEmit) >= callLevelThrottle {
				lastLevelEmit = now
				h.emitCallLevel(ev.Level, ev.Speaking)
			}
			if len(ev.Utterance) > 0 {
				go h.handleCallUtterance(ctx, ev.Utterance, pcmStream.SampleRate())
			}

		case callStateThinking, callStateSpeaking:
			ev := vad.Push(chunk, true)
			if now.Sub(lastLevelEmit) >= callLevelThrottle {
				lastLevelEmit = now
				h.emitCallLevel(ev.Level, ev.Speaking)
			}
			if ev.BargeIn {
				h.callBargeIn()
			}

		default:
			if now.Sub(lastLevelEmit) >= callLevelThrottle {
				lastLevelEmit = now
				lvl, _ := stt.NormalizeAudioLevel(stt.PCMRMS(chunk), 0.006)
				h.emitCallLevel(lvl, false)
			}
		}
	}

	close(exitCh)
	pcmStream.Stop()
	<-stopDone

	h.callMu.Lock()
	unexpected := ctx.Err() == nil && h.callCancel != nil
	if unexpected {
		h.callCancel = nil
		h.callState = callStateIdle
		h.callVAD = nil
		if h.callQueue != nil {
			h.callQueue.Stop()
			h.callQueue = nil
		}
	}
	h.callMu.Unlock()

	if unexpected {
		errMsg := ""
		if err := pcmStream.Err(); err != nil {
			errMsg = err.Error()
		}
		h.emitCallState(callStateIdle, false, "", errMsg)
	}
}

func (h *runtimeHandle) handleCallUtterance(ctx context.Context, pcm []byte, sampleRate int) {
	h.callMu.Lock()
	if h.callCancel == nil || h.callState != callStateListening {
		h.callMu.Unlock()
		return
	}
	h.callState = callStateTranscribing
	h.callCaption = ""
	h.callRawCaption = ""
	muted := h.callMuted
	h.callMu.Unlock()
	h.emitCallState(callStateTranscribing, muted, "", "")

	tmpDir, err := os.MkdirTemp("", "taiji-call-utt-*")
	if err != nil {
		h.callReturnToListening(err.Error())
		return
	}
	defer os.RemoveAll(tmpDir)
	wavPath := filepath.Join(tmpDir, "utterance.wav")
	if err := stt.WriteWAVFile(wavPath, pcm, sampleRate); err != nil {
		h.callReturnToListening(err.Error())
		return
	}

	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	rawText, err := stt.TranscribeFile(callCtx, h.cfg, wavPath)
	cancel()
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "empty transcription") {
			h.callReturnToListening("")
			return
		}
		h.callReturnToListening(err.Error())
		return
	}
	cleaned := stt.CleanTranscriptText(rawText)
	if cleaned == "" {
		h.callReturnToListening("")
		return
	}

	h.callMu.Lock()
	if h.callCancel == nil {
		h.callMu.Unlock()
		return
	}
	h.callState = callStateThinking
	h.callCaption = ""
	h.callRawCaption = ""
	muted = h.callMuted
	h.callMu.Unlock()

	h.emitCallState(callStateThinking, muted, "", "")
	h.emitCallUtterance(cleaned)
}

func (h *runtimeHandle) callReturnToListening(errMsg string) {
	h.callMu.Lock()
	if h.callCancel == nil {
		h.callMu.Unlock()
		return
	}
	h.callState = callStateListening
	h.callCaption = ""
	h.callRawCaption = ""
	if h.callVAD != nil {
		h.callVAD.Reset()
	}
	muted := h.callMuted
	h.callMu.Unlock()
	h.emitCallState(callStateListening, muted, "", errMsg)
}

func (h *runtimeHandle) callBargeIn() {
	h.callMu.Lock()
	if h.callCancel == nil {
		h.callMu.Unlock()
		return
	}
	queue := h.callQueue
	h.callQueue = nil
	h.callState = callStateListening
	h.callCaption = ""
	h.callRawCaption = ""
	if h.callVAD != nil && !h.callAutoBargeIn {
		h.callVAD.Reset()
		h.callEchoGuardUntil = time.Now().Add(callInterruptGuard)
	}
	muted := h.callMuted
	h.callMu.Unlock()

	if queue != nil {
		queue.Stop()
	}
	h.mu.Lock()
	runCancel := h.cancel
	h.mu.Unlock()
	if runCancel != nil {
		runCancel()
	}
	h.emitCallState(callStateListening, muted, "", "")
}

func (h *runtimeHandle) callOnToolStart() {
	if h == nil || h.cfg == nil {
		return
	}
	h.callMu.Lock()
	if h.callCancel == nil || h.callState == callStateSpeaking || time.Since(h.callChimeAt) < callChimeThrottle {
		h.callMu.Unlock()
		return
	}
	h.callChimeAt = time.Now()
	ttsEnabled := h.cfg.ResolvedTTS().EnabledOrDefault()
	chimeEnabled := h.cfg.ResolvedCall().ToolChimeOrDefault()
	h.callMu.Unlock()

	if !ttsEnabled || !chimeEnabled {
		return
	}
	go func() {
		tmpDir, err := os.MkdirTemp("", "taiji-chime-*")
		if err != nil {
			return
		}
		defer os.RemoveAll(tmpDir)
		wavPath := filepath.Join(tmpDir, "tick.wav")
		if err := stt.WriteWAVFile(wavPath, tts.GenerateToolChimePCM(16000), 16000); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = tts.PlayAudioFile(ctx, wavPath)
	}()
}

func (h *runtimeHandle) callOnDelta(delta string) {
	if h == nil || h.cfg == nil || delta == "" {
		return
	}
	h.callMu.Lock()
	if h.callCancel == nil {
		h.callMu.Unlock()
		return
	}
	h.callRawCaption += delta
	caption := truncateCallCaption(h.callRawCaption, 64)
	h.callCaption = caption
	emitCaption := time.Since(h.callCaptionAt) >= callCaptionThrottle
	if emitCaption {
		h.callCaptionAt = time.Now()
	}
	queue := h.callQueue
	stateChanged := false
	ttsEnabled := h.cfg.ResolvedTTS().EnabledOrDefault()
	if queue == nil && ttsEnabled && (h.callState == callStateThinking || h.callState == callStateSpeaking) {
		lang := h.cfg.ResolvedTTS().Language
		cfg := h.cfg
		queue = tts.NewLiveSentenceQueue(lang,
			func(ctx context.Context, text string) (tts.SynthResult, error) {
				return tts.Synthesize(ctx, cfg, text)
			},
			func(ctx context.Context, res tts.SynthResult) error {
				if res.Backend == "browser" {
					return nil
				}
				return tts.PlayAudioBytesWithLevels(ctx, res.Audio, res.Format, func(level float64, speaking bool) {
					h.emitCallLevel(level, speaking)
				})
			},
		)
		h.callQueue = queue
		h.callState = callStateSpeaking
		stateChanged = true
	} else if h.callState == callStateThinking {
		h.callState = callStateSpeaking
		stateChanged = true
	}
	st := h.callState
	muted := h.callMuted
	h.callMu.Unlock()

	if queue != nil {
		queue.Push(delta)
	}
	if stateChanged || emitCaption {
		h.emitCallState(st, muted, caption, "")
	}
}

func (h *runtimeHandle) callOnTurnDone() {
	if h == nil {
		return
	}
	h.callMu.Lock()
	if h.callCancel == nil {
		h.callMu.Unlock()
		return
	}
	queue := h.callQueue
	state := h.callState
	h.callMu.Unlock()

	if queue == nil {
		// Only transition back if we are still in thinking/speaking; if barge-in
		// already moved us to listening, do NOT reset the VAD buffer!
		if state == callStateThinking || state == callStateSpeaking {
			h.callReturnToListening("")
		}
		return
	}

	queue.Flush()
	go func(q *tts.LiveSentenceQueue) {
		err := q.Wait(2 * time.Minute)
		h.callMu.Lock()
		if h.callCancel == nil || h.callQueue != q {
			// Barge-in or hang-up already took over.
			h.callMu.Unlock()
			return
		}
		h.callQueue = nil
		h.callState = callStateListening
		h.callCaption = ""
		h.callRawCaption = ""
		cooldown := callEchoCooldown
		if h.cfg != nil {
			cooldown = time.Duration(h.cfg.ResolvedCall().EchoCooldownMSOrDefault()) * time.Millisecond
		}
		h.callEchoGuardUntil = time.Now().Add(cooldown)
		if h.callVAD != nil {
			h.callVAD.Reset()
		}
		muted := h.callMuted
		h.callMu.Unlock()

		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		h.emitCallState(callStateListening, muted, "", errMsg)
	}(queue)
}
