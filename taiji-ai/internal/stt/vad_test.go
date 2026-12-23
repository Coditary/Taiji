package stt

import (
	"encoding/binary"
	"math"
	"math/rand"
	"testing"
	"time"
)

func makeVADTonePCM(sampleRate int, dur time.Duration, freqHz, amp float64) []byte {
	n := int(float64(sampleRate) * dur.Seconds())
	buf := make([]byte, n*2)
	for i := 0; i < n; i++ {
		v := amp * math.Sin(2*math.Pi*freqHz*float64(i)/float64(sampleRate))
		sample := int16(v * 32767.0)
		binary.LittleEndian.PutUint16(buf[i*2:i*2+2], uint16(sample))
	}
	return buf
}

func makeVADSilencePCM(sampleRate int, dur time.Duration) []byte {
	n := int(float64(sampleRate) * dur.Seconds())
	return make([]byte, n*2)
}

func makeClickPCM(sampleRate int, dur time.Duration, amp float64) []byte {
	// Single-sample impulse + zero-filled frame mimics a sharp keyboard click.
	n := int(float64(sampleRate) * dur.Seconds())
	buf := make([]byte, n*2)
	if n > 0 {
		sample := int16(amp * 32767.0)
		binary.LittleEndian.PutUint16(buf[0:2], uint16(sample))
	}
	return buf
}

func TestAdaptiveVADDetectsSpeechAndCommitsAfterSilence(t *testing.T) {
	vad := NewAdaptiveVAD(16000, VADConfig{
		CommitSilence: 600 * time.Millisecond,
		PreRoll:       120 * time.Millisecond,
		OnsetFrames:   2,
	})

	// Feed ambient silence.
	for i := 0; i < 10; i++ {
		ev := vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
		if ev.SpeechStart || len(ev.Utterance) > 0 {
			t.Fatalf("unexpected speech event on silence frame %d: %+v", i, ev)
		}
	}

	// Feed 300ms of speech-like tone (400Hz @ 0.12 amp).
	started := false
	for i := 0; i < 10; i++ {
		ev := vad.Push(makeVADTonePCM(16000, 30*time.Millisecond, 400, 0.12), false)
		if ev.SpeechStart {
			started = true
		}
		if len(ev.Utterance) > 0 {
			t.Fatalf("committed too early during speech frame %d", i)
		}
	}
	if !started {
		t.Fatal("expected SpeechStart during voiced frames")
	}

	// Feed 750ms of silence -> must commit utterance once.
	var committed []byte
	for i := 0; i < 25; i++ {
		ev := vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
		if len(ev.Utterance) > 0 {
			committed = ev.Utterance
			break
		}
	}
	if len(committed) == 0 {
		t.Fatal("expected utterance commit after silence hang-time")
	}
	// Includes pre-roll + speech + trailing silence.
	if len(committed) < durationToBytes(300*time.Millisecond, 16000) {
		t.Fatalf("utterance too short: %d bytes", len(committed))
	}
}

func TestAdaptiveVADIgnoresSingleKeyboardClick(t *testing.T) {
	vad := NewAdaptiveVAD(16000, VADConfig{OnsetFrames: 2})
	for i := 0; i < 8; i++ {
		_ = vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
	}
	// Single sharp click frame should not trigger SpeechStart.
	ev := vad.Push(makeClickPCM(16000, 30*time.Millisecond, 0.9), false)
	if ev.SpeechStart || ev.Speaking {
		t.Fatalf("expected click transient to be ignored, got %+v", ev)
	}
	// Followed by silence.
	for i := 0; i < 5; i++ {
		ev = vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
		if ev.SpeechStart {
			t.Fatalf("unexpected speech start after click: %+v", ev)
		}
	}
}

func TestAdaptiveVADBargeInRequiresSustainedLouderSpeech(t *testing.T) {
	vad := NewAdaptiveVAD(16000, VADConfig{
		OnsetFrames:   2,
		BargeInFrames: 5,
		BargeInBoost:  2.0,
	})
	for i := 0; i < 5; i++ {
		_ = vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), true)
	}
	// 2 soft frames (would trigger normal onset) should NOT trigger barge-in.
	for i := 0; i < 2; i++ {
		ev := vad.Push(makeVADTonePCM(16000, 30*time.Millisecond, 350, 0.015), true)
		if ev.BargeIn {
			t.Fatalf("soft short frame falsely triggered barge-in at %d", i)
		}
	}
	// Sustained clear speech must trigger barge-in.
	triggered := false
	for i := 0; i < 8; i++ {
		ev := vad.Push(makeVADTonePCM(16000, 30*time.Millisecond, 350, 0.18), true)
		if ev.BargeIn {
			triggered = true
			break
		}
	}
	if !triggered {
		t.Fatal("expected sustained clear speech to trigger BargeIn")
	}
}

func TestAdaptiveVADForceFlush(t *testing.T) {
	vad := NewAdaptiveVAD(16000, VADConfig{OnsetFrames: 2})
	for i := 0; i < 6; i++ {
		_ = vad.Push(makeVADTonePCM(16000, 30*time.Millisecond, 420, 0.14), false)
	}
	utter := vad.ForceFlush()
	if len(utter) == 0 {
		t.Fatal("expected ForceFlush to return buffered utterance")
	}
	if again := vad.ForceFlush(); len(again) != 0 {
		t.Fatalf("expected second ForceFlush to be empty, got %d bytes", len(again))
	}
}

func TestAdaptiveVADRejectsShortTypingBurstWithoutSustainedSpeech(t *testing.T) {
	vad := NewAdaptiveVAD(16000, VADConfig{
		CommitSilence: 300 * time.Millisecond,
		PreRoll:       120 * time.Millisecond,
		MinUtterance:  280 * time.Millisecond,
		MinVoiced:     180 * time.Millisecond,
		OnsetFrames:   2,
	})
	for i := 0; i < 6; i++ {
		_ = vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
	}
	// Short 120ms burst (4 frames, e.g. rapid keyboard clicks) followed by silence.
	for i := 0; i < 4; i++ {
		_ = vad.Push(makeVADTonePCM(16000, 30*time.Millisecond, 400, 0.12), false)
	}
	for i := 0; i < 15; i++ {
		ev := vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
		if len(ev.Utterance) > 0 {
			t.Fatalf("expected short non-speech burst to be discarded, got %d bytes", len(ev.Utterance))
		}
	}
}

func TestAdaptiveVADRejectsRepeatedSharpClicks(t *testing.T) {
	vad := NewAdaptiveVAD(16000, VADConfig{
		CommitSilence: 300 * time.Millisecond,
		OnsetFrames:   4,
		MinVoiced:     180 * time.Millisecond,
	})
	for i := 0; i < 10; i++ {
		ev := vad.Push(makeClickPCM(16000, 30*time.Millisecond, 0.8), false)
		if ev.SpeechStart || len(ev.Utterance) > 0 {
			t.Fatalf("repeated sharp click %d must not trigger speech: %+v", i, ev)
		}
	}
}

func makeBreathNoisePCM(sampleRate int, dur time.Duration, amp float64, seed int64) []byte {
	// Filtered-noise burst mimics an exhale/sigh into a close microphone:
	// sustained duration (>300ms) and moderate RMS, but aperiodic (no vocal pitch).
	rng := rand.New(rand.NewSource(seed))
	n := int(float64(sampleRate) * dur.Seconds())
	buf := make([]byte, n*2)
	var prev float64
	for i := 0; i < n; i++ {
		white := rng.Float64()*2 - 1
		// Gentle low-pass to sit in the typical breath band (not just extreme hiss).
		val := 0.5*prev + 0.5*white
		prev = val
		sample := int16(math.Max(-1, math.Min(1, val*amp)) * 32767.0)
		binary.LittleEndian.PutUint16(buf[i*2:i*2+2], uint16(sample))
	}
	return buf
}

func TestAdaptiveVADIgnoresSustainedExhaleBreathNoise(t *testing.T) {
	vad := NewAdaptiveVAD(16000, VADConfig{
		CommitSilence: 300 * time.Millisecond,
		PreRoll:       120 * time.Millisecond,
		MinUtterance:  280 * time.Millisecond,
		MinVoiced:     180 * time.Millisecond,
		OnsetFrames:   4,
	})
	for i := 0; i < 6; i++ {
		_ = vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
	}
	// 600ms sustained exhale burst into the mic.
	breath := makeBreathNoisePCM(16000, 30*time.Millisecond, 0.14, 42)
	for i := 0; i < 20; i++ {
		ev := vad.Push(breath, false)
		if ev.SpeechStart || len(ev.Utterance) > 0 {
			t.Fatalf("breath noise frame %d must not trigger speech: %+v", i, ev)
		}
		breath = makeBreathNoisePCM(16000, 30*time.Millisecond, 0.14, 42+int64(i+1))
	}
	for i := 0; i < 15; i++ {
		ev := vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
		if len(ev.Utterance) > 0 {
			t.Fatalf("breath noise must not commit utterance, got %d bytes", len(ev.Utterance))
		}
	}
	// Real voiced speech immediately after MUST still be detected and committed.
	started := false
	for i := 0; i < 10; i++ {
		ev := vad.Push(makeVADTonePCM(16000, 30*time.Millisecond, 220, 0.12), false)
		if ev.SpeechStart {
			started = true
		}
	}
	if !started {
		t.Fatal("expected real speech after breath to trigger SpeechStart")
	}
	var committed []byte
	for i := 0; i < 20; i++ {
		ev := vad.Push(makeVADSilencePCM(16000, 30*time.Millisecond), false)
		if len(ev.Utterance) > 0 {
			committed = ev.Utterance
			break
		}
	}
	if len(committed) == 0 {
		t.Fatal("expected real speech after breath to commit utterance")
	}
}
