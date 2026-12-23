package tts

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"time"
)

const (
	ttsLevelTick     = 60 * time.Millisecond
	ttsMinSpeechRMS  = 0.006
)

// ParseWAVPCM parses a standard 16-bit PCM RIFF/WAVE payload and returns the
// raw PCM bytes, sample rate, channel count, and whether parsing succeeded.
func ParseWAVPCM(wav []byte) (pcm []byte, sampleRate int, channels int, ok bool) {
	if len(wav) < 44 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return nil, 0, 0, false
	}
	var audioFormat uint16
	var bitsPerSample uint16
	pos := 12
	for pos+8 <= len(wav) {
		chunkID := string(wav[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(wav[pos+4 : pos+8]))
		dataStart := pos + 8
		dataEnd := dataStart + chunkSize
		if dataEnd > len(wav) || chunkSize < 0 {
			break
		}
		switch chunkID {
		case "fmt ":
			if chunkSize >= 16 {
				audioFormat = binary.LittleEndian.Uint16(wav[dataStart : dataStart+2])
				channels = int(binary.LittleEndian.Uint16(wav[dataStart+2 : dataStart+4]))
				sampleRate = int(binary.LittleEndian.Uint32(wav[dataStart+4 : dataStart+8]))
				bitsPerSample = binary.LittleEndian.Uint16(wav[dataStart+14 : dataStart+16])
			}
		case "data":
			pcm = wav[dataStart:dataEnd]
		}
		pos = dataEnd
		if chunkSize%2 == 1 {
			pos++
		}
	}
	if audioFormat != 1 || bitsPerSample != 16 || sampleRate <= 0 || channels <= 0 || len(pcm) < 2 {
		return nil, 0, 0, false
	}
	return pcm, sampleRate, channels, true
}

// ComputeWAVLevelAt computes a perceptual [0, 1] audio level for the given
// elapsed playback window inside 16-bit LE PCM samples (matching STT meter scaling).
func ComputeWAVLevelAt(pcm []byte, sampleRate, channels int, offset, window time.Duration) (float64, bool) {
	if sampleRate <= 0 || channels <= 0 || len(pcm) < 2 {
		return 0, false
	}
	frameBytes := channels * 2
	start := int(float64(sampleRate)*offset.Seconds()) * frameBytes
	if start < 0 {
		start = 0
	}
	if start >= len(pcm) {
		return 0, false
	}
	winBytes := int(float64(sampleRate)*window.Seconds()) * frameBytes
	if winBytes < frameBytes {
		winBytes = frameBytes
	}
	end := start + winBytes
	if end > len(pcm) {
		end = len(pcm)
	}
	samples := (end - start) / 2
	if samples <= 0 {
		return 0, false
	}
	var sum float64
	for i := start; i+1 < end; i += 2 {
		s := int16(binary.LittleEndian.Uint16(pcm[i : i+2]))
		f := float64(s) / 32768.0
		sum += f * f
	}
	rms := math.Sqrt(sum / float64(samples))
	if rms <= 0 {
		return 0, false
	}
	speaking := rms >= ttsMinSpeechRMS
	scaled := math.Sqrt(rms / 0.25)
	if scaled > 1 {
		scaled = 1
	}
	return scaled, speaking
}

// StreamWAVLevels emits playback-synced RMS levels for a WAV buffer until the
// audio duration completes or ctx is canceled.
func StreamWAVLevels(ctx context.Context, wav []byte, onLevel func(level float64, speaking bool)) {
	if onLevel == nil {
		return
	}
	pcm, sampleRate, channels, ok := ParseWAVPCM(wav)
	if !ok {
		return
	}
	totalFrames := len(pcm) / (channels * 2)
	totalDur := time.Duration(float64(totalFrames) / float64(sampleRate) * float64(time.Second))
	start := time.Now()
	ticker := time.NewTicker(ttsLevelTick)
	defer ticker.Stop()
	defer onLevel(0, false)

	for {
		elapsed := time.Since(start)
		if elapsed >= totalDur {
			return
		}
		lvl, speaking := ComputeWAVLevelAt(pcm, sampleRate, channels, elapsed, ttsLevelTick)
		onLevel(lvl, speaking)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// PlayAudioBytesWithLevels plays synthesized audio bytes while emitting real
// audio-reactive waveform levels synced to WAV playback (matching mic input scaling).
func PlayAudioBytesWithLevels(ctx context.Context, data []byte, format string, onLevel func(level float64, speaking bool)) error {
	if onLevel == nil || (format != "" && format != "wav") {
		return PlayAudioBytes(ctx, data, format)
	}
	if len(data) == 0 {
		return fmt.Errorf("empty audio data")
	}
	tmp, err := os.CreateTemp("", "taiji-tts-play-*.wav")
	if err != nil {
		return err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	levelCtx, levelCancel := context.WithCancel(ctx)
	levelDone := make(chan struct{})
	go func() {
		defer close(levelDone)
		StreamWAVLevels(levelCtx, data, onLevel)
	}()

	playErr := PlayAudioFile(ctx, path)
	levelCancel()
	<-levelDone
	return playErr
}
