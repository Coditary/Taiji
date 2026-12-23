package stt

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	taijicfg "github.com/coditary/taiji/internal/config"
)

const (
	defaultSampleRate     = 16000
	defaultPartialEvery   = 350 * time.Millisecond
	defaultCommitSilence  = 750 * time.Millisecond
	defaultMaxUtterance   = 10 * time.Second
	defaultMinUtterance   = 250 * time.Millisecond
	defaultMinStopUtter   = 120 * time.Millisecond
	defaultPreRoll        = 200 * time.Millisecond
	defaultMinSpeechRMS   = 0.006
	defaultFlushTimeout   = 6 * time.Second
	pcmReadChunkBytes     = 3200 // 100ms at 16kHz s16le mono
)

var nonSpeechMarkerRe = regexp.MustCompile(`(?i)\[[^\[\]\r\n]{1,80}\]|\((?:blank_audio|silence|music|noise|applause|laughter|laughs|laughing|inaudible|typing|keyboard(?:\s+clicking)?|clicking|clicks?|tapping|tap|cough(?:ing|s)?|sigh(?:ing|s)?|breathing|breathe|snort(?:ing)?|sniff(?:ing)?|footsteps|rustling|static|beep(?:ing)?|buzz(?:ing)?|pop|thud|door|wind|panting|groan(?:ing)?|gasp(?:ing)?|yawn(?:ing)?|cheering|whispering|snoring|clearing\s+throat|sound|audio|musik|stille|geräusch(?:e)?|rauschen|tippen|tastatur(?:klappern)?|klick(?:en)?|husten|seufzen|atmen|lachen|applaus)\)|\*(?:typing|keyboard(?:\s+clicking)?|clicking|clicks?|tapping|cough(?:ing|s)?|sigh(?:ing|s)?|laughs?|laughing|snort(?:ing)?|sniff(?:ing)?|gasp(?:ing)?|yawn(?:ing)?|groan(?:ing)?|rustling|beep|buzz|music|silence|applause|tippen|klicken|husten|seufzen|lachen)\*|[♪♫♩♬]+`)

// LiveStreamConfig tunes continuous PCM utterance detection and partial updates.
type LiveStreamConfig struct {
	PartialInterval time.Duration
	CommitSilence   time.Duration
	MaxUtterance    time.Duration
	MinUtterance    time.Duration
	MinStopUtter    time.Duration
	PreRoll         time.Duration
	MinSpeechRMS    float64
	FlushTimeout    time.Duration
	OnLevel         func(level float64, speaking bool)
}

func (c LiveStreamConfig) withDefaults() LiveStreamConfig {
	if c.PartialInterval <= 0 {
		c.PartialInterval = defaultPartialEvery
	}
	if c.CommitSilence <= 0 {
		c.CommitSilence = defaultCommitSilence
	}
	if c.MaxUtterance <= 0 {
		c.MaxUtterance = defaultMaxUtterance
	}
	if c.MinUtterance <= 0 {
		c.MinUtterance = defaultMinUtterance
	}
	if c.MinStopUtter <= 0 {
		c.MinStopUtter = defaultMinStopUtter
	}
	if c.PreRoll <= 0 {
		c.PreRoll = defaultPreRoll
	}
	if c.MinSpeechRMS <= 0 {
		c.MinSpeechRMS = defaultMinSpeechRMS
	}
	if c.FlushTimeout <= 0 {
		c.FlushTimeout = defaultFlushTimeout
	}
	return c
}

// DefaultLiveStreamConfig derives stream tuning from STTConfig.
func DefaultLiveStreamConfig(cfg taijicfg.STTConfig) LiveStreamConfig {
	out := LiveStreamConfig{}.withDefaults()
	if cfg.SilenceLevel > 0 && cfg.SilenceLevel <= 1 {
		// Scale user-configured VAD threshold gently for RMS space.
		rms := float64(cfg.SilenceLevel) * 0.05
		if rms >= 0.002 && rms <= 0.15 {
			out.MinSpeechRMS = rms
		}
	}
	return out
}

// CleanTranscriptText strips common Whisper non-speech placeholder markers
// (e.g. [typing], [BLANK_AUDIO], (clicking), *typing*, music symbols) and returns
// an empty string when no spoken letters or digits remain.
func CleanTranscriptText(s string) string {
	s = nonSpeechMarkerRe.ReplaceAllString(s, " ")
	fields := strings.Fields(s)
	cleaned := strings.TrimSpace(strings.Join(fields, " "))
	for _, r := range cleaned {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return cleaned
		}
	}
	return ""
}

// PCMRMS returns normalized RMS energy in [0, 1] for mono signed 16-bit LE PCM.
func PCMRMS(pcm []byte) float64 {
	samples := len(pcm) / 2
	if samples == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < samples*2; i += 2 {
		v := int16(binary.LittleEndian.Uint16(pcm[i : i+2]))
		f := float64(v) / 32768.0
		sum += f * f
	}
	return math.Sqrt(sum / float64(samples))
}

// NormalizeAudioLevel maps raw PCM RMS energy into a perceptual [0, 1] meter level
// and reports whether it meets the active speech threshold.
func NormalizeAudioLevel(rms, minSpeechRMS float64) (float64, bool) {
	if rms <= 0 {
		return 0, false
	}
	if minSpeechRMS <= 0 {
		minSpeechRMS = defaultMinSpeechRMS
	}
	speaking := rms >= minSpeechRMS
	// Square-root curve keeps normal conversational speech (~0.02..0.15 RMS) lively
	// while still clamping shouting/clipping cleanly at 1.0.
	scaled := math.Sqrt(rms / 0.25)
	if scaled > 1 {
		scaled = 1
	}
	return scaled, speaking
}

// WriteWAVFile writes mono signed 16-bit little-endian PCM into a valid RIFF/WAVE file.
func WriteWAVFile(path string, pcm []byte, sampleRate int) error {
	if sampleRate <= 0 {
		sampleRate = defaultSampleRate
	}
	var hdr [44]byte
	dataSize := uint32(len(pcm))
	byteRate := uint32(sampleRate * 2)

	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], 36+dataSize)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:24], 1) // mono
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	binary.LittleEndian.PutUint16(hdr[32:34], 2) // block align
	binary.LittleEndian.PutUint16(hdr[34:36], 16)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataSize)

	var buf bytes.Buffer
	buf.Grow(44 + len(pcm))
	_, _ = buf.Write(hdr[:])
	_, _ = buf.Write(pcm)
	return os.WriteFile(path, buf.Bytes(), 0o600)
}

func durationToBytes(d time.Duration, sampleRate int) int {
	if d <= 0 {
		return 0
	}
	n := int(float64(sampleRate) * d.Seconds())
	return n * 2
}

type liveBuffer struct {
	mu             sync.Mutex
	cfg            LiveStreamConfig
	sampleRate     int
	preRollMax     int
	commitSilBytes int
	maxUtterBytes  int
	minUtterBytes  int
	minStopBytes   int
	partialBytes   int

	preRoll      []byte
	active       []byte
	commitQueue  [][]byte
	speechSeen   bool
	silenceBytes int
	bytesAtEmit  int
	pcmClosed    bool
	readErr      error
}

func newLiveBuffer(sampleRate int, cfg LiveStreamConfig) *liveBuffer {
	if sampleRate <= 0 {
		sampleRate = defaultSampleRate
	}
	cfg = cfg.withDefaults()
	return &liveBuffer{
		cfg:            cfg,
		sampleRate:     sampleRate,
		preRollMax:     durationToBytes(cfg.PreRoll, sampleRate),
		commitSilBytes: durationToBytes(cfg.CommitSilence, sampleRate),
		maxUtterBytes:  durationToBytes(cfg.MaxUtterance, sampleRate),
		minUtterBytes:  durationToBytes(cfg.MinUtterance, sampleRate),
		minStopBytes:   durationToBytes(cfg.MinStopUtter, sampleRate),
		partialBytes:   durationToBytes(cfg.PartialInterval, sampleRate),
	}
}

func (b *liveBuffer) append(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	// Ensure even byte alignment for s16le samples.
	if len(chunk)%2 != 0 {
		chunk = chunk[:len(chunk)-1]
	}
	if len(chunk) == 0 {
		return
	}
	frameBytes := durationToBytes(100*time.Millisecond, b.sampleRate)
	if frameBytes < 2 {
		frameBytes = len(chunk)
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	for off := 0; off < len(chunk); off += frameBytes {
		end := off + frameBytes
		if end > len(chunk) {
			end = len(chunk)
		}
		frame := chunk[off:end]
		voiced := PCMRMS(frame) >= b.cfg.MinSpeechRMS
		if !b.speechSeen {
			if !voiced {
				b.preRoll = append(b.preRoll, frame...)
				if len(b.preRoll) > b.preRollMax {
					b.preRoll = append([]byte(nil), b.preRoll[len(b.preRoll)-b.preRollMax:]...)
				}
				continue
			}
			b.speechSeen = true
			b.silenceBytes = 0
			b.bytesAtEmit = 0
			if len(b.preRoll) > 0 {
				b.active = append(b.active, b.preRoll...)
				b.preRoll = nil
			}
		}

		b.active = append(b.active, frame...)
		if voiced {
			b.silenceBytes = 0
		} else {
			b.silenceBytes += len(frame)
		}

		if b.silenceBytes >= b.commitSilBytes || len(b.active) >= b.maxUtterBytes {
			if len(b.active) >= b.minStopBytes {
				b.commitQueue = append(b.commitQueue, b.active)
			}
			b.active = nil
			b.speechSeen = false
			b.silenceBytes = 0
			b.bytesAtEmit = 0
		}
	}
}

func (b *liveBuffer) markClosed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pcmClosed = true
	if b.speechSeen && len(b.active) >= b.minStopBytes {
		b.commitQueue = append(b.commitQueue, b.active)
	}
	b.active = nil
	b.speechSeen = false
	b.silenceBytes = 0
	b.bytesAtEmit = 0
}

// nextWork returns (pcm, isCommit, done).
func (b *liveBuffer) nextWork() ([]byte, bool, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.commitQueue) > 0 {
		seg := b.commitQueue[0]
		b.commitQueue = b.commitQueue[1:]
		return seg, true, false
	}
	if b.pcmClosed {
		return nil, false, true
	}
	if b.speechSeen && len(b.active) >= b.minUtterBytes && (len(b.active)-b.bytesAtEmit) >= b.partialBytes {
		b.bytesAtEmit = len(b.active)
		snap := make([]byte, len(b.active))
		copy(snap, b.active)
		return snap, false, false
	}
	return nil, false, false
}

// RunLiveStream continuously consumes PCM chunks without dropping audio during
// transcription, emits live partial transcripts, commits utterances on pauses,
// and flushes the final utterance when pcmCh closes or ctx is cancelled.
func RunLiveStream(
	ctx context.Context,
	pcmCh <-chan []byte,
	sampleRate int,
	cfg LiveStreamConfig,
	transcribe func(context.Context, []byte) (string, error),
	onPartial func(string),
) (string, error) {
	cfg = cfg.withDefaults()
	buf := newLiveBuffer(sampleRate, cfg)
	wake := make(chan struct{}, 1)
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}

	go func() {
		for chunk := range pcmCh {
			buf.append(chunk)
			if cfg.OnLevel != nil && len(chunk) >= 2 {
				level, speaking := NormalizeAudioLevel(PCMRMS(chunk), cfg.MinSpeechRMS)
				cfg.OnLevel(level, speaking)
			}
			notify()
		}
		buf.markClosed()
		notify()
	}()

	committed := ""
	lastEmitted := ""
	var fatalErr error

	emit := func(text string) {
		text = strings.TrimSpace(text)
		if text == "" || text == lastEmitted {
			return
		}
		lastEmitted = text
		if onPartial != nil {
			onPartial(text)
		}
	}

	for {
		seg, isCommit, done := buf.nextWork()
		if done {
			break
		}
		if seg == nil {
			<-wake
			continue
		}

		// Use a short detached context for final commits after stop so the last
		// spoken words are not discarded when ctx is cancelled.
		callCtx := ctx
		var callCancel context.CancelFunc
		if isCommit && ctx.Err() != nil {
			callCtx, callCancel = context.WithTimeout(context.Background(), cfg.FlushTimeout)
		}
		text, err := transcribe(callCtx, seg)
		if callCancel != nil {
			callCancel()
		}
		if err != nil {
			if errors.Is(err, context.Canceled) && ctx.Err() != nil {
				// Retry once with flush timeout for a final commit segment.
				if isCommit {
					fCtx, fCancel := context.WithTimeout(context.Background(), cfg.FlushTimeout)
					text, err = transcribe(fCtx, seg)
					fCancel()
				} else {
					continue
				}
			}
			if err != nil {
				if isEmptyTranscriptionErr(err) {
					continue
				}
				if ctx.Err() != nil && !isCommit {
					continue
				}
				fatalErr = err
				continue
			}
		}

		fatalErr = nil
		cleaned := CleanTranscriptText(text)
		if cleaned == "" {
			continue
		}
		if isCommit {
			committed = AppendTranscript(committed, cleaned)
			emit(committed)
		} else {
			live := AppendTranscript(committed, cleaned)
			emit(live)
		}
	}

	return strings.TrimSpace(committed), fatalErr
}

func isEmptyTranscriptionErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "empty transcription")
}

// PCMStream holds a running ffmpeg microphone capture piping raw mono s16le PCM.
type PCMStream struct {
	cmd        *exec.Cmd
	chunks     chan []byte
	done       chan struct{}
	sampleRate int
	stopOnce   sync.Once
	mu         sync.Mutex
	err        error
}

// StartPCMStream starts a single continuous ffmpeg capture process streaming raw
// mono signed 16-bit LE PCM chunks without stopping between transcriptions.
func StartPCMStream(cfg taijicfg.STTConfig) (*PCMStream, error) {
	return StartPCMStreamWithChunk(cfg, pcmReadChunkBytes)
}

// StartPCMStreamWithChunk is like StartPCMStream with a configurable read chunk size
// (e.g. 960 bytes = 30ms at 16kHz s16le mono for real-time call VAD).
func StartPCMStreamWithChunk(cfg taijicfg.STTConfig, chunkBytes int) (*PCMStream, error) {
	if chunkBytes < 64 {
		chunkBytes = pcmReadChunkBytes
	}
	if chunkBytes%2 != 0 {
		chunkBytes--
	}
	if err := requireRecorder(); err != nil {
		return nil, err
	}
	rate := cfg.SampleRate
	if rate <= 0 {
		rate = defaultSampleRate
	}
	args := ffmpegPCMStreamArgs(cfg, rate)
	cmd := exec.Command(args[0], args[1:]...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("pcm stdout pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start pcm recording: %w", err)
	}

	ps := &PCMStream{
		cmd:        cmd,
		chunks:     make(chan []byte, 128),
		done:       make(chan struct{}),
		sampleRate: rate,
	}

	go func() {
		defer close(ps.chunks)
		defer close(ps.done)
		buf := make([]byte, chunkBytes)
		for {
			n, rerr := stdout.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				ps.chunks <- chunk
			}
			if rerr != nil {
				if rerr != io.EOF {
					ps.setErr(rerr)
				}
				break
			}
		}
		if werr := cmd.Wait(); werr != nil {
			if !strings.Contains(werr.Error(), "signal") && !strings.Contains(werr.Error(), "status 255") {
				msg := strings.TrimSpace(stderr.String())
				if msg != "" {
					ps.setErr(fmt.Errorf("ffmpeg capture: %w (%s)", werr, truncateSTT(msg, 200)))
				} else {
					ps.setErr(fmt.Errorf("ffmpeg capture: %w", werr))
				}
			}
		}
	}()

	return ps, nil
}

func (p *PCMStream) setErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		p.err = err
	}
}

// Chunks yields contiguous PCM byte slices until ffmpeg stops and the pipe drains.
func (p *PCMStream) Chunks() <-chan []byte { return p.chunks }

// SampleRate returns the active capture sample rate in Hz.
func (p *PCMStream) SampleRate() int { return p.sampleRate }

// Err returns any fatal capture error recorded by ffmpeg.
func (p *PCMStream) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// Stop interrupts ffmpeg so buffered audio drains cleanly and Chunks() closes.
func (p *PCMStream) Stop() {
	p.stopOnce.Do(func() {
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Signal(os.Interrupt)
		}
		select {
		case <-p.done:
		case <-time.After(1500 * time.Millisecond):
			if p.cmd != nil && p.cmd.Process != nil {
				_ = p.cmd.Process.Kill()
			}
			select {
			case <-p.done:
			case <-time.After(500 * time.Millisecond):
			}
		}
	})
}

func ffmpegPCMStreamArgs(cfg taijicfg.STTConfig, rate int) []string {
	return append(ffmpegInputArgs(cfg),
		"-ac", "1",
		"-ar", fmt.Sprintf("%d", rate),
		"-f", "s16le",
		"-acodec", "pcm_s16le",
		"pipe:1",
	)
}

func ffmpegInputArgs(cfg taijicfg.STTConfig) []string {
	device := strings.TrimSpace(cfg.CaptureDevice)
	if device == "" {
		device = "default"
	}
	switch runtime.GOOS {
	case "darwin":
		input := device
		if input == "default" {
			input = ":0"
		}
		return []string{"ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "avfoundation", "-i", input}
	case "windows":
		return []string{"ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "dshow", "-i", fmt.Sprintf("audio=%s", device)}
	default:
		return []string{"ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "pulse", "-i", device}
	}
}
