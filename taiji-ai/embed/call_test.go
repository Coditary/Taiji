package main

import (
	"context"
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/stt"
)

func TestCallBargeInCancelsRunAndPreventsTurnDoneReset(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runCanceled := false
	vad := stt.NewAdaptiveVAD(16000, stt.VADConfig{OnsetFrames: 2})
	// Simulate user starting to speak during barge-in so VAD has buffered audio.
	tone := make([]byte, 960)
	for i := 0; i < len(tone)/2; i++ {
		s := int16(0.25 * 32767.0 * math.Sin(2*math.Pi*400*float64(i)/16000.0))
		binary.LittleEndian.PutUint16(tone[i*2:i*2+2], uint16(s))
	}
	for i := 0; i < 4; i++ {
		_ = vad.Push(tone, false)
	}

	h := &runtimeHandle{
		callCancel: cancel,
		callState:  callStateSpeaking,
		callVAD:    vad,
		cancel: func() {
			runCanceled = true
		},
	}

	h.callBargeIn()
	if !runCanceled {
		t.Fatal("expected barge-in to cancel active LLM run")
	}
	if st, _ := h.callCurrentState(); st != callStateListening {
		t.Fatalf("expected listening after barge-in, got %s", st)
	}

	// Late turn-done from the cancelled LLM run MUST NOT wipe newly buffered VAD audio.
	for i := 0; i < 4; i++ {
		_ = vad.Push(tone, false)
	}
	h.callOnTurnDone()
	if flushed := vad.ForceFlush(); len(flushed) == 0 {
		t.Fatal("expected callOnTurnDone after barge-in to preserve buffered VAD audio")
	}
	_ = ctx
}

func TestCallHalfDuplexIgnoresSpeakerEchoAndRespectsCooldown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runCanceled := false
	vad := stt.NewAdaptiveVAD(16000, stt.VADConfig{
		OnsetFrames:   2,
		BargeInFrames: 2,
		BargeInBoost:  1.5,
	})
	h := &runtimeHandle{
		callCancel:         cancel,
		callState:          callStateSpeaking,
		callVAD:            vad,
		callAutoBargeIn:    false,
		callEchoGuardUntil: time.Now().Add(400 * time.Millisecond),
		cancel: func() {
			runCanceled = true
		},
	}

	// Loud speaker audio frame (would easily trip naive barge-in).
	loud := make([]byte, 960)
	for i := 0; i < len(loud); i += 2 {
		loud[i] = 0x00
		loud[i+1] = 0x35
	}
	if h.processCallPCMFrame(ctx, loud, 16000, vad) {
		t.Fatal("expected half-duplex mode to ignore speaker audio while speaking")
	}
	if runCanceled {
		t.Fatal("speaker echo must not cancel active LLM run in half-duplex mode")
	}
	if st, _ := h.callCurrentState(); st != callStateSpeaking {
		t.Fatalf("expected speaking state preserved, got %s", st)
	}

	// During post-TTS echo cooldown, listening must ignore residual room echo too.
	h.callMu.Lock()
	h.callState = callStateListening
	h.callEchoGuardUntil = time.Now().Add(400 * time.Millisecond)
	h.callMu.Unlock()
	for i := 0; i < 6; i++ {
		h.processCallPCMFrame(ctx, loud, 16000, vad)
	}
	if flushed := vad.ForceFlush(); len(flushed) != 0 {
		t.Fatalf("expected echo cooldown to discard residual echo, got %d bytes", len(flushed))
	}
}

func TestCallForceSendInterruptsWhileSpeaking(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	runCanceled := false
	vad := stt.NewAdaptiveVAD(16000, stt.VADConfig{OnsetFrames: 2})
	h := &runtimeHandle{
		callCancel: cancel,
		callState:  callStateSpeaking,
		callVAD:    vad,
		cancel: func() {
			runCanceled = true
		},
	}

	res := h.callForceSend()
	if !runCanceled {
		t.Fatal("expected ForceSend while speaking to interrupt active run")
	}
	if res.State != callStateListening {
		t.Fatalf("expected listening state after manual interrupt, got %s", res.State)
	}
}

func TestIsEchoCancelledDevice(t *testing.T) {
	if isEchoCancelledDevice("alsa_input.usb-Sennheiser_Sennheiser_Profile.mono-fallback") {
		t.Fatal("raw USB mic must not be treated as echo-cancelled")
	}
	if !isEchoCancelledDevice("echo-cancel-source") {
		t.Fatal("PipeWire echo-cancel source should enable auto barge-in")
	}
}

func TestCallSetMutedAndCaptionTruncation(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &runtimeHandle{
		callCancel: cancel,
		callState:  callStateListening,
		callVAD:    stt.NewAdaptiveVAD(16000, stt.VADConfig{}),
	}
	res := h.callSetMuted(true)
	if !res.Active || !res.Muted {
		t.Fatalf("expected active muted call, got %+v", res)
	}
	if _, muted := h.callCurrentState(); !muted {
		t.Fatal("expected callCurrentState muted=true")
	}
	got := truncateCallCaption("one   two\nthree  four  five  six", 16)
	if len([]rune(got)) > 16 {
		t.Fatalf("caption exceeded limit: %q", got)
	}
	_ = time.Second
}

func TestCallDisabledRejectsStartAndBargeInModes(t *testing.T) {
	disabled := false
	h := &runtimeHandle{
		cfg: &config.Config{
			Call: config.CallConfig{Enabled: &disabled},
		},
	}
	res := h.callStart(context.Background())
	if res.Active || res.Error == "" {
		t.Fatalf("expected callStart to reject when call_enabled=false, got %+v", res)
	}
	if !resolveCallAutoBargeIn("on", "alsa_input.raw-usb") {
		t.Fatal("barge_in=on should enable auto barge-in even without AEC device")
	}
	if resolveCallAutoBargeIn("off", "echo-cancel-source") {
		t.Fatal("barge_in=off should disable auto barge-in even with AEC device")
	}
	if resolveCallAutoBargeIn("auto", "alsa_input.raw-usb") {
		t.Fatal("barge_in=auto should stay off for raw mic")
	}
	if !resolveCallAutoBargeIn("auto", "echo-cancel-source") {
		t.Fatal("barge_in=auto should enable for AEC mic")
	}
}
