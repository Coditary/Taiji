package stt

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

// VADFrameDuration is the recommended audio frame size for real-time call VAD.
const VADFrameDuration = 30 * time.Millisecond

// VADConfig tunes speech onset, pause commit, and barge-in hysteresis.
type VADConfig struct {
	CommitSilence time.Duration
	PreRoll       time.Duration
	MaxUtterance  time.Duration
	MinUtterance  time.Duration
	MinVoiced     time.Duration
	MinSpeechRMS  float64
	OnsetFrames   int
	BargeInFrames int
	BargeInBoost  float64
}

func (c VADConfig) withDefaults() VADConfig {
	if c.CommitSilence <= 0 {
		c.CommitSilence = 700 * time.Millisecond
	}
	if c.PreRoll <= 0 {
		c.PreRoll = 210 * time.Millisecond
	}
	if c.MaxUtterance <= 0 {
		c.MaxUtterance = 25 * time.Second
	}
	if c.MinUtterance <= 0 {
		c.MinUtterance = 180 * time.Millisecond
	}
	if c.MinSpeechRMS <= 0 {
		c.MinSpeechRMS = defaultMinSpeechRMS
	}
	if c.OnsetFrames <= 0 {
		c.OnsetFrames = 2
	}
	if c.BargeInFrames <= 0 {
		c.BargeInFrames = 6 // ~180ms at 30ms/frame
	}
	if c.BargeInBoost <= 0 {
		c.BargeInBoost = 2.4
	}
	return c
}

// VADEvent is emitted for every processed PCM frame.
type VADEvent struct {
	Level       float64
	Speaking    bool
	SpeechStart bool
	BargeIn     bool
	Utterance   []byte
}

// VoiceDetector abstracts streaming speech detection so an ONNX Silero VAD
// backend can be swapped in later without changing the call state machine.
type VoiceDetector interface {
	Push(frame []byte, bargeInMode bool) VADEvent
	ForceFlush() []byte
	Reset()
}

// AdaptiveVAD implements a low-latency (<1ms) multi-feature voice activity
// detector with an adaptive noise floor, impulse/keyboard-click rejection,
// pre-roll buffering, and stricter barge-in hysteresis while TTS plays.
type AdaptiveVAD struct {
	mu             sync.Mutex
	cfg            VADConfig
	sampleRate     int
	preRollMax     int
	commitSilBytes int
	maxUtterBytes  int
	minUtterBytes  int
	minVoicedBytes int

	noiseFloor    float64
	preRoll       []byte
	active        []byte
	inSpeech      bool
	onsetCount    int
	bargeInCount  int
	silenceBytes  int
	voicedBytes   int
}

// NewAdaptiveVAD returns a VoiceDetector configured for the given sample rate.
func NewAdaptiveVAD(sampleRate int, cfg VADConfig) *AdaptiveVAD {
	if sampleRate <= 0 {
		sampleRate = defaultSampleRate
	}
	cfg = cfg.withDefaults()
	return &AdaptiveVAD{
		cfg:            cfg,
		sampleRate:     sampleRate,
		preRollMax:     durationToBytes(cfg.PreRoll, sampleRate),
		commitSilBytes: durationToBytes(cfg.CommitSilence, sampleRate),
		maxUtterBytes:  durationToBytes(cfg.MaxUtterance, sampleRate),
		minUtterBytes:  durationToBytes(cfg.MinUtterance, sampleRate),
		minVoicedBytes: durationToBytes(cfg.MinVoiced, sampleRate),
		noiseFloor:     cfg.MinSpeechRMS * 0.5,
	}
}

// Reset clears active speech buffers while keeping the learned noise floor.
func (v *AdaptiveVAD) Reset() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.preRoll = nil
	v.active = nil
	v.inSpeech = false
	v.onsetCount = 0
	v.bargeInCount = 0
	v.silenceBytes = 0
	v.voicedBytes = 0
}

// ForceFlush returns any buffered utterance immediately (for manual Enter send).
func (v *AdaptiveVAD) ForceFlush() []byte {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.active) == 0 {
		return nil
	}
	out := make([]byte, len(v.active))
	copy(out, v.active)
	v.active = nil
	v.preRoll = nil
	v.inSpeech = false
	v.onsetCount = 0
	v.bargeInCount = 0
	v.silenceBytes = 0
	v.voicedBytes = 0
	return out
}

// Push processes one mono s16le PCM frame (typically 30ms).
func (v *AdaptiveVAD) Push(frame []byte, bargeInMode bool) VADEvent {
	if len(frame) < 2 {
		return VADEvent{}
	}
	if len(frame)%2 != 0 {
		frame = frame[:len(frame)-1]
	}

	rms, peak, zcr := analyzePCMFrame(frame)
	level, _ := NormalizeAudioLevel(rms, v.cfg.MinSpeechRMS)
	// Reject sharp impulsive transients (keyboard clicks / desk taps) with high crest factor.
	crest := 0.0
	if peak > 0 {
		crest = peak / (rms + 1e-9)
	}
	isImpulse := (crest > 7.5 && rms < 0.08) || (crest > 11.0 && rms < 0.12)
	// Reject extreme high-frequency hiss/static clicks.
	isExtremeNoise := zcr > 0.65 && rms < 0.05

	v.mu.Lock()
	defer v.mu.Unlock()

	threshold := math.Max(v.cfg.MinSpeechRMS, v.noiseFloor*2.2)
	bargeThreshold := math.Max(v.cfg.MinSpeechRMS*v.cfg.BargeInBoost, threshold*1.6)
	hasEnergy := !isImpulse && !isExtremeNoise && rms >= threshold
	// Require vocal periodicity (autocorrelation peak in 75–500 Hz) to distinguish
	// real voice from sustained aperiodic breath/exhale/fan noise.
	isPeriodic := false
	if hasEnergy {
		isPeriodic = framePeriodicity(frame, v.sampleRate) >= 0.40
	}
	voiced := hasEnergy && isPeriodic
	bargeVoiced := !isImpulse && !isExtremeNoise && rms >= bargeThreshold && isPeriodic

	// Update adaptive noise floor slowly on unvoiced frames (excluding loud breath/impulses).
	if !hasEnergy && !v.inSpeech && !isImpulse {
		alpha := 0.08
		if rms < v.noiseFloor {
			alpha = 0.2
		}
		v.noiseFloor = v.noiseFloor*(1-alpha) + rms*alpha
		if v.noiseFloor > 0.04 {
			v.noiseFloor = 0.04
		}
	}

	ev := VADEvent{
		Level:    level,
		Speaking: v.inSpeech || (voiced && !bargeInMode),
	}

	if bargeInMode {
		v.appendPreRoll(frame)
		if bargeVoiced {
			v.bargeInCount++
			if v.bargeInCount >= v.cfg.BargeInFrames {
				ev.BargeIn = true
				ev.SpeechStart = true
				ev.Speaking = true
				v.inSpeech = true
				v.silenceBytes = 0
				v.voicedBytes = v.bargeInCount * len(frame)
				v.onsetCount = 0
				v.bargeInCount = 0
				v.active = append([]byte(nil), v.preRoll...)
				v.preRoll = nil
			}
		} else {
			v.bargeInCount = 0
		}
		return ev
	}

	v.bargeInCount = 0
	if !v.inSpeech {
		v.appendPreRoll(frame)
		if voiced {
			v.onsetCount++
			if v.onsetCount >= v.cfg.OnsetFrames {
				v.inSpeech = true
				v.voicedBytes = v.onsetCount * len(frame)
				v.onsetCount = 0
				v.silenceBytes = 0
				ev.SpeechStart = true
				ev.Speaking = true
				v.active = append([]byte(nil), v.preRoll...)
				v.preRoll = nil
			}
		} else {
			v.onsetCount = 0
		}
		return ev
	}

	// Currently inside speech utterance.
	// Keep the utterance alive on unvoiced consonants (hasEnergy) so words like
	// "stress" or "fish" are never chopped, but only count periodic voice frames
	// toward MinVoiced.
	v.active = append(v.active, frame...)
	ev.Speaking = voiced
	if hasEnergy {
		v.silenceBytes = 0
		if isPeriodic {
			v.voicedBytes += len(frame)
		}
	} else {
		v.silenceBytes += len(frame)
	}

	if v.silenceBytes >= v.commitSilBytes || len(v.active) >= v.maxUtterBytes {
		hasEnoughSpeech := v.minVoicedBytes <= 0 || v.voicedBytes >= v.minVoicedBytes
		if len(v.active) >= v.minUtterBytes && hasEnoughSpeech {
			ev.Utterance = v.active
		}
		v.active = nil
		v.preRoll = nil
		v.inSpeech = false
		v.onsetCount = 0
		v.silenceBytes = 0
		v.voicedBytes = 0
	}
	return ev
}

func (v *AdaptiveVAD) appendPreRoll(frame []byte) {
	v.preRoll = append(v.preRoll, frame...)
	if len(v.preRoll) > v.preRollMax && v.preRollMax > 0 {
		keep := v.preRoll[len(v.preRoll)-v.preRollMax:]
		next := make([]byte, len(keep))
		copy(next, keep)
		v.preRoll = next
	}
}

func analyzePCMFrame(pcm []byte) (rms, peak, zcr float64) {
	samples := len(pcm) / 2
	if samples == 0 {
		return 0, 0, 0
	}
	var sum float64
	var crossings int
	var prev int16
	for i := 0; i < samples; i++ {
		s := int16(binary.LittleEndian.Uint16(pcm[i*2 : i*2+2]))
		f := float64(s) / 32768.0
		sum += f * f
		af := math.Abs(f)
		if af > peak {
			peak = af
		}
		if i > 0 && ((prev < 0 && s >= 0) || (prev >= 0 && s < 0)) {
			crossings++
		}
		prev = s
	}
	rms = math.Sqrt(sum / float64(samples))
	if samples > 1 {
		zcr = float64(crossings) / float64(samples-1)
	}
	return rms, peak, zcr
}

// framePeriodicity computes the peak normalized autocorrelation across human
// vocal pitch lags (75–500 Hz). Periodic voiced speech scores ~0.5–0.98, while
// aperiodic exhale/breath/fan noise scores low (<0.30).
func framePeriodicity(pcm []byte, sampleRate int) float64 {
	samples := len(pcm) / 2
	if sampleRate <= 0 {
		sampleRate = defaultSampleRate
	}
	minLag := sampleRate / 500
	maxLag := sampleRate / 75
	if minLag < 2 {
		minLag = 2
	}
	if maxLag >= samples-16 {
		maxLag = samples - 17
	}
	if minLag >= maxLag {
		return 1.0
	}
	s := make([]float64, samples)
	var mean float64
	for i := 0; i < samples; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:i*2+2]))) / 32768.0
		s[i] = v
		mean += v
	}
	mean /= float64(samples)
	for i := 0; i < samples; i++ {
		s[i] -= mean
	}
	var best float64
	for lag := minLag; lag <= maxLag; lag += 2 {
		limit := samples - lag
		var corr, e0, e1 float64
		for i := 0; i < limit; i += 2 {
			a := s[i]
			b := s[i+lag]
			corr += a * b
			e0 += a * a
			e1 += b * b
		}
		denom := math.Sqrt(e0 * e1)
		if denom > 1e-9 {
			if r := corr / denom; r > best {
				best = r
			}
		}
	}
	return best
}
