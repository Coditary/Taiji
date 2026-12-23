package tts

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestSplitSpokenSentencesPreservesAbbreviationsAndDecimals(t *testing.T) {
	in := "Hallo Welt! Das ist z. B. Version 3.14 von Taiji. Funktioniert das gut? Ja, sehr gut."
	got := SplitSpokenSentences(in)
	want := []string{
		"Hallo Welt!",
		"Das ist z. B. Version 3.14 von Taiji.",
		"Funktioniert das gut?",
		"Ja, sehr gut.",
	}
	if len(got) != len(want) {
		t.Fatalf("len=%d got=%#v want=%#v", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("[%d] got=%q want=%q", i, got[i], want[i])
		}
	}
}

func TestSplitSpokenSentencesMergesTinyFragments(t *testing.T) {
	got := SplitSpokenSentences("OK. Jetzt geht es richtig los.")
	if len(got) != 1 || got[0] != "OK. Jetzt geht es richtig los." {
		t.Fatalf("got=%#v", got)
	}
}

func TestStreamSynthesizePrefetchesNextSentenceInOrder(t *testing.T) {
	prev := synthesizeSentenceHook
	defer func() { synthesizeSentenceHook = prev }()

	var synthCount atomic.Int32
	secondStartedWhileFirstPlayed := atomic.Bool{}
	firstConsuming := make(chan struct{})
	releaseFirst := make(chan struct{})

	synthesizeSentenceHook = func(ctx context.Context, cfg *taijicfg.Config, sentence string) (SynthResult, error) {
		idx := synthCount.Add(1)
		if idx == 2 {
			select {
			case <-firstConsuming:
				secondStartedWhileFirstPlayed.Store(true)
			case <-time.After(200 * time.Millisecond):
			}
		}
		return SynthResult{Audio: []byte(sentence), Format: "wav", Backend: "wuji", Driver: "espeak", Script: sentence}, nil
	}

	var played []string
	cfg := &taijicfg.Config{TTS: taijicfg.TTSConfig{Backend: "wuji", Language: "de"}}
	err := StreamSynthesize(context.Background(), cfg, "Erster Satz hier. Zweiter Satz folgt. Dritter Satz zuletzt.", func(idx int, res SynthResult) error {
		played = append(played, string(res.Audio))
		if idx == 0 {
			close(firstConsuming)
			time.Sleep(30 * time.Millisecond)
			close(releaseFirst)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("StreamSynthesize: %v", err)
	}
	if !secondStartedWhileFirstPlayed.Load() {
		t.Fatal("expected sentence 2 to be prefetched while sentence 1 played")
	}
	if len(played) != 3 || played[0] != "Erster Satz hier." || played[2] != "Dritter Satz zuletzt." {
		t.Fatalf("played=%#v", played)
	}
}

func TestStreamSynthesizeStopsOnCancel(t *testing.T) {
	prev := synthesizeSentenceHook
	defer func() { synthesizeSentenceHook = prev }()

	ctx, cancel := context.WithCancel(context.Background())
	synthesizeSentenceHook = func(ctx context.Context, cfg *taijicfg.Config, sentence string) (SynthResult, error) {
		return SynthResult{Audio: []byte(sentence), Format: "wav", Backend: "wuji", Script: sentence}, nil
	}

	var count int
	err := StreamSynthesize(ctx, &taijicfg.Config{TTS: taijicfg.TTSConfig{Backend: "wuji"}}, "Erster Satz. Zweiter Satz. Dritter Satz.", func(idx int, res SynthResult) error {
		count++
		cancel()
		return ctx.Err()
	})
	if err != nil && !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("unexpected err: %v", err)
	}
	if count != 1 {
		t.Fatalf("count=%d, want 1", count)
	}
}
