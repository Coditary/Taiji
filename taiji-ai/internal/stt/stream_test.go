package stt

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func makeTonePCM(sampleRate int, duration time.Duration, amp float64) []byte {
	n := int(float64(sampleRate) * duration.Seconds())
	buf := make([]byte, n*2)
	for i := 0; i < n; i++ {
		v := amp * math.Sin(2*math.Pi*440*float64(i)/float64(sampleRate))
		sample := int16(math.Max(-32767, math.Min(32767, v*32767)))
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(sample))
	}
	return buf
}

func makeSilencePCM(sampleRate int, duration time.Duration) []byte {
	n := int(float64(sampleRate) * duration.Seconds())
	return make([]byte, n*2)
}

func TestWriteWAVFileHeaderAndPayload(t *testing.T) {
	pcm := makeTonePCM(16000, 100*time.Millisecond, 0.2)
	path := filepath.Join(t.TempDir(), "out.wav")
	if err := WriteWAVFile(path, pcm, 16000); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 44+len(pcm) {
		t.Fatalf("len=%d want %d", len(data), 44+len(pcm))
	}
	if string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		t.Fatalf("bad WAV header: %q", data[:12])
	}
	if got := binary.LittleEndian.Uint32(data[24:28]); got != 16000 {
		t.Fatalf("sampleRate=%d want 16000", got)
	}
	if !bytes.Equal(data[44:], pcm) {
		t.Fatal("PCM payload mismatch")
	}
}

func TestPCMRMS(t *testing.T) {
	if got := PCMRMS(makeSilencePCM(16000, 100*time.Millisecond)); got != 0 {
		t.Fatalf("silence RMS=%f want 0", got)
	}
	if got := PCMRMS(makeTonePCM(16000, 100*time.Millisecond, 0.5)); got < 0.3 || got > 0.4 {
		t.Fatalf("tone RMS=%f want ~0.353", got)
	}
}

func TestRunLiveStreamEmitsPartialsAndFlushesOnStop(t *testing.T) {
	const sr = 16000
	ch := make(chan []byte, 8)
	ctx, cancel := context.WithCancel(context.Background())

	var mu sync.Mutex
	var partials []string
	callCount := 0
	transcribe := func(_ context.Context, pcm []byte) (string, error) {
		mu.Lock()
		callCount++
		n := callCount
		mu.Unlock()
		sec := float64(len(pcm)/2) / float64(sr)
		if sec >= 0.7 {
			return "Hallo Welt zusammen", nil
		}
		if n == 1 {
			return "Hallo", nil
		}
		return "Hallo Welt", nil
	}

	done := make(chan struct{})
	var finalText string
	var finalErr error
	go func() {
		defer close(done)
		finalText, finalErr = RunLiveStream(ctx, ch, sr, LiveStreamConfig{
			PartialInterval: 200 * time.Millisecond,
			CommitSilence:   700 * time.Millisecond,
			MaxUtterance:    8 * time.Second,
			MinSpeechRMS:    0.006,
			MinUtterance:    150 * time.Millisecond,
			MinStopUtter:    100 * time.Millisecond,
		}, transcribe, func(s string) {
			mu.Lock()
			partials = append(partials, s)
			mu.Unlock()
		})
	}()

	// Stream two chunks while running, then immediately stop (must flush final audio!).
	ch <- makeTonePCM(sr, 400*time.Millisecond, 0.2)
	time.Sleep(80 * time.Millisecond)
	ch <- makeTonePCM(sr, 400*time.Millisecond, 0.2)
	close(ch)
	cancel()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RunLiveStream did not finish")
	}
	if finalErr != nil {
		t.Fatalf("finalErr=%v", finalErr)
	}
	if finalText != "Hallo Welt zusammen" {
		t.Fatalf("finalText=%q want %q", finalText, "Hallo Welt zusammen")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(partials) == 0 {
		t.Fatal("expected live partial updates")
	}
}

func TestRunLiveStreamCommitsOnSilenceAndIgnoresIdleSilence(t *testing.T) {
	const sr = 16000
	ch := make(chan []byte, 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	calls := 0
	var mu sync.Mutex
	transcribe := func(_ context.Context, pcm []byte) (string, error) {
		mu.Lock()
		calls++
		c := calls
		mu.Unlock()
		if c == 1 || len(pcm)/2 < sr {
			return "Erster Satz.", nil
		}
		return "Zweiter Satz.", nil
	}

	done := make(chan struct{})
	var finalText string
	var finalErr error
	go func() {
		defer close(done)
		finalText, finalErr = RunLiveStream(ctx, ch, sr, LiveStreamConfig{
			PartialInterval: 200 * time.Millisecond,
			CommitSilence:   400 * time.Millisecond,
			MaxUtterance:    8 * time.Second,
			MinSpeechRMS:    0.006,
			MinUtterance:    150 * time.Millisecond,
			MinStopUtter:    100 * time.Millisecond,
		}, transcribe, nil)
	}()

	// Initial pure silence should never trigger Whisper.
	ch <- makeSilencePCM(sr, 500*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	if calls != 0 {
		mu.Unlock()
		t.Fatalf("idle silence triggered %d transcriptions", calls)
	}
	mu.Unlock()

	// First utterance + silence commit.
	ch <- makeTonePCM(sr, 400*time.Millisecond, 0.2)
	ch <- makeSilencePCM(sr, 500*time.Millisecond)
	time.Sleep(120 * time.Millisecond)
	// Second utterance, then close.
	ch <- makeTonePCM(sr, 1100*time.Millisecond, 0.2)
	close(ch)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RunLiveStream did not finish")
	}
	if finalErr != nil {
		t.Fatalf("finalErr=%v", finalErr)
	}
	if !strings.Contains(finalText, "Erster Satz.") || !strings.Contains(finalText, "Zweiter Satz.") {
		t.Fatalf("finalText=%q want both sentences", finalText)
	}
}

func TestRunLiveStreamDropsBlankAudioMarker(t *testing.T) {
	got := CleanTranscriptText("[BLANK_AUDIO] Hallo (silence) Welt [SILENCE]")
	if got != "Hallo Welt" {
		t.Fatalf("CleanTranscriptText=%q want %q", got, "Hallo Welt")
	}
}

func TestCleanTranscriptTextDropsNonSpeechAndTypingTags(t *testing.T) {
	dropCases := []string{
		"[typing]",
		"[TYPING]",
		"[keyboard clicking]",
		"[clicking]",
		"[tapping]",
		"[sighs]",
		"[coughing]",
		"[some sound effect]",
		"(typing)",
		"(keyboard clicking)",
		"(clicking)",
		"(Tastaturklappern)",
		"(tippen)",
		"(Musik)",
		"*typing*",
		"*clicks*",
		"♪ ♫",
		"...",
		"  [typing]  ...  (clicking) ",
	}
	for _, in := range dropCases {
		if got := CleanTranscriptText(in); got != "" {
			t.Errorf("CleanTranscriptText(%q) = %q, want empty", in, got)
		}
	}
	keepCases := map[string]string{
		"[typing] Hallo Welt": "Hallo Welt",
		"Ja":                  "Ja",
		"Okay.":               "Okay.",
		"Nein, warte kurz":    "Nein, warte kurz",
	}
	for in, want := range keepCases {
		if got := CleanTranscriptText(in); got != want {
			t.Errorf("CleanTranscriptText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeAudioLevel(t *testing.T) {
	lvl, speaking := NormalizeAudioLevel(0, 0.006)
	if lvl != 0 || speaking {
		t.Fatalf("silence: got (%f, %v), want (0, false)", lvl, speaking)
	}
	lvl, speaking = NormalizeAudioLevel(0.003, 0.006)
	if speaking || lvl <= 0 || lvl >= 0.4 {
		t.Fatalf("quiet: got (%f, %v), want small level and speaking=false", lvl, speaking)
	}
	lvl, speaking = NormalizeAudioLevel(0.06, 0.006)
	if !speaking || lvl < 0.4 || lvl > 1.0 {
		t.Fatalf("speech: got (%f, %v), want >=0.4 and speaking=true", lvl, speaking)
	}
	lvl, speaking = NormalizeAudioLevel(0.95, 0.006)
	if !speaking || lvl != 1.0 {
		t.Fatalf("loud: got (%f, %v), want (1.0, true)", lvl, speaking)
	}
}

func TestRunLiveStreamEmitsAudioLevels(t *testing.T) {
	const sr = 16000
	ch := make(chan []byte, 8)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type sample struct {
		level    float64
		speaking bool
	}
	var mu sync.Mutex
	var samples []sample

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = RunLiveStream(ctx, ch, sr, LiveStreamConfig{
			PartialInterval: 5 * time.Second,
			CommitSilence:   5 * time.Second,
			MaxUtterance:    8 * time.Second,
			MinSpeechRMS:    0.006,
			MinUtterance:    5 * time.Second,
			MinStopUtter:    5 * time.Second,
			OnLevel: func(level float64, speaking bool) {
				mu.Lock()
				samples = append(samples, sample{level: level, speaking: speaking})
				mu.Unlock()
			},
		}, func(_ context.Context, _ []byte) (string, error) {
			return "", nil
		}, nil)
	}()

	ch <- makeSilencePCM(sr, 100*time.Millisecond)
	ch <- makeTonePCM(sr, 100*time.Millisecond, 0.15)
	close(ch)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RunLiveStream did not finish")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(samples) < 2 {
		t.Fatalf("got %d level samples, want >= 2", len(samples))
	}
	if samples[0].speaking {
		t.Fatalf("first sample (silence) had speaking=true: %+v", samples[0])
	}
	sawSpeaking := false
	for _, s := range samples {
		if s.speaking && s.level > 0.3 {
			sawSpeaking = true
		}
	}
	if !sawSpeaking {
		t.Fatalf("expected at least one speaking sample with level>0.3, got %+v", samples)
	}
}

func TestRunLiveStreamContinuesOnTransientPartialError(t *testing.T) {
	const sr = 16000
	ch := make(chan []byte, 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	calls := 0
	levels := 0

	done := make(chan struct{})
	var finalText string
	var finalErr error
	go func() {
		defer close(done)
		finalText, finalErr = RunLiveStream(ctx, ch, sr, LiveStreamConfig{
			PartialInterval: 150 * time.Millisecond,
			CommitSilence:   400 * time.Millisecond,
			MaxUtterance:    8 * time.Second,
			MinSpeechRMS:    0.006,
			MinUtterance:    150 * time.Millisecond,
			MinStopUtter:    100 * time.Millisecond,
			OnLevel: func(_ float64, _ bool) {
				mu.Lock()
				levels++
				mu.Unlock()
			},
		}, func(_ context.Context, _ []byte) (string, error) {
			mu.Lock()
			calls++
			c := calls
			mu.Unlock()
			if c == 1 {
				return "", os.ErrClosed
			}
			return "Hallo wieder da", nil
		}, nil)
	}()

	// Stream multiple 100ms chunks; call #1 fails transiently on the first partial.
	for i := 0; i < 3; i++ {
		ch <- makeTonePCM(sr, 100*time.Millisecond, 0.2)
	}
	time.Sleep(80 * time.Millisecond)
	// Stream MUST remain alive and accept more audio + final commit!
	for i := 0; i < 3; i++ {
		ch <- makeTonePCM(sr, 100*time.Millisecond, 0.2)
	}
	for i := 0; i < 5; i++ {
		ch <- makeSilencePCM(sr, 100*time.Millisecond)
	}
	time.Sleep(80 * time.Millisecond)
	close(ch)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RunLiveStream did not finish")
	}
	if finalErr != nil {
		t.Fatalf("expected transient partial error to clear after success, got %v", finalErr)
	}
	if !strings.Contains(finalText, "Hallo wieder da") {
		t.Fatalf("finalText=%q want %q", finalText, "Hallo wieder da")
	}
	mu.Lock()
	defer mu.Unlock()
	if levels < 8 {
		t.Fatalf("expected continuous level updates after partial error, got %d", levels)
	}
}
