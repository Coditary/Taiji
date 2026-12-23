package tts

import (
	"context"
	"encoding/binary"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"
)

const firstClauseMinRunes = 24

// VoiceCallSystemPrompt returns a temporary instruction appended during live
// Voice Call Mode so replies are concise, spoken-friendly, and free of markdown.
func VoiceCallSystemPrompt(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(l, "de") {
		return "Sprachanruf-Modus aktiv. Antworte in kurzen, natürlichen gesprochenen Sätzen auf Deutsch. Kein Markdown, keine Aufzählungen, keine Emojis, keine Codeblöcke. Wenn du ein Tool aufrufst, sag vorher kurz einen Satz wie 'Ich schaue kurz nach.'"
	}
	return "Voice call mode active. Reply in short, natural spoken sentences. No markdown, no bullet points, no emojis, no code blocks. Before calling a tool, say a brief transition like 'Let me check that.'"
}

// GenerateToolChimePCM synthesizes a subtle soft ~55ms sine chime (s16le mono)
// so tool execution never feels like dead air during a voice call.
func GenerateToolChimePCM(sampleRate int) []byte {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	durSec := 0.055
	n := int(float64(sampleRate) * durSec)
	buf := make([]byte, n*2)
	for i := 0; i < n; i++ {
		t := float64(i) / float64(sampleRate)
		env := math.Sin(math.Pi * float64(i) / float64(n))
		v := 0.09 * env * math.Sin(2*math.Pi*587.33*t) // soft D5
		sample := int16(v * 32767.0)
		binary.LittleEndian.PutUint16(buf[i*2:i*2+2], uint16(sample))
	}
	return buf
}

// LiveSentenceQueue receives streamed LLM text tokens, splits them into
// speakable chunks immediately on punctuation (comma on first chunk for low
// latency, then sentence boundaries), prefetches TTS audio in order, and plays
// each chunk sequentially until flushed or interrupted via Stop().
type LiveSentenceQueue struct {
	lang  string
	synth func(context.Context, string) (SynthResult, error)
	play  func(context.Context, SynthResult) error

	ctx    context.Context
	cancel context.CancelFunc

	mu          sync.Mutex
	buf         string
	firstChunk  bool
	stopped     bool
	flushed     bool
	sentencesCh chan string
	audioCh     chan liveAudioItem
	doneCh      chan struct{}
	firstErr    error
}

type liveAudioItem struct {
	res SynthResult
	err error
}

// NewLiveSentenceQueue creates and starts the background prefetch + playback workers.
func NewLiveSentenceQueue(
	lang string,
	synth func(context.Context, string) (SynthResult, error),
	play func(context.Context, SynthResult) error,
) *LiveSentenceQueue {
	ctx, cancel := context.WithCancel(context.Background())
	q := &LiveSentenceQueue{
		lang:        lang,
		synth:       synth,
		play:        play,
		ctx:         ctx,
		cancel:      cancel,
		firstChunk:  true,
		sentencesCh: make(chan string, 32),
		audioCh:     make(chan liveAudioItem, 3),
		doneCh:      make(chan struct{}),
	}
	go q.synthLoop()
	go q.playLoop()
	return q
}

func (q *LiveSentenceQueue) synthLoop() {
	defer close(q.audioCh)
	for sentence := range q.sentencesCh {
		if q.ctx.Err() != nil {
			return
		}
		spoken := strings.TrimSpace(ToSpokenScript(sentence, q.lang))
		if spoken == "" {
			continue
		}
		res, err := q.synth(q.ctx, spoken)
		if q.ctx.Err() != nil {
			return
		}
		select {
		case q.audioCh <- liveAudioItem{res: res, err: err}:
		case <-q.ctx.Done():
			return
		}
	}
}

func (q *LiveSentenceQueue) playLoop() {
	defer close(q.doneCh)
	for item := range q.audioCh {
		if q.ctx.Err() != nil {
			return
		}
		if item.err != nil {
			q.setErr(item.err)
			continue
		}
		if err := q.play(q.ctx, item.res); err != nil && q.ctx.Err() == nil {
			q.setErr(err)
		}
	}
}

func (q *LiveSentenceQueue) setErr(err error) {
	if err == nil {
		return
	}
	q.mu.Lock()
	if q.firstErr == nil {
		q.firstErr = err
	}
	q.mu.Unlock()
}

// Push appends a streamed LLM delta and immediately queues any completed clause/sentence.
func (q *LiveSentenceQueue) Push(delta string) {
	if delta == "" {
		return
	}
	q.mu.Lock()
	if q.stopped || q.flushed {
		q.mu.Unlock()
		return
	}
	q.buf += delta
	chunks := q.extractReadyLocked()
	q.mu.Unlock()
	for _, c := range chunks {
		q.enqueue(c)
	}
}

// Flush queues any remaining buffered text and closes input so playback drains cleanly.
func (q *LiveSentenceQueue) Flush() {
	q.mu.Lock()
	if q.stopped || q.flushed {
		q.mu.Unlock()
		return
	}
	q.flushed = true
	tail := strings.TrimSpace(q.buf)
	q.buf = ""
	ch := q.sentencesCh
	q.mu.Unlock()
	if tail != "" {
		q.enqueue(tail)
	}
	close(ch)
}

// Stop aborts synthesis and playback immediately (barge-in or hang-up).
func (q *LiveSentenceQueue) Stop() {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	q.stopped = true
	needClose := !q.flushed
	q.flushed = true
	q.buf = ""
	ch := q.sentencesCh
	q.mu.Unlock()
	q.cancel()
	if needClose {
		close(ch)
	}
}

// Wait blocks until all queued audio finishes playing or timeout expires.
func (q *LiveSentenceQueue) Wait(timeout time.Duration) error {
	if timeout <= 0 {
		<-q.doneCh
	} else {
		select {
		case <-q.doneCh:
		case <-time.After(timeout):
			return context.DeadlineExceeded
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.firstErr
}

func (q *LiveSentenceQueue) enqueue(chunk string) {
	chunk = strings.TrimSpace(chunk)
	if chunk == "" {
		return
	}
	select {
	case q.sentencesCh <- chunk:
	case <-q.ctx.Done():
	}
}

func (q *LiveSentenceQueue) extractReadyLocked() []string {
	var out []string
	for {
		runes := []rune(q.buf)
		cut := -1
		for i := 0; i < len(runes); i++ {
			r := runes[i]
			if r == '\n' {
				cut = i + 1
				break
			}
			if isSentenceTerminal(r) {
				// Wait for following whitespace so decimals/URLs don't split mid-token.
				if i+1 >= len(runes) {
					break
				}
				if !unicode.IsSpace(runes[i+1]) {
					continue
				}
				if r == '.' && endsWithAbbreviation(runes[:i]) {
					continue
				}
				cut = i + 1
				break
			}
			// Fast first-chunk flush on comma/semicolon/colon so speech starts <1s.
			if q.firstChunk && (r == ',' || r == ';' || r == ':') && i+1 >= firstClauseMinRunes {
				if i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
					cut = i + 1
					break
				}
			}
		}
		if cut < 0 {
			break
		}
		part := strings.TrimSpace(string(runes[:cut]))
		q.buf = strings.TrimLeftFunc(string(runes[cut:]), unicode.IsSpace)
		if part != "" {
			q.firstChunk = false
			out = append(out, part)
		}
	}
	return out
}
