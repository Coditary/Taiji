package tts

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"testing"
	"time"
)

func buildTestWAV(sampleRate int, segments ...struct {
	dur time.Duration
	amp float64
}) []byte {
	var pcm bytes.Buffer
	for _, seg := range segments {
		n := int(float64(sampleRate) * seg.dur.Seconds())
		for i := 0; i < n; i++ {
			v := seg.amp * math.Sin(2*math.Pi*440*float64(i)/float64(sampleRate))
			s := int16(v * 32767.0)
			_ = binary.Write(&pcm, binary.LittleEndian, s)
		}
	}
	data := pcm.Bytes()
	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(36+len(data)))
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1)
	binary.LittleEndian.PutUint16(hdr[22:24], 1)
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(hdr[32:34], 2)
	binary.LittleEndian.PutUint16(hdr[34:36], 16)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], uint32(len(data)))
	return append(hdr[:], data...)
}

func TestParseWAVPCMAndLevelsFollowAudioContour(t *testing.T) {
	wav := buildTestWAV(16000,
		struct {
			dur time.Duration
			amp float64
		}{150 * time.Millisecond, 0.0},
		struct {
			dur time.Duration
			amp float64
		}{150 * time.Millisecond, 0.25},
	)
	pcm, rate, ch, ok := ParseWAVPCM(wav)
	if !ok || rate != 16000 || ch != 1 || len(pcm) == 0 {
		t.Fatalf("unexpected ParseWAVPCM result: ok=%v rate=%d ch=%d len=%d", ok, rate, ch, len(pcm))
	}
	if _, _, _, okBad := ParseWAVPCM([]byte("not a wav")); okBad {
		t.Fatal("expected invalid WAV header to return ok=false")
	}

	quietLvl, quietSpeak := ComputeWAVLevelAt(pcm, rate, ch, 30*time.Millisecond, 60*time.Millisecond)
	loudLvl, loudSpeak := ComputeWAVLevelAt(pcm, rate, ch, 180*time.Millisecond, 60*time.Millisecond)
	if quietLvl != 0 || quietSpeak {
		t.Fatalf("expected silence during first segment, got level=%v speaking=%v", quietLvl, quietSpeak)
	}
	if !loudSpeak || loudLvl < 0.5 {
		t.Fatalf("expected strong level during loud segment, got level=%v speaking=%v", loudLvl, loudSpeak)
	}
}

func TestStreamWAVLevelsCancelsPromptly(t *testing.T) {
	wav := buildTestWAV(16000, struct {
		dur time.Duration
		amp float64
	}{600 * time.Millisecond, 0.2})

	ctx, cancel := context.WithCancel(context.Background())
	got := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		StreamWAVLevels(ctx, wav, func(level float64, speaking bool) {
			if speaking && level > 0.3 {
				got++
			}
		})
	}()
	time.Sleep(110 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("StreamWAVLevels did not stop promptly on cancel")
	}
	if got == 0 {
		t.Fatal("expected at least one voiced level event from WAV stream")
	}
}
