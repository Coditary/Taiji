package tts

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	taijicfg "github.com/coditary/taiji/internal/config"
)

const (
	ttsPrefetchBuffer   = 2
	minSentenceChars    = 8
	maxSentenceRunes    = 260
)

var commonAbbrevs = map[string]struct{}{
	"z": {}, "b": {}, "u": {}, "a": {}, "d": {}, "h": {}, "s": {},
	"bzw": {}, "usw": {}, "etc": {}, "ca": {}, "nr": {}, "dr": {}, "prof": {},
	"mr": {}, "mrs": {}, "ms": {}, "st": {}, "vs": {}, "bsp": {}, "vgl": {},
	"inkl": {}, "evtl": {}, "ggf": {}, "abs": {}, "fig": {}, "abb": {},
	"e.g": {}, "i.e": {},
}

// Optional test hook to intercept per-sentence synthesis without hitting a backend.
var synthesizeSentenceHook func(context.Context, *taijicfg.Config, string) (SynthResult, error)

// SplitSpokenSentences splits a cleaned spoken script into natural sentences
// suitable for low-latency prefetch TTS playback.
func SplitSpokenSentences(script string) []string {
	script = strings.TrimSpace(script)
	if script == "" {
		return nil
	}

	var raw []string
	runes := []rune(script)
	start := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if !isSentenceTerminal(r) {
			continue
		}
		// Keep consecutive punctuation together (e.g. "...", "?!").
		for i+1 < len(runes) && isSentenceTerminal(runes[i+1]) {
			i++
		}
		// Avoid splitting inside decimal numbers (e.g. "3.14") or URLs/hosts ("example.com").
		if r == '.' && i+1 < len(runes) && !unicode.IsSpace(runes[i+1]) {
			continue
		}
		// Require end-of-string or whitespace after terminal punctuation.
		if i+1 < len(runes) && !unicode.IsSpace(runes[i+1]) {
			continue
		}
		if r == '.' && endsWithAbbreviation(runes[start:i]) {
			continue
		}
		part := strings.TrimSpace(string(runes[start : i+1]))
		if part != "" {
			raw = append(raw, part)
		}
		start = i + 1
	}
	if start < len(runes) {
		if tail := strings.TrimSpace(string(runes[start:])); tail != "" {
			raw = append(raw, tail)
		}
	}

	// Merge tiny leading/middle fragments (e.g. "OK.") so TTS starts smoothly.
	var merged []string
	for _, s := range raw {
		if len(merged) > 0 && len([]rune(merged[len(merged)-1])) < minSentenceChars {
			merged[len(merged)-1] = merged[len(merged)-1] + " " + s
			continue
		}
		merged = append(merged, s)
	}
	if len(merged) > 1 && len([]rune(merged[len(merged)-1])) < minSentenceChars {
		merged[len(merged)-2] = merged[len(merged)-2] + " " + merged[len(merged)-1]
		merged = merged[:len(merged)-1]
	}

	// Split exceptionally long run-on sentences at soft delimiters so first audio stays snappy.
	var out []string
	for _, s := range merged {
		out = append(out, splitLongSentence(s, maxSentenceRunes)...)
	}
	return out
}

func isSentenceTerminal(r rune) bool {
	return r == '.' || r == '!' || r == '?'
}

func endsWithAbbreviation(prefix []rune) bool {
	end := len(prefix)
	for end > 0 && unicode.IsSpace(prefix[end-1]) {
		end--
	}
	start := end
	for start > 0 && !unicode.IsSpace(prefix[start-1]) && prefix[start-1] != '(' && prefix[start-1] != '"' {
		start--
	}
	token := strings.ToLower(strings.Trim(string(prefix[start:end]), ".,;:!?\"'()[]"))
	if token == "" {
		return false
	}
	if len([]rune(token)) == 1 && unicode.IsLetter([]rune(token)[0]) {
		return true
	}
	_, ok := commonAbbrevs[token]
	return ok
}

func splitLongSentence(s string, maxRunes int) []string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return []string{s}
	}
	var out []string
	for len(runes) > maxRunes {
		cut := -1
		for i := maxRunes; i >= maxRunes/2; i-- {
			if runes[i] == ';' || runes[i] == ':' || runes[i] == ',' {
				cut = i + 1
				break
			}
		}
		if cut < 0 {
			for i := maxRunes; i >= maxRunes/2; i-- {
				if unicode.IsSpace(runes[i]) {
					cut = i
					break
				}
			}
		}
		if cut < 0 {
			cut = maxRunes
		}
		chunk := strings.TrimSpace(string(runes[:cut]))
		if chunk != "" {
			out = append(out, chunk)
		}
		runes = []rune(strings.TrimSpace(string(runes[cut:])))
	}
	if len(runes) > 0 {
		out = append(out, string(runes))
	}
	return out
}

func synthesizePreparedSentence(ctx context.Context, cfg *taijicfg.Config, sentence string) (SynthResult, error) {
	if synthesizeSentenceHook != nil {
		return synthesizeSentenceHook(ctx, cfg, sentence)
	}
	return Synthesize(ctx, cfg, sentence)
}

type prefetchedChunk struct {
	idx int
	res SynthResult
	err error
}

// StreamSynthesize cleans markdown, splits into sentences, prefetches upcoming
// sentences in the background in strict order, and invokes onChunk sequentially.
func StreamSynthesize(ctx context.Context, cfg *taijicfg.Config, markdown string, onChunk func(idx int, res SynthResult) error) error {
	if cfg == nil {
		return fmt.Errorf("config not loaded")
	}
	ttsCfg := cfg.ResolvedTTS()
	if !ttsCfg.EnabledOrDefault() {
		return fmt.Errorf("text-to-speech is disabled in settings")
	}
	script := ToSpokenScript(markdown, ttsCfg.Language)
	sentences := SplitSpokenSentences(script)
	if len(sentences) == 0 {
		return fmt.Errorf("nothing to read aloud")
	}

	// Fast single-sentence path.
	if len(sentences) == 1 {
		res, err := synthesizePreparedSentence(ctx, cfg, sentences[0])
		if err != nil {
			return err
		}
		return onChunk(0, res)
	}

	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	chunks := make(chan prefetchedChunk, ttsPrefetchBuffer)
	go func() {
		defer close(chunks)
		for idx, sentence := range sentences {
			if workCtx.Err() != nil {
				return
			}
			res, err := synthesizePreparedSentence(workCtx, cfg, sentence)
			select {
			case chunks <- prefetchedChunk{idx: idx, res: res, err: err}:
			case <-workCtx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	for chunk := range chunks {
		if chunk.err != nil {
			return chunk.err
		}
		if err := onChunk(chunk.idx, chunk.res); err != nil {
			cancel()
			return err
		}
	}
	return workCtx.Err()
}
