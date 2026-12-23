package tts

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVoiceCallSystemPromptStripsMarkdown(t *testing.T) {
	en := VoiceCallSystemPrompt("en")
	if !strings.Contains(strings.ToLower(en), "no markdown") || !strings.Contains(strings.ToLower(en), "short") {
		t.Fatalf("expected concise spoken-only instruction in prompt, got: %q", en)
	}
	de := VoiceCallSystemPrompt("de")
	if !strings.Contains(strings.ToLower(de), "kein markdown") {
		t.Fatalf("expected German instruction for lang=de, got: %q", de)
	}
}

func TestLiveSentenceQueueStreamsFirstClauseAndSentencesInOrder(t *testing.T) {
	var mu sync.Mutex
	var played []string

	q := NewLiveSentenceQueue("en",
		func(_ context.Context, text string) (SynthResult, error) {
			return SynthResult{Audio: []byte(text), Format: "wav"}, nil
		},
		func(_ context.Context, res SynthResult) error {
			mu.Lock()
			played = append(played, string(res.Audio))
			mu.Unlock()
			return nil
		},
	)

	q.Push("Sure, I will check the logs right now, ")
	q.Push("and let you know what I find. ")
	q.Push("Everything looks **great**!")
	q.Flush()
	if err := q.Wait(2 * time.Second); err != nil {
		t.Fatalf("wait error: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(played) < 3 {
		t.Fatalf("expected early comma flush + 2 sentences, got %v", played)
	}
	joined := strings.Join(played, " ")
	if strings.Contains(joined, "**") {
		t.Fatalf("expected markdown stripped before TTS, got %q", joined)
	}
	if !strings.Contains(joined, "Everything looks great") {
		t.Fatalf("missing final sentence in %q", joined)
	}
}

func TestLiveSentenceQueueStopAbortsPlaybackImmediately(t *testing.T) {
	started := make(chan struct{})
	q := NewLiveSentenceQueue("en",
		func(_ context.Context, text string) (SynthResult, error) {
			return SynthResult{Audio: []byte(text), Format: "wav"}, nil
		},
		func(ctx context.Context, _ SynthResult) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	)

	q.Push("First sentence that should stop right away. Second sentence never played.")
	select {
	case <-started:
	case <-time.After(1 * time.Second):
		t.Fatal("playback never started")
	}

	q.Stop()
	if err := q.Wait(1 * time.Second); err != nil {
		t.Fatalf("expected clean Wait after Stop, got %v", err)
	}
}

func TestGenerateToolChimePCM(t *testing.T) {
	pcm := GenerateToolChimePCM(16000)
	if len(pcm) == 0 || len(pcm)%2 != 0 {
		t.Fatalf("expected non-empty even s16le PCM chime, got %d bytes", len(pcm))
	}
}
