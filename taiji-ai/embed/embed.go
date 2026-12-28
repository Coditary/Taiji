package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef struct taiji_session_stats_t {
	int32_t context_tokens;
	int32_t context_window;
	double context_used_pct;
	int32_t input_tokens;
	int32_t output_tokens;
	double estimated_cost_usd;
	int32_t usage_system_tokens;
	int32_t usage_tools_tokens;
	int32_t usage_mcp_tokens;
	int32_t usage_rules_tokens;
	int32_t usage_skills_tokens;
	int32_t usage_conversation_tokens;
} taiji_session_stats_t;

typedef struct taiji_turn_metrics_t {
	int32_t total_duration_ms;
	int32_t wait_duration_ms;
	int32_t thinking_duration_ms;
	int32_t output_tokens;
	int32_t generation_duration_ms;
	double tokens_per_sec;
	int32_t had_thinking;
	int32_t input_tokens;
	double estimated_cost_usd;
	int32_t tool_calls;
	int32_t tool_duration_ms;
	int32_t steps;
	int32_t context_tokens;
	int32_t context_window;
	double context_used_pct;
} taiji_turn_metrics_t;

typedef void (*taiji_delta_cb)(const char* delta, void* user_data);
typedef void (*taiji_done_cb)(int ok, const char* error, const char* answer, void* user_data);
typedef void (*taiji_event_cb)(const char* event_json, void* user_data);

static void call_delta(taiji_delta_cb cb, const char* text, void* user) {
	if (cb != NULL) {
		cb(text, user);
	}
}

static void call_done(taiji_done_cb cb, int ok, const char* err, const char* answer, void* user) {
	if (cb != NULL) {
		cb(ok, err, answer, user);
	}
}

static void call_event(taiji_event_cb cb, const char* event_json, void* user) {
	if (cb != NULL) {
		cb(event_json, user);
	}
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unsafe"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/decisions"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/modelref"
	"github.com/coditary/taiji/internal/modelthink"
	"github.com/coditary/taiji/internal/packs"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/server/web"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/settings"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/stt"
	"github.com/coditary/taiji/internal/tools/builtin"
	"github.com/coditary/taiji/internal/tts"
	"github.com/coditary/taiji/internal/wujipath"
)

type runtimeHandle struct {
	rt         *runtime.Runtime
	rtMu       sync.RWMutex
	rtReady    bool
	rtInitErr  error
	rtInitDone chan struct{}

	cfg       *taijicfg.Config
	session   *session.Session
	workDir   string
	localMode bool

	mu              sync.Mutex
	cancel          context.CancelFunc
	agentCancels    map[string]context.CancelFunc
	lastTurnMetrics agent.RunMetrics
	activeSkills    []string
	onEvent         C.taiji_event_cb
	onEventUser     unsafe.Pointer

	sttMu           sync.Mutex
	sttStreamCancel context.CancelFunc
	sttStreamDone   chan struct{}
	sttAccum        string
	sttLastErr      string

	ttsMu      sync.Mutex
	ttsCancel  context.CancelFunc
	ttsKey     string
	ttsLastErr string

	callMu             sync.Mutex
	callCancel         context.CancelFunc
	callDone           chan struct{}
	callState          string
	callMuted          bool
	callAutoBargeIn    bool
	callEchoGuardUntil time.Time
	callVAD            stt.VoiceDetector
	callQueue          *tts.LiveSentenceQueue
	callCaption        string
	callRawCaption     string
	callCaptionAt      time.Time
	callChimeAt        time.Time

	webMu   sync.Mutex
	webSrv  *web.Server
	webHTTP *http.Server
	webInfo *web.LANRuntimeInfo
	webMDNS *web.MDNSAdvertiser

	thinkLevel    string
	oneShotAllows []permissions.Rule
}

func (h *runtimeHandle) thinkingLevel() string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.thinkLevel
}

func (h *runtimeHandle) setThinkingLevel(level string) {
	if h == nil {
		return
	}
	trimmed := strings.TrimSpace(level)
	h.mu.Lock()
	h.thinkLevel = trimmed
	h.mu.Unlock()
	if h.session != nil {
		h.session.State.Settings.ReasoningEffort = trimmed
		_ = h.session.Save()
	}
}

var (
	handlesMu  sync.Mutex
	handles           = map[uint64]*runtimeHandle{}
	nextHandle uint64 = 1

	initErrMu sync.Mutex
	initErr   string
)

func setInitError(msg string) {
	initErrMu.Lock()
	initErr = msg
	initErrMu.Unlock()
}

func main() {}

// taiji_setenv updates the process environment the Go runtime actually reads.
// C setenv after startup is invisible to os.Getenv, which keeps its own copy.
// A nil or empty value unsets the key. The caller must not rely on the pointer
// remaining valid; the value is copied.
//
//export taiji_setenv
func taiji_setenv(key *C.char, value *C.char) {
	k := strings.TrimSpace(C.GoString(key))
	if k == "" {
		return
	}
	if value == nil || C.GoString(value) == "" {
		_ = os.Unsetenv(k)
		return
	}
	_ = os.Setenv(k, C.GoString(value))
}

//export taiji_getenv
func taiji_getenv(key *C.char) *C.char {
	return C.CString(os.Getenv(C.GoString(key)))
}

//export taiji_init
func taiji_init(workDir *C.char, localMode C.int, errorOut **C.char) C.uint64_t {
	setInitError("")

	h, err := initRuntimeHandle(C.GoString(workDir), localMode != 0)
	if err != nil {
		setInitError(err.Error())
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}

	handlesMu.Lock()
	id := nextHandle
	nextHandle++
	handles[id] = h
	handlesMu.Unlock()

	h.startRuntimeInit(taijicfg.ProjectStorageLocal(h.cfg.Root))
	return C.uint64_t(id)
}

func initRuntimeHandle(workDir string, localMode bool) (*runtimeHandle, error) {
	dir := strings.TrimSpace(workDir)
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		dir = wd
	}
	if err := os.Chdir(dir); err != nil {
		return nil, err
	}

	cfg, err := taijicfg.Load(taijicfg.LoadOptions{Local: localMode})
	if err != nil {
		return nil, err
	}

	if localMode {
		// Register before the binding lookup. Local sessions live under <root>/.taiji,
		// and that path is only chosen once the project is in the registry. Doing it
		// afterwards misses the last chat on the first open of a local project.
		_ = taijicfg.RegisterProject(cfg.Root, true)
	}

	sess, resolvedRoot, resumed, err := resolveStartupSession(cfg.Root, dir, localMode)
	if err != nil {
		return nil, err
	}
	if !localMode && sess == nil && !taijicfg.IsRegisteredProject(cfg.Root) {
		if chatsRoot := taijicfg.AdminChatsRoot(); chatsRoot != "" {
			if err := os.MkdirAll(chatsRoot, 0o700); err == nil {
				resolvedRoot = chatsRoot
			}
		}
	}
	if resolvedRoot != "" && resolvedRoot != cfg.Root {
		if loadedCfg, loadErr := taijicfg.LoadAt(resolvedRoot, taijicfg.LoadOptions{Local: taijicfg.ProjectStorageLocal(resolvedRoot)}); loadErr == nil {
			cfg = loadedCfg
		} else {
			cfg.Root = resolvedRoot
		}
		dir = resolvedRoot
		_ = os.Chdir(resolvedRoot)
	}
	if sess != nil && !resumed {
		if err := session.SaveDirBinding(cfg.Root, dir, sess.State.ID); err != nil {
			return nil, err
		}
	}

	var activeSkills []string
	if sess != nil {
		activeSkills = skills.ActiveFromMessages(sess.State.Messages)
	}
	return &runtimeHandle{
		cfg:          cfg,
		session:      sess,
		workDir:      dir,
		localMode:    localMode,
		activeSkills: activeSkills,
	}, nil
}

//export taiji_runtime_ready
func taiji_runtime_ready(handle C.uint64_t) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return 0
	}
	if h.runtimeReady() {
		return 1
	}
	return 0
}

//export taiji_runtime_error
func taiji_runtime_error(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("invalid taiji handle")
	}
	err := h.runtimeInitError()
	if err == nil {
		return C.CString("")
	}
	if errors.Is(err, errRuntimeStarting) {
		return C.CString("")
	}
	return C.CString(err.Error())
}

//export taiji_close
func taiji_close(handle C.uint64_t) {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	if ok {
		delete(handles, uint64(handle))
	}
	handlesMu.Unlock()
	if !ok || h == nil {
		return
	}
	h.callStop()
	h.mu.Lock()
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	h.mu.Unlock()
	h.stopEmbeddedLANServer()
	h.closeRuntime()
}

//export taiji_set_event_callback
func taiji_set_event_callback(handle C.uint64_t, onEvent C.taiji_event_cb, userData unsafe.Pointer) {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return
	}
	h.mu.Lock()
	h.onEvent = onEvent
	h.onEventUser = userData
	h.mu.Unlock()
}

//export taiji_cancel
func taiji_cancel(handle C.uint64_t) {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return
	}
	h.mu.Lock()
	if h.cancel != nil {
		h.cancel()
	}
	h.mu.Unlock()
}

// isUserCancellation reports Esc/taiji_cancel, not provider gRPC "Canceled" transport errors.
func isUserCancellation(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "rpc error") || strings.Contains(lower, "grpc") {
		return false
	}
	return strings.Contains(lower, "cancel")
}

// persistIncompleteTurn separates UI/session history from LLM context on cancel or error:
//   - Canceled before any output or tool call: kept in UI history (HiddenFromLLM + Interrupted)
//     so it stays visible across reloads while BuildLLMContext strips it from LLM prompts.
//   - Canceled mid-stream or with tool calls: kept in session history, dangling tool calls closed,
//     and partial assistant text marked Interrupted so the LLM context handles it cleanly.
//   - Real error (timeout/unreachable/crash): kept in UI history (HiddenFromLLM + IsError when
//     there was no partial output or tool activity).
func persistIncompleteTurn(sess *session.Session, goalText, partialRaw string, sawToolEvent, userCanceled bool, result *agent.RunResult, providerID string) {
	if sess == nil {
		return
	}
	var turnMsgs []provider.Message
	var runMsgs []provider.Message
	var runModel string
	var runThink string
	if result != nil {
		turnMsgs = result.TurnMessages
		runMsgs = result.Messages
		runModel = strings.TrimSpace(result.Metrics.Model)
		runThink = strings.TrimSpace(result.Metrics.ThinkingLevel)
	}
	goalText = strings.TrimSpace(goalText)
	partial := strings.TrimSpace(partialRaw)
	hasProgress := partial != "" || sawToolEvent
	now := time.Now().UTC()

	var updated []provider.Message
	hasTurnOutput := partial != ""
	if !hasTurnOutput && hasProgress {
		checkSlice := turnMsgs
		if len(checkSlice) == 0 {
			checkSlice = runMsgs
		}
		for i := len(checkSlice) - 1; i >= 0; i-- {
			if checkSlice[i].Role == provider.RoleUser {
				break
			}
			if checkSlice[i].Role == provider.RoleAssistant || checkSlice[i].Role == provider.RoleTool {
				hasTurnOutput = true
				break
			}
		}
	}
	if hasTurnOutput && (len(turnMsgs) > 0 || len(runMsgs) > 0) {
		if len(turnMsgs) > 0 {
			updated = make([]provider.Message, len(sess.State.Messages), len(sess.State.Messages)+len(turnMsgs)+1)
			copy(updated, sess.State.Messages)
			sanitizedTurn := session.SanitizeStoredMessages(turnMsgs, sess.State.Settings)
			sanitizedTurn = agent.CloseDanglingToolCalls(sanitizedTurn)
			updated = append(updated, sanitizedTurn...)
		} else {
			updated = session.SanitizeStoredMessages(runMsgs, sess.State.Settings)
			updated = agent.CloseDanglingToolCalls(updated)
		}
		for i := len(updated) - 1; i >= 0; i-- {
			if updated[i].Role == provider.RoleUser {
				if updated[i].Timestamp.IsZero() {
					updated[i].Timestamp = now
				}
				if partial == "" {
					updated[i].Interrupted = userCanceled
					updated[i].IsError = !userCanceled
				}
				break
			}
		}
		if partial != "" {
			lastIsPartial := len(updated) > 0 && updated[len(updated)-1].Role == provider.RoleAssistant &&
				strings.TrimSpace(updated[len(updated)-1].Content) == partial
			if lastIsPartial {
				updated[len(updated)-1].Interrupted = true
				updated[len(updated)-1].IsError = !userCanceled
				if updated[len(updated)-1].Timestamp.IsZero() {
					updated[len(updated)-1].Timestamp = now
				}
				if updated[len(updated)-1].Provider == "" {
					updated[len(updated)-1].Provider = providerID
				}
				if updated[len(updated)-1].Model == "" {
					updated[len(updated)-1].Model = runModel
				}
				if updated[len(updated)-1].ThinkingLevel == "" {
					updated[len(updated)-1].ThinkingLevel = runThink
				}
			} else {
				updated = append(updated, provider.Message{
					Role:          provider.RoleAssistant,
					Content:       partial,
					Interrupted:   true,
					IsError:       !userCanceled,
					Timestamp:     now,
					Provider:      providerID,
					Model:         runModel,
					ThinkingLevel: runThink,
				})
			}
		}
	} else {
		updated = make([]provider.Message, len(sess.State.Messages), len(sess.State.Messages)+2)
		copy(updated, sess.State.Messages)
		updated = append(updated, provider.Message{
			Role:          provider.RoleUser,
			Content:       goalText,
			HiddenFromLLM: !hasTurnOutput,
			Interrupted:   userCanceled,
			IsError:       !userCanceled,
			Timestamp:     now,
			Provider:      providerID,
			Model:         runModel,
			ThinkingLevel: runThink,
		})
		if partial != "" {
			updated = append(updated, provider.Message{
				Role:          provider.RoleAssistant,
				Content:       partial,
				Interrupted:   true,
				IsError:       !userCanceled,
				Timestamp:     now,
				Provider:      providerID,
				Model:         runModel,
				ThinkingLevel: runThink,
			})
		}
	}

	sess.State.Messages = updated
	if providerID != "" {
		sess.State.Provider = providerID
	}
	_ = sess.Save()
}

//export taiji_chat
func taiji_chat(handle C.uint64_t, goal *C.char, provider *C.char, onDelta C.taiji_delta_cb, onDone C.taiji_done_cb, userData unsafe.Pointer) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		cErr := C.CString("invalid taiji handle")
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	goalText := strings.TrimSpace(C.GoString(goal))
	if tid, ok := session.ParseTemplateCommand(goalText); ok && h.session != nil && h.cfg != nil {
		var answer string
		if tid == "" {
			var names []string
			for _, t := range session.ListChatTemplates(h.cfg.Root) {
				names = append(names, t.ID)
			}
			answer = "Templates: " + strings.Join(names, ", ") + "\nNutze /template <id> zum Wechseln."
		} else if err := session.ApplyChatTemplate(h.session, h.cfg.Root, tid); err != nil {
			answer = "Template-Fehler: " + err.Error()
		} else {
			answer = fmt.Sprintf("Template aktiv: %s", tid)
		}
		cAnswer := C.CString(answer)
		C.call_delta(onDelta, cAnswer, userData)
		C.call_done(onDone, 1, nil, cAnswer, userData)
		C.free(unsafe.Pointer(cAnswer))
		_ = h.session.Save()
		return 1
	}
	if h.session != nil && h.cfg != nil {
		if reply, handled, err := session.ParseCheckpointCommand(h.session, h.cfg.Root, goalText); handled {
			if err != nil {
				cErr := C.CString(err.Error())
				C.call_done(onDone, 0, cErr, nil, userData)
				C.free(unsafe.Pointer(cErr))
				return 0
			}
			cAnswer := C.CString(reply)
			C.call_delta(onDelta, cAnswer, userData)
			C.call_done(onDone, 1, nil, cAnswer, userData)
			C.free(unsafe.Pointer(cAnswer))
			return 1
		}
		if reply, handled, err := session.ParseGraphCommand(h.session, h.cfg.Root, goalText); handled {
			if err != nil {
				cErr := C.CString(err.Error())
				C.call_done(onDone, 0, cErr, nil, userData)
				C.free(unsafe.Pointer(cErr))
				return 0
			}
			cAnswer := C.CString(reply)
			C.call_delta(onDelta, cAnswer, userData)
			C.call_done(onDone, 1, nil, cAnswer, userData)
			C.free(unsafe.Pointer(cAnswer))
			return 1
		}
		if reply, handled, err := session.ParseCouncilCommand(h.session, h.cfg.Root, goalText); handled {
			if err != nil {
				cErr := C.CString(err.Error())
				C.call_done(onDone, 0, cErr, nil, userData)
				C.free(unsafe.Pointer(cErr))
				return 0
			}
			cAnswer := C.CString(reply)
			C.call_delta(onDelta, cAnswer, userData)
			C.call_done(onDone, 1, nil, cAnswer, userData)
			C.free(unsafe.Pointer(cAnswer))
			return 1
		}
	}
	if goalText == "" {
		cErr := C.CString("goal is required")
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	if _, err := h.ensureSession(); err != nil {
		cErr := C.CString(err.Error())
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	providerID := chatProviderID(C.GoString(provider), h.session, h.cfg)

	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	h.cancel = cancel
	h.mu.Unlock()

	answerShown := false
	streamed := false
	var partialText strings.Builder
	sawToolEvent := false
	sendDelta := func(delta string) error {
		// Keep whitespace-only deltas (especially "\n") — models often stream
		// newlines as their own tokens and Markdown needs them for block structure.
		if delta == "" {
			return nil
		}
		answerShown = true
		streamed = true
		partialText.WriteString(delta)
		if h.isCallActive() {
			h.callOnDelta(delta)
		}
		cDelta := C.CString(delta)
		C.call_delta(onDelta, cDelta, userData)
		C.free(unsafe.Pointer(cDelta))
		return nil
	}

	h.mu.Lock()
	onEvent := h.onEvent
	onEventUser := h.onEventUser
	h.mu.Unlock()

	sendEvent := func(ev events.Event) {
		if onEvent == nil {
			return
		}
		raw, err := json.Marshal(ev)
		if err != nil {
			return
		}
		cJSON := C.CString(string(raw))
		C.call_event(onEvent, cJSON, onEventUser)
		C.free(unsafe.Pointer(cJSON))
	}

	rt, rtErr := h.getRuntime()
	if rtErr != nil {
		cErr := C.CString(rtErr.Error())
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	maybeAutoCompactSession(ctx, h, providerID, rt)

	eventHandler := func(ev events.Event) {
		if ev.Type == events.TypeToolCall || ev.Type == events.TypeObservation {
			isPrefetch := ev.ToolName == "turn_route" || ev.ToolName == "skill_search" ||
				ev.ToolName == "memory_recall" || (ev.ToolName == "grep" && ev.Text == "prefetch")
			if !isPrefetch {
				sawToolEvent = true
			}
		}
		if ev.Type == events.TypeToolCall && h.isCallActive() {
			h.callOnToolStart()
		}
		if ev.Type == events.TypeObservation && ev.IsSkill && !strings.HasPrefix(strings.TrimSpace(ev.Text), "error:") {
			h.mu.Lock()
			if ev.Data != nil {
				if raw, ok := ev.Data["skills"]; ok {
					switch skillsList := raw.(type) {
					case []string:
						for _, name := range skillsList {
							h.addActiveSkill(name)
						}
					case []any:
						for _, item := range skillsList {
							if name, ok := item.(string); ok {
								h.addActiveSkill(name)
							}
						}
					}
				}
			}
			if name := strings.TrimSpace(ev.SkillName); name != "" {
				for _, part := range strings.Split(name, ",") {
					h.addActiveSkill(strings.TrimSpace(part))
				}
			}
			h.mu.Unlock()
		}
		sendEvent(ev)
	}

	runGoal, restoreActor, prepErr := h.prepareActorTurn(h.cfg.Root, goalText, eventHandler)
	if prepErr != nil {
		cErr := C.CString(prepErr.Error())
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	var callPrompt string
	if h.isCallActive() && h.cfg != nil && h.cfg.ResolvedCall().VoicePromptOrDefault() {
		callPrompt = tts.VoiceCallSystemPrompt(h.cfg.ResolvedTTS().Language)
	}
	var manualSkills []string
	effectiveGoal := runGoal
	if skillName, skillPrompt, ok := parseManualSkillCommand(goalText); ok {
		manualSkills = []string{skillName}
		if strings.TrimSpace(skillPrompt) != "" {
			effectiveGoal = skillPrompt
		} else {
			effectiveGoal = "Apply skill: " + skillName
		}
	}
	var result *agent.RunResult
	var err error
	if actors := session.CouncilActorsForGoal(h.session, h.cfg.Root, goalText); len(actors) > 1 {
		result, err = h.runCouncilChat(ctx, runGoal, providerID, actors, rt, sendDelta, eventHandler)
		restoreActor()
	} else {
		h.mu.Lock()
		oneShot := h.oneShotAllows
		h.oneShotAllows = nil
		h.mu.Unlock()
		if len(oneShot) > 0 && h.cfg != nil && rt.Tools != nil {
			extra := make([]permissions.Rule, 0, len(h.cfg.Permissions)+len(oneShot))
			for _, rule := range h.cfg.Permissions {
				extra = append(extra, permissions.Rule{
					Action:   rule.Action,
					Resource: rule.Resource,
					Effect:   permissions.Effect(rule.Effect),
				})
			}
			extra = append(extra, oneShot...)
			permissions.Bind(rt.Tools, extra)
			defer func() {
				base := make([]permissions.Rule, 0, len(h.cfg.Permissions))
				for _, rule := range h.cfg.Permissions {
					base = append(base, permissions.Rule{
						Action:   rule.Action,
						Resource: rule.Resource,
						Effect:   permissions.Effect(rule.Effect),
					})
				}
				permissions.Bind(rt.Tools, base)
			}()
		}
		// Remember the resolved (provider, model, reasoning_effort) on this chat whenever a message is sent.
		if h.session != nil {
			resolvedModel := formatModelName(h)
			changed := false
			if providerID != "" && strings.TrimSpace(h.session.State.Provider) == "" {
				h.session.State.Provider = providerID
				changed = true
			}
			if resolvedModel != "" && strings.TrimSpace(h.session.State.Settings.Model) == "" {
				h.session.State.Settings.Model = resolvedModel
				changed = true
			}
			if eff := h.thinkingLevel(); eff != "" && strings.TrimSpace(h.session.State.Settings.ReasoningEffort) != eff {
				h.session.State.Settings.ReasoningEffort = eff
				changed = true
			}
			if changed {
				_ = h.session.Save()
			}
		}
		bus := agent.SessionBus(h.session.State.ID)
		h.ensureBusWakeup(bus)
		ctx = agent.WithAgentBus(ctx, bus)
		ctx = agent.WithAgentID(ctx, h.session.State.Settings.ActiveAgentID())
		result, err = agent.Run(ctx, agent.RunRequest{
			Goal:              effectiveGoal,
			Think:             h.thinkingLevel(),
			DisplayGoal:       goalText,
			ExtraSystemPrompt: callPrompt,
			ProviderID:        providerID,
			ManualSkills:      manualSkills,
			Session:          h.session,
			Providers:        rt.Providers,
			Tools:            rt.Tools,
			Skills:           rt.Skills,
			SkillsCatalog:    rt.SkillsCatalog,
			Config:           h.cfg,
			RAG:              rt.RAG,
			Memory:           rt.Memory,
			MCP:              rt.MCP,
			DecisionProfiles: rt.DecisionProfiles,
			PackIndex:        rt.PackIndex,
			Sources:          rt.Sources,
			Artifacts:        rt.Artifacts,
			Hooks:            rt.Hooks,
			Questions:        rt.Questions,
			WorkDir:          h.workDir,
			EventHandler:     eventHandler,
			StreamDelta:      sendDelta,
			StreamThinkDelta: func(delta string) error {
				if delta == "" {
					return nil
				}
				sendEvent(events.Event{Type: events.TypeThinkDelta, Text: delta})
				return nil
			},
			StreamThoughtStart: func(thoughtNum int) error {
				sendEvent(events.Event{Type: events.TypeThoughtStart, Step: thoughtNum})
				return nil
			},
		})
		restoreActor()
	}

	h.mu.Lock()
	h.cancel = nil
	h.mu.Unlock()
	if h.isCallActive() {
		h.callOnTurnDone()
	}

	isPlanControl := session.ParsePlanEnter(effectiveGoal) || session.ParsePlanEnter(goalText)
	if !isPlanControl {
		if h, ok := session.ParsePlanHandoff(effectiveGoal); ok && (h.Action == session.PlanHandoffExit || h.Action == session.PlanHandoffRefine) {
			isPlanControl = true
		} else if h, ok := session.ParsePlanHandoff(goalText); ok && (h.Action == session.PlanHandoffExit || h.Action == session.PlanHandoffRefine) {
			isPlanControl = true
		}
	}
	if !isPlanControl {
		if task, ok := session.ParsePlanCommand(effectiveGoal); ok && strings.TrimSpace(task) == "" {
			isPlanControl = true
		} else if task, ok := session.ParsePlanCommand(goalText); ok && strings.TrimSpace(task) == "" {
			isPlanControl = true
		}
	}

	if err == nil && result != nil && !isPlanControl {
		if fu, fuErr := h.runFollowUpActor(ctx, providerID, rt, result.Answer, sendDelta, eventHandler); fuErr == nil && fu != nil {
			if ans := strings.TrimSpace(fu.Answer); ans != "" {
				combined := strings.TrimSpace(result.Answer)
				if combined != "" {
					result.Answer = combined + "\n\n" + ans
				} else {
					result.Answer = ans
				}
				if !streamed && sendDelta != nil {
					_ = sendDelta("\n\n" + ans)
				}
			}
		}
	}

	if err != nil {
		userCanceled := ctx.Err() == context.Canceled || isUserCancellation(err)
		if h.session != nil && goalText != "" {
			if userCanceled && h.session.State.PendingPermission != nil {
				var runModel, runThink string
				if result != nil {
					runModel = result.Metrics.Model
					runThink = result.Metrics.ThinkingLevel
				}
				h.session.RecordPausedPermissionTurn(goalText, providerID, runModel, runThink)
				_ = h.session.Save()
			} else {
				persistIncompleteTurn(h.session, goalText, partialText.String(), sawToolEvent, userCanceled, result, providerID)
			}
		}
		if userCanceled {
			cErr := C.CString("cancelled")
			C.call_done(onDone, 0, cErr, nil, userData)
			C.free(unsafe.Pointer(cErr))
			return 0
		}
		cErr := C.CString(err.Error())
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	answer := ""
	if result != nil {
		answer = strings.TrimSpace(result.Answer)
		h.mu.Lock()
		h.lastTurnMetrics = result.Metrics
		if h.session != nil {
			h.activeSkills = skills.ActiveFromMessages(h.session.State.Messages)
		}
		h.mu.Unlock()
	}
	if !answerShown && answer != "" {
		cAnswer := C.CString(answer)
		C.call_delta(onDelta, cAnswer, userData)
		C.free(unsafe.Pointer(cAnswer))
	} else if answer != "" && !streamed {
		cAnswer := C.CString(answer)
		C.call_delta(onDelta, cAnswer, userData)
		C.free(unsafe.Pointer(cAnswer))
	}

	cAnswer := C.CString(answer)
	C.call_done(onDone, 1, nil, cAnswer, userData)
	C.free(unsafe.Pointer(cAnswer))

	h.session.State.UpdatedAt = time.Now().UTC()
	if err := h.session.Save(); err != nil {
		return 1
	}
	maybeAutoNameSession(context.Background(), h, goalText, providerID)
	return 1
}

func maybeAutoNameSession(ctx context.Context, h *runtimeHandle, userMessage, providerID string) {
	if h == nil || h.cfg == nil || !h.cfg.Agent.AutoNameSessionsEnabled() {
		return
	}
	if h.session == nil || !h.session.NeedsAutoName() {
		return
	}
	rt, err := h.getRuntime()
	if err != nil {
		return
	}
	_, _ = session.AutoName(ctx, h.session, rt.Providers, providerID, userMessage)
}

//export taiji_session_label
func taiji_session_label(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("")
	}
	return C.CString(h.session.Label())
}

//export taiji_session_name
func taiji_session_name(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("")
	}
	return C.CString(strings.TrimSpace(h.session.State.Name))
}

func setSessionNameForHandle(h *runtimeHandle, name string) error {
	if h == nil || h.session == nil {
		return fmt.Errorf("no active session")
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("session name cannot be empty")
	}
	return h.session.SetName(trimmed, true)
}

//export taiji_session_set_name
func taiji_session_set_name(handle C.uint64_t, name *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}
	if err := setSessionNameForHandle(h, C.GoString(name)); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

//export taiji_session_id
func taiji_session_id(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("")
	}
	return C.CString(h.session.State.ID)
}

func effectiveProjectProvider(cfg *taijicfg.Config) string {
	if cfg == nil {
		return ""
	}
	if id := strings.TrimSpace(cfg.Project.Provider); id != "" {
		return id
	}
	return strings.TrimSpace(cfg.DefaultProvider)
}

// chatProviderID resolves the provider for a chat turn.
// An empty caller argument uses the session selection, then the project/global default.
func chatProviderID(explicit string, sess *session.Session, cfg *taijicfg.Config) string {
	if id := strings.TrimSpace(explicit); id != "" {
		return id
	}
	if sess != nil {
		if id := sess.ResolveProviderID(cfg); id != "" {
			return id
		}
	}
	return effectiveProjectProvider(cfg)
}

func activeProviderID(h *runtimeHandle) string {
	if h == nil {
		return ""
	}
	if h.session != nil {
		if id := h.session.ResolveProviderID(h.cfg); id != "" {
			return id
		}
	}
	return effectiveProjectProvider(h.cfg)
}

func formatProviderLabel(h *runtimeHandle) string {
	if h == nil || h.cfg == nil {
		return ""
	}
	providerID := activeProviderID(h)
	pc, ok := h.cfg.Providers[providerID]
	if !ok {
		if providerID == "" {
			return "Local"
		}
		return capitalizeLabel(providerID) + " Local"
	}
	driverID := strings.TrimSpace(pc.ProviderID)
	if driverID == "" {
		driverID = providerID
	}
	if driverID == "" {
		return "Local"
	}
	return capitalizeLabel(driverID) + " Local"
}

func formatModelName(h *runtimeHandle) string {
	if h == nil || h.cfg == nil {
		return ""
	}
	providerID := activeProviderID(h)
	if h.session != nil {
		if model := strings.TrimSpace(h.session.State.Settings.Model); model != "" {
			return modelref.Display(model)
		}
		if _, histModel, _ := session.LastUsedModel(h.session); histModel != "" {
			return modelref.Display(histModel)
		}
	}
	if model := strings.TrimSpace(h.cfg.Project.Model); model != "" {
		return modelref.Display(model)
	}
	pc, ok := h.cfg.Providers[providerID]
	if !ok {
		return ""
	}
	return modelref.Display(strings.TrimSpace(pc.Model))
}

func capitalizeLabel(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	runes := []rune(value)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

//export taiji_work_dir
func taiji_work_dir(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("")
	}
	return C.CString(strings.TrimSpace(h.workDir))
}

//export taiji_session_set_model
func taiji_session_set_model(handle C.uint64_t, model *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return 0
	}
	if err := setActiveSessionModel(h, C.GoString(model)); err != nil {
		return 0
	}
	return 1
}

//export taiji_thinking_level
func taiji_thinking_level(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("")
	}
	return C.CString(h.thinkingLevel())
}

//export taiji_set_thinking_level
func taiji_set_thinking_level(handle C.uint64_t, level *C.char) {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return
	}
	h.setThinkingLevel(C.GoString(level))
}

//export taiji_model_thinking_mode
func taiji_model_thinking_mode(model *C.char) *C.char {
	dir := wujipath.LlamaModelsDir()
	name := C.GoString(model)
	return C.CString(modelthink.ActiveMode(dir, name, func(tag string) string {
		return modelthink.FetchThinkingLabel(wujipath.LlamaOllamaAPI(), tag)
	}))
}

//export taiji_model_thinking_levels
func taiji_model_thinking_levels(model *C.char) *C.char {
	dir := wujipath.LlamaModelsDir()
	name := C.GoString(model)
	values := modelthink.ThinkingValues(dir, name, func(tag string) []string {
		return modelthink.FetchThinkingValues(wujipath.LlamaOllamaAPI(), tag)
	})
	if values == nil {
		values = []string{}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return C.CString("[]")
	}
	return C.CString(string(raw))
}

//export taiji_model_name
func taiji_model_name(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("")
	}
	return C.CString(formatModelName(h))
}

//export taiji_provider_label
func taiji_provider_label(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("")
	}
	return C.CString(formatProviderLabel(h))
}

func formatMCPStatus(h *runtimeHandle) string {
	if h == nil {
		return "(not connected)"
	}
	rt, err := h.getRuntime()
	if errors.Is(err, errRuntimeStarting) {
		return "(connecting…)"
	}
	if err != nil || rt == nil || rt.MCP == nil {
		return "(not connected)"
	}
	connected := rt.MCP.ConnectedServers()
	if len(connected) == 0 {
		if h.cfg != nil && len(h.cfg.MCP.Servers) > 0 {
			return "(not connected)"
		}
		return "(not configured)"
	}
	sort.Strings(connected)
	lines := make([]string, 0, len(connected))
	for _, name := range connected {
		lines = append(lines, name)
	}
	return strings.Join(lines, "\n")
}

//export taiji_mcp_status
func taiji_mcp_status(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("(nicht verbunden)")
	}
	return C.CString(formatMCPStatus(h))
}

// taiji_mcp_servers returns the names of connected MCP servers, one per line
// (empty string when none). Machine-readable counterpart to taiji_mcp_status.
//
//export taiji_mcp_servers
func taiji_mcp_servers(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("")
	}
	rt, err := h.getRuntime()
	if err != nil || rt == nil || rt.MCP == nil {
		return C.CString("")
	}
	connected := rt.MCP.ConnectedServers()
	sort.Strings(connected)
	return C.CString(strings.Join(connected, "\n"))
}

func (h *runtimeHandle) addActiveSkill(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	for _, existing := range h.activeSkills {
		if existing == name {
			return
		}
	}
	h.activeSkills = append(h.activeSkills, name)
	sort.Strings(h.activeSkills)
}

func activeSkillsList(h *runtimeHandle) []string {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.activeSkills) > 0 {
		return append([]string(nil), h.activeSkills...)
	}
	if h.session != nil {
		return skills.ActiveFromMessages(h.session.State.Messages)
	}
	return nil
}

//export taiji_active_skills
func taiji_active_skills(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("")
	}
	names := activeSkillsList(h)
	return C.CString(strings.Join(names, "\n"))
}

//export taiji_skills_list
func taiji_skills_list(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	return C.CString(formatSkillsList(h))
}

//export taiji_template_mentions
func taiji_template_mentions(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	if h == nil || h.cfg == nil {
		return C.CString("")
	}
	var lines []string
	for _, t := range session.ListChatTemplates(h.cfg.Root) {
		lines = append(lines, t.ID+"\t"+t.Name)
	}
	return C.CString(strings.Join(lines, "\n"))
}

//export taiji_pack_mentions
func taiji_pack_mentions(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	return C.CString(formatPackMentions(h))
}

func formatPackMentions(h *runtimeHandle) string {
	if h == nil {
		return ""
	}
	rt, rtErr := h.getRuntime()
	if rtErr != nil || rt == nil || rt.PackIndex == nil || !rt.PackIndex.Enabled() {
		return ""
	}
	allow := []string(nil)
	if h.session != nil {
		allow = h.session.AgentRuntimeForRun(h.cfg).PacksAllow
	}
	var lines []string
	for _, m := range packs.ListMentions(rt.PackIndex.Nodes(), allow) {
		lines = append(lines, m.ID+"\t"+m.Label)
	}
	return strings.Join(lines, "\n")
}

//export taiji_decisions_list
func taiji_decisions_list(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	return C.CString(formatDecisionsList(h))
}

func formatDecisionsList(h *runtimeHandle) string {
	if h == nil {
		return "Keine gespeicherten Decisions konfiguriert."
	}
	rt, rtErr := h.getRuntime()
	if errors.Is(rtErr, errRuntimeStarting) {
		return "Decisions werden geladen…"
	}
	if rtErr != nil || rt == nil || rt.DecisionProfiles == nil {
		return "Keine gespeicherten Decisions konfiguriert."
	}
	all, err := rt.DecisionProfiles.LoadAll()
	if err != nil {
		return "Decisions laden fehlgeschlagen: " + err.Error()
	}
	return decisions.FormatList(all)
}

func formatSkillsList(h *runtimeHandle) string {
	if h == nil {
		return "Keine Skills konfiguriert."
	}
	rt, rtErr := h.getRuntime()
	if errors.Is(rtErr, errRuntimeStarting) {
		return "Skills werden geladen…"
	}
	if rtErr != nil || rt == nil || rt.Skills == nil {
		return "Keine Skills konfiguriert."
	}
	all, err := rt.Skills.LoadAll()
	if err != nil {
		return "Skills laden fehlgeschlagen: " + err.Error()
	}
	invokable := skills.Invokable(all)
	if len(invokable) == 0 {
		return "Keine aufrufbaren Skills gefunden.\nLege Skills unter ~/.config/taiji/skills/<name>/SKILL.md ab."
	}
	sort.Slice(invokable, func(i, j int) bool { return invokable[i].Name < invokable[j].Name })
	var b strings.Builder
	b.WriteString("Verfügbare Skills:\n")
	for _, s := range invokable {
		line := "- " + s.Name
		if desc := strings.TrimSpace(s.Description); desc != "" {
			line += ": " + desc
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimSpace(b.String())
}

func turnMetricsValuesFromC(out *C.taiji_turn_metrics_t) taijicfg.TurnMetricsValues {
	if out == nil {
		return taijicfg.TurnMetricsValues{}
	}
	return taijicfg.TurnMetricsValues{
		TotalDurationMs:      int64(out.total_duration_ms),
		WaitDurationMs:       int64(out.wait_duration_ms),
		ThinkingDurationMs:   int64(out.thinking_duration_ms),
		GenerationDurationMs: int64(out.generation_duration_ms),
		OutputTokens:         int(out.output_tokens),
		InputTokens:          int(out.input_tokens),
		EstimatedCostUSD:     float64(out.estimated_cost_usd),
		TokensPerSec:         float64(out.tokens_per_sec),
		HadThinking:          out.had_thinking != 0,
		ToolCalls:            int(out.tool_calls),
		ToolDurationMs:       int64(out.tool_duration_ms),
		Steps:                int(out.steps),
		ContextTokens:        int(out.context_tokens),
		ContextWindow:        int(out.context_window),
		ContextUsedPct:       float64(out.context_used_pct),
	}
}

//export taiji_format_turn_metrics
func taiji_format_turn_metrics(handle C.uint64_t, out *C.taiji_turn_metrics_t, maxWidth C.int32_t) *C.char {
	if out == nil {
		return C.CString("")
	}
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return C.CString("")
	}
	ui := effectiveUI(h)
	lines := taijicfg.FormatTurnMetricsLines(turnMetricsValuesFromC(out), ui.TurnMetrics, int(maxWidth), ui.LocaleOrDefault())
	return C.CString(strings.Join(lines, "\n"))
}

//export taiji_ui_set_display_locales
func taiji_ui_set_display_locales(handle C.uint64_t, uiLocale *C.char, toolLabelsLocale *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return 0
	}
	ui := taijicfg.NormalizeUILocale(C.GoString(uiLocale))
	h.cfg.UI.Locale = ui
	h.cfg.UI.ToolLabels.Locale = ui
	return 1
}

//export taiji_tool_display_title
func taiji_tool_display_title(handle C.uint64_t, toolName *C.char) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return C.CString("")
	}
	ui := effectiveUI(h)
	cfgCopy := *h.cfg
	cfgCopy.UI = ui
	return C.CString(cfgCopy.ToolDisplayTitle(C.GoString(toolName)))
}

//export taiji_tool_scope_label
func taiji_tool_scope_label(handle C.uint64_t, scope *C.char) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return C.CString("Tool")
	}
	ui := effectiveUI(h)
	cfgCopy := *h.cfg
	cfgCopy.UI = ui
	return C.CString(cfgCopy.ToolScopeLabel(C.GoString(scope)))
}

//export taiji_turn_metrics_show_actions
func taiji_turn_metrics_show_actions(handle C.uint64_t) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return 1
	}
	ui := effectiveUI(h)
	if ui.TurnMetrics.ShowActionsOrDefault() {
		return 1
	}
	return 0
}

//export taiji_last_turn_metrics
func taiji_last_turn_metrics(handle C.uint64_t, out *C.taiji_turn_metrics_t) C.int {
	if out == nil {
		return 0
	}
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return 0
	}

	h.mu.Lock()
	m := h.lastTurnMetrics
	h.mu.Unlock()

	out.total_duration_ms = C.int32_t(m.TotalDurationMs)
	out.wait_duration_ms = C.int32_t(m.WaitDurationMs)
	out.thinking_duration_ms = C.int32_t(m.ThinkingDurationMs)
	out.output_tokens = C.int32_t(m.OutputTokens)
	out.generation_duration_ms = C.int32_t(m.GenerationDurationMs)
	out.tokens_per_sec = C.double(m.TokensPerSec)
	out.had_thinking = C.int32_t(boolToInt(m.HadThinking))
	out.input_tokens = C.int32_t(m.InputTokens)
	out.estimated_cost_usd = C.double(m.EstimatedCostUSD)
	out.tool_calls = C.int32_t(m.ToolCalls)
	out.tool_duration_ms = C.int32_t(m.ToolDurationMs)
	out.steps = C.int32_t(m.Steps)
	out.context_tokens = C.int32_t(m.ContextTokens)
	out.context_window = C.int32_t(m.ContextWindow)
	out.context_used_pct = C.double(m.ContextUsedPct)
	return 1
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

//export taiji_session_stats
func taiji_session_stats(handle C.uint64_t, out *C.taiji_session_stats_t) C.int {
	if out == nil {
		return 0
	}
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return 0
	}

	providerID := strings.TrimSpace(h.session.State.Provider)
	if providerID == "" && h.cfg != nil {
		providerID = strings.TrimSpace(h.cfg.DefaultProvider)
	}
	snap := h.session.ContextSnapshot(h.cfg, providerID)

	out.context_tokens = C.int32_t(snap.ContextTokens)
	out.context_window = C.int32_t(snap.ContextWindow)
	out.context_used_pct = C.double(snap.ContextUsedPct)
	out.input_tokens = C.int32_t(snap.InputTokens)
	out.output_tokens = C.int32_t(snap.OutputTokens)
	out.estimated_cost_usd = C.double(snap.EstimatedCostUSD)
	return 1
}

//export taiji_context_breakdown
func taiji_context_breakdown(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("[]")
	}

	providerID := strings.TrimSpace(h.session.State.Provider)
	if providerID == "" && h.cfg != nil {
		providerID = strings.TrimSpace(h.cfg.DefaultProvider)
	}
	snap := h.session.ContextSnapshot(h.cfg, providerID)
	req := agent.RunRequest{
		Session: h.session,
		Config:  h.cfg,
	}
	if rt, rtErr := h.getRuntime(); rtErr == nil && rt != nil {
		req.Tools = rt.Tools
		req.MCP = rt.MCP
		req.Skills = rt.Skills
		req.DecisionProfiles = rt.DecisionProfiles
		req.RAG = rt.RAG
		req.Memory = rt.Memory
	}
	activeSkills := skills.ActiveFromMessages(h.session.State.Messages)
	br := agent.EstimateContextUsage(req, activeSkills)
	items := session.BreakdownItems(br, snap.ContextTokens)
	raw, err := json.Marshal(items)
	if err != nil {
		return C.CString("[]")
	}
	return C.CString(string(raw))
}

//export taiji_init_error
func taiji_init_error() *C.char {
	initErrMu.Lock()
	msg := initErr
	initErrMu.Unlock()
	return C.CString(msg)
}

func resolveStartupSession(root, workDir string, localMode bool) (*session.Session, string, bool, error) {
	if !localMode {
		if last, ok, err := session.LoadLastSession(); err == nil && ok {
			lastRoot := strings.TrimSpace(last.ProjectRoot)
			if lastRoot != "" && strings.TrimSpace(last.SessionID) != "" {
				if sess, loadErr := session.Load(lastRoot, last.SessionID); loadErr == nil {
					return sess, lastRoot, true, nil
				}
			}
		}
	}
	sess, resumed, err := resolveEmbedSession(root, workDir)
	return sess, root, resumed, err
}

func saveLastSessionForHandle(h *runtimeHandle, projectRoot, sessionID string, isChats bool) {
	if h == nil || h.localMode {
		return
	}
	_ = session.SaveLastSession(projectRoot, sessionID, isChats)
}

func clearLastSessionIfMatches(projectRoot, sessionID string) {
	last, ok, err := session.LoadLastSession()
	if err != nil || !ok {
		return
	}
	if projectRoot != "" {
		if abs, err := filepath.Abs(filepath.Clean(projectRoot)); err == nil {
			projectRoot = abs
		}
	}
	if sessionID != "" && last.SessionID == sessionID && (projectRoot == "" || last.ProjectRoot == projectRoot) {
		_ = session.ClearLastSession()
	} else if sessionID == "" && projectRoot != "" && last.ProjectRoot == projectRoot {
		_ = session.ClearLastSession()
	}
}

func resolveEmbedSession(root, workDir string) (*session.Session, bool, error) {
	if binding, ok, err := session.LoadDirBinding(root, workDir); err != nil {
		return nil, false, err
	} else if ok {
		sess, err := session.Load(root, binding.SessionID)
		if err == nil {
			return sess, true, nil
		}
	}
	return nil, false, nil
}

func (h *runtimeHandle) ensureSession() (*session.Session, error) {
	if h == nil || h.cfg == nil {
		return nil, fmt.Errorf("runtime is not initialized")
	}
	if h.session != nil {
		return h.session, nil
	}
	providerID := strings.TrimSpace(h.cfg.DefaultProvider)
	sess, err := session.New(h.cfg.Root, "", providerID, "tui-chat")
	if err != nil {
		return nil, err
	}
	if err := session.SaveDirBinding(h.cfg.Root, h.workDir, sess.State.ID); err != nil {
		return nil, err
	}
	saveLastSessionForHandle(h, h.cfg.Root, sess.State.ID, false)
	h.setSession(sess)
	if !taijicfg.IsStandaloneChatsRoot(h.cfg.Root) {
		_ = taijicfg.RegisterProject(h.cfg.Root, taijicfg.ProjectStorageLocal(h.cfg.Root))
	}
	return sess, nil
}

func (h *runtimeHandle) currentSessionID() string {
	if h == nil || h.session == nil {
		return ""
	}
	return strings.TrimSpace(h.session.State.ID)
}

func (h *runtimeHandle) setSession(sess *session.Session) {
	if h == nil {
		return
	}
	h.session = sess
	if sess != nil {
		applyGlobalChatSettings(h.cfg, sess)
		effort := strings.TrimSpace(sess.State.Settings.ReasoningEffort)
		if effort == "" && len(sess.State.Messages) > 0 {
			if _, _, histEffort := session.LastUsedModel(sess); histEffort != "" {
				effort = histEffort
			}
		}
		h.mu.Lock()
		h.thinkLevel = effort
		h.mu.Unlock()
		h.activeSkills = skills.ActiveFromMessages(sess.State.Messages)
	} else {
		h.mu.Lock()
		h.thinkLevel = ""
		h.mu.Unlock()
		h.activeSkills = nil
	}
}

func (h *runtimeHandle) abandonCurrentDraft() error {
	if h == nil || h.session == nil || !session.IsDraft(h.session) {
		return nil
	}
	projectRoot := strings.TrimSpace(session.ProjectRoot(h.session))
	if projectRoot == "" && h.cfg != nil {
		projectRoot = strings.TrimSpace(h.cfg.Root)
	}
	id := h.session.State.ID
	h.setSession(nil)
	_ = session.ClearDirBinding(projectRoot, h.workDir)
	clearLastSessionIfMatches(projectRoot, id)
	return session.Delete(projectRoot, id)
}

func (h *runtimeHandle) adoptProjectWorkspace(projectRoot string) {
	projectRoot = strings.TrimSpace(projectRoot)
	if projectRoot == "" {
		return
	}
	abs, err := filepath.Abs(filepath.Clean(projectRoot))
	if err != nil {
		abs = projectRoot
	}
	_ = os.Chdir(abs)
	h.workDir = abs
	if rt, rtErr := h.getRuntime(); rtErr == nil && rt != nil && rt.PackIndex != nil {
		_ = rt.PackIndex.ReloadAt(abs)
	}
}

func (h *runtimeHandle) reloadRuntime(ctx context.Context, root string) error {
	if h == nil {
		return fmt.Errorf("runtime handle is nil")
	}
	h.closeRuntime()
	targetLocal := taijicfg.ProjectStorageLocal(root)
	cfg, err := taijicfg.LoadAt(root, taijicfg.LoadOptions{Local: targetLocal})
	if err != nil {
		return err
	}
	rt, err := runtime.New(ctx, cfg, runtime.Options{Local: targetLocal, Quiet: true})
	if err != nil {
		return err
	}
	if rt.Questions != nil {
		rt.Questions.SetPrompter(nil)
	}
	h.cfg = cfg
	h.rtMu.Lock()
	h.rt = rt
	h.rtInitErr = nil
	h.rtReady = true
	h.rtMu.Unlock()
	return nil
}

// openedFolderConfig loads the workspace for a directory the user explicitly added.
// The picked path is the folder root. Walking up to a parent go.mod or a legacy
// ~/.taiji/config.yaml would store the new chat under that parent, often $HOME.
func openedFolderConfig(abs string) (*taijicfg.Config, error) {
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory")
	}
	return taijicfg.LoadAt(abs, taijicfg.LoadOptions{Local: true})
}

//export taiji_project_create
func taiji_project_create(handle C.uint64_t, projectName *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}
	name := strings.TrimSpace(C.GoString(projectName))
	if name == "" {
		if errorOut != nil {
			*errorOut = C.CString("project name is required")
		}
		return 0
	}
	slug := strings.ToLower(name)
	var b strings.Builder
	for _, r := range slug {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	safe := strings.Trim(b.String(), "-_")
	if safe == "" {
		safe = "project"
	}
	baseDir := taijicfg.GlobalConfigDir()
	if baseDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			baseDir = filepath.Join(home, ".config", "taiji")
		} else {
			if errorOut != nil {
				*errorOut = C.CString("cannot determine config directory")
			}
			return 0
		}
	}
	projDir := filepath.Join(baseDir, "notebooks", safe)
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	store := taijicfg.NewWorkspaceProjectStore(taijicfg.DefaultWorkspaceProjectsPath(baseDir))
	_, _ = store.Create(taijicfg.WorkspaceProject{
		Name:    name,
		OwnerID: "local",
	})
	_ = taijicfg.RegisterProjectNamed(projDir, name, false)
	if err := h.reloadRuntime(context.Background(), projDir); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	sess, _, err := resolveEmbedSession(projDir, h.workDir)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	h.setSession(sess)
	if sess == nil {
		if _, err := h.ensureSession(); err != nil {
			if errorOut != nil {
				*errorOut = C.CString(err.Error())
			}
			return 0
		}
	}
	return 1
}

//export taiji_project_add_repo
func taiji_project_add_repo(handle C.uint64_t, projectRoot *C.char, repoPath *C.char, repoName *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}
	if err := addRepoToProject(h, C.GoString(projectRoot), C.GoString(repoPath), C.GoString(repoName)); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

func addRepoToProject(h *runtimeHandle, projectRoot, repoPath, repoName string) error {
	projectRoot = strings.TrimSpace(projectRoot)
	if projectRoot == "" && h != nil && h.cfg != nil {
		projectRoot = strings.TrimSpace(h.cfg.Root)
	}
	if projectRoot == "" {
		return fmt.Errorf("project root is required")
	}
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return fmt.Errorf("repository path is required")
	}
	absRepo, err := filepath.Abs(filepath.Clean(repoPath))
	if err != nil {
		return err
	}
	info, err := os.Stat(absRepo)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("repository path is not a directory: %s", absRepo)
	}
	absProj, err := filepath.Abs(filepath.Clean(projectRoot))
	if err != nil {
		absProj = filepath.Clean(projectRoot)
	}
	name := strings.TrimSpace(repoName)
	if name == "" {
		name = taijicfg.DefaultRepoName(absRepo)
	}

	var cfg *taijicfg.Config
	if h != nil && h.cfg != nil {
		if hAbs, err := filepath.Abs(filepath.Clean(h.cfg.Root)); err == nil && hAbs == absProj {
			cfg = h.cfg
		}
	}
	if cfg == nil {
		loaded, err := taijicfg.LoadAt(absProj, taijicfg.LoadOptions{})
		if err != nil {
			return err
		}
		cfg = loaded
	}
	for _, existing := range cfg.Repos {
		if existingAbs, err := filepath.Abs(filepath.Clean(existing.Path)); err == nil && existingAbs == absRepo {
			return nil
		}
	}
	cfg.Repos = taijicfg.NormalizeRepos(append(cfg.Repos, taijicfg.ProjectRepo{
		Name: name,
		Path: absRepo,
	}))
	return cfg.Save()
}

//export taiji_workspace_open
func taiji_workspace_open(handle C.uint64_t, folderPath *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}

	dir := strings.TrimSpace(C.GoString(folderPath))
	if dir == "" {
		if errorOut != nil {
			*errorOut = C.CString("folder path is required")
		}
		return 0
	}
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		if errorOut != nil {
			*errorOut = C.CString("not a directory")
		}
		return 0
	}
	cfg, err := openedFolderConfig(abs)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	// Register before reload so sessions land in <folder>/.taiji, not the managed store.
	_ = taijicfg.RegisterProject(cfg.Root, true)
	rootChanged := h.cfg == nil || cfg.Root != h.cfg.Root
	if rootChanged {
		if err := h.reloadRuntime(context.Background(), cfg.Root); err != nil {
			if errorOut != nil {
				*errorOut = C.CString(err.Error())
			}
			return 0
		}
	} else {
		h.cfg = cfg
	}

	h.adoptProjectWorkspace(abs)
	sess, _, err := resolveEmbedSession(cfg.Root, h.workDir)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	h.setSession(sess)
	return 1
}

func resolveEmbedProjectRoot(rawRoot, fallback string) (diskRoot, displayRoot string, isChats bool, err error) {
	trimmed := strings.TrimSpace(rawRoot)
	if trimmed == taijicfg.UserWorkspaceAlias {
		chatsRoot := taijicfg.AdminChatsRoot()
		if chatsRoot == "" {
			return "", "", false, fmt.Errorf("standalone chats directory unavailable")
		}
		if err := os.MkdirAll(chatsRoot, 0o700); err != nil {
			return "", "", false, err
		}
		return chatsRoot, taijicfg.UserWorkspaceAlias, true, nil
	}
	if trimmed == "" {
		trimmed = strings.TrimSpace(fallback)
	}
	return trimmed, trimmed, false, nil
}

func buildEmbedSidebar(currentRoot, currentSessionID string) (taijicfg.ProjectsSidebar, error) {
	sidebar, err := session.BuildSidebar(currentRoot, currentSessionID)
	if err != nil {
		return taijicfg.ProjectsSidebar{}, err
	}
	if chatsRoot := taijicfg.AdminChatsRoot(); chatsRoot != "" {
		absCurrent, errCur := filepath.Abs(filepath.Clean(strings.TrimSpace(currentRoot)))
		absChats, errChats := filepath.Abs(filepath.Clean(chatsRoot))
		if errCur == nil && errChats == nil && absCurrent == absChats {
			sidebar.CurrentProject = taijicfg.UserWorkspaceAlias
		}
		if chats, err := session.ListSessionsForRootKey(chatsRoot, taijicfg.UserWorkspaceAlias); err == nil {
			sidebar.Chats = chats
		}
	}
	return sidebar, nil
}

//export taiji_projects_list
func taiji_projects_list(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return C.CString("{}")
	}
	sidebar, err := buildEmbedSidebar(h.cfg.Root, h.currentSessionID())
	if err != nil {
		return C.CString("{}")
	}
	raw, err := session.MarshalSidebarJSON(sidebar)
	if err != nil {
		return C.CString("{}")
	}
	return C.CString(raw)
}

//export taiji_search_sessions
func taiji_search_sessions(handle C.uint64_t, query *C.char, limit C.int32_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return C.CString("[]")
	}
	providerModels := map[string]string{}
	for id, pc := range h.cfg.Providers {
		if m := strings.TrimSpace(pc.Model); m != "" {
			providerModels[id] = m
		}
	}
	var roots []session.SearchRoot
	if chatsRoot := taijicfg.AdminChatsRoot(); chatsRoot != "" {
		roots = append(roots, session.SearchRoot{
			DiskRoot:       chatsRoot,
			DisplayRoot:    taijicfg.UserWorkspaceAlias,
			GroupName:      "CHATS",
			Domain:         "chats",
			ProviderModels: providerModels,
		})
	}
	curRoot := strings.TrimSpace(h.cfg.Root)
	if folders, err := taijicfg.VisibleFolders(curRoot); err == nil {
		for _, f := range folders {
			roots = append(roots, session.SearchRoot{
				DiskRoot:       f.Root,
				DisplayRoot:    f.Root,
				GroupName:      f.Name,
				Domain:         "folders",
				ProviderModels: providerModels,
			})
		}
	}
	if projects, err := taijicfg.VisibleProjects(curRoot); err == nil {
		for _, proj := range projects {
			roots = append(roots, session.SearchRoot{
				DiskRoot:       proj.Root,
				DisplayRoot:    proj.Root,
				GroupName:      proj.Name,
				Domain:         "projects",
				ProviderModels: providerModels,
			})
		}
	}
	hits, err := session.SearchAll(roots, C.GoString(query), h.currentSessionID(), nil, int(limit))
	if err != nil {
		return C.CString("[]")
	}
	if hits == nil {
		hits = []session.GlobalSearchHit{}
	}
	raw, err := json.Marshal(hits)
	if err != nil {
		return C.CString("[]")
	}
	return C.CString(string(raw))
}

//export taiji_sidebar_reorder_sections
func taiji_sidebar_reorder_sections(handle C.uint64_t, sectionsJSON *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}
	var sections []string
	if err := json.Unmarshal([]byte(C.GoString(sectionsJSON)), &sections); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	order := taijicfg.LoadSidebarOrder()
	order.Sections = taijicfg.NormalizeSidebarSections(sections)
	if err := taijicfg.SaveSidebarOrder(order); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

//export taiji_sidebar_reorder_groups
func taiji_sidebar_reorder_groups(handle C.uint64_t, kind *C.char, rootsJSON *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}
	var roots []string
	if err := json.Unmarshal([]byte(C.GoString(rootsJSON)), &roots); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	folders := strings.TrimSpace(C.GoString(kind)) == "folders"
	if err := taijicfg.ReorderProjects(roots, folders); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

//export taiji_sidebar_move_session
func taiji_sidebar_move_session(handle C.uint64_t, fromRoot *C.char, toRoot *C.char, sessionID *C.char, toIndex C.int32_t, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}
	srcDisk, srcDisplay, _, err := resolveEmbedProjectRoot(C.GoString(fromRoot), h.cfg.Root)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	dstDisk, dstDisplay, _, err := resolveEmbedProjectRoot(C.GoString(toRoot), h.cfg.Root)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	id := strings.TrimSpace(C.GoString(sessionID))
	if err := session.MoveSession(srcDisk, srcDisplay, dstDisk, dstDisplay, id, int(toIndex)); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	// If the currently active session moved to another group, point handle/runtime to the new root.
	if h.session != nil && h.session.State.ID == id && srcDisk != dstDisk {
		if err := h.reloadRuntime(context.Background(), dstDisk); err != nil {
			if errorOut != nil {
				*errorOut = C.CString(err.Error())
			}
			return 0
		}
		if sess, err := session.Load(dstDisk, id); err == nil {
			h.adoptProjectWorkspace(dstDisk)
			_ = session.SaveDirBinding(dstDisk, h.workDir, sess.State.ID)
			h.setSession(sess)
		}
	}
	return 1
}

//export taiji_session_turns
func taiji_session_turns(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("[]")
	}
	var all []events.Event
	if h.session.Events != nil {
		if loaded, _ := events.ReadFile(h.session.Events.Path()); len(loaded) > 0 {
			all = loaded
		}
	}
	msgs := session.SanitizeStoredMessages(h.session.State.Messages, h.session.State.Settings)
	turns := session.TurnsWithActivity(msgs, all)
	h.session.ApplyPendingPermissionToTurns(turns, time.Now().UTC())
	raw, err := session.MarshalTurnsJSON(turns)
	if err != nil {
		return C.CString("[]")
	}
	return C.CString(raw)
}

//export taiji_session_graph_view
func taiji_session_graph_view(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil || h.cfg == nil {
		return C.CString("{\"active\":false}")
	}
	view := h.session.BuildGraphView(h.cfg.Root)
	raw, err := session.MarshalGraphViewJSON(view)
	if err != nil {
		return C.CString("{\"active\":false}")
	}
	return C.CString(raw)
}

//export taiji_session_graph_goto
func taiji_session_graph_goto(handle C.uint64_t, nodeID *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil || h.cfg == nil {
		return 0
	}
	id := strings.TrimSpace(C.GoString(nodeID))
	if id == "" {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := session.GraphGoto(h.session, h.cfg.Root, id, false); err != nil {
		return 0
	}
	return 1
}

//export taiji_session_truncate_after_turn
func taiji_session_truncate_after_turn(handle C.uint64_t, turnIndex C.int32_t) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return 0
	}
	idx := int(turnIndex)
	if idx < 0 {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	visible := session.VisibleTurnCount(h.session.State.Messages)
	if visible == 0 {
		return 0
	}
	if idx >= visible {
		idx = visible - 1
	}
	h.session.State.Messages = session.TruncateAfterTurn(h.session.State.Messages, idx)
	h.activeSkills = skills.ActiveFromMessages(h.session.State.Messages)
	if h.session.Events != nil {
		eventsPath := h.session.Events.Path()
		if all, err := events.ReadFile(eventsPath); err == nil {
			kept := session.EventsBeforeTurn(all, idx)
			if err := events.WriteFile(eventsPath, kept); err != nil {
				return 0
			}
		}
	}
	if err := h.session.Save(); err != nil {
		return 0
	}
	return 1
}

func branchSessionForHandle(h *runtimeHandle, throughTurn int) (*session.Session, error) {
	if h == nil || h.cfg == nil || h.session == nil {
		return nil, fmt.Errorf("invalid taiji handle")
	}

	root := h.cfg.Root
	through := throughTurn
	visible := session.VisibleTurnCount(h.session.State.Messages)
	if visible == 0 {
		return nil, fmt.Errorf("session has no turns to branch")
	}
	if through >= visible {
		through = visible - 1
	}

	br, err := session.BranchFrom(root, h.session, through)
	if err != nil {
		return nil, err
	}
	if err := session.SaveDirBinding(root, h.workDir, br.State.ID); err != nil {
		return nil, err
	}
	saveLastSessionForHandle(h, root, br.State.ID, false)
	h.setSession(br)
	_ = taijicfg.RegisterProject(root, h.localMode)
	return br, nil
}

//export taiji_session_branch
func taiji_session_branch(handle C.uint64_t, throughTurn C.int32_t, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil || h.session == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}
	if _, err := branchSessionForHandle(h, int(throughTurn)); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

func effectiveAutoCompactThresholdPct(h *runtimeHandle) int {
	if h == nil {
		return 0
	}
	if h.session != nil && h.session.State.Settings.AutoCompactContextPct != nil {
		v := *h.session.State.Settings.AutoCompactContextPct
		if v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return v
	}
	if h.cfg != nil {
		v := h.cfg.UI.AutoCompactContextPct
		if v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return v
	}
	return 0
}

func maybeAutoCompactSession(ctx context.Context, h *runtimeHandle, providerID string, rt *runtime.Runtime) {
	if h == nil || h.cfg == nil || h.session == nil || rt == nil {
		return
	}
	if agent.ShouldAutoCompactHistory(h.session.State.Messages, h.cfg) {
		_, _ = agent.CompactSessionHistory(ctx, h.session, rt.Providers, providerID, h.cfg)
		return
	}
	threshold := effectiveAutoCompactThresholdPct(h)
	if threshold <= 0 {
		return
	}
	snap := h.session.ContextSnapshot(h.cfg, providerID)
	if snap.ContextUsedPct < float64(threshold) {
		return
	}
	_, _ = agent.CompactSessionHistory(ctx, h.session, rt.Providers, providerID, h.cfg)
}

func emitEmbedEvent(h *runtimeHandle, ev events.Event) {
	if h == nil {
		return
	}
	h.mu.Lock()
	onEvent := h.onEvent
	onEventUser := h.onEventUser
	h.mu.Unlock()
	if onEvent == nil {
		return
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	cJSON := C.CString(string(raw))
	C.call_event(onEvent, cJSON, onEventUser)
	C.free(unsafe.Pointer(cJSON))
}

func isCompactSkippedErr(err error) bool {
	return errors.Is(err, agent.ErrNothingToCompact) ||
		errors.Is(err, agent.ErrNotEnoughHistory) ||
		errors.Is(err, agent.ErrNoConversation)
}

func compactSessionForHandle(handle C.uint64_t, focus string) (agent.CompactResult, error) {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return agent.CompactResult{}, fmt.Errorf("invalid taiji handle")
	}
	sessionID := h.session.State.ID

	rt, rtErr := h.getRuntime()
	if rtErr != nil {
		emitEmbedEvent(h, events.Event{
			Type:      events.TypeCompactError,
			SessionID: sessionID,
			Text:      rtErr.Error(),
			Data:      map[string]any{"status": "error", "error": rtErr.Error()},
		})
		return agent.CompactResult{}, rtErr
	}

	providerID := strings.TrimSpace(h.cfg.DefaultProvider)
	if providerID == "" {
		providerID = h.session.ResolveProviderID(h.cfg)
	}

	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	h.cancel = cancel
	h.mu.Unlock()
	defer func() {
		cancel()
		h.mu.Lock()
		h.cancel = nil
		h.mu.Unlock()
	}()

	res, err := agent.CompactSessionHistoryWithOptions(ctx, h.session, rt.Providers, providerID, h.cfg, focus)
	if err != nil {
		if isCompactSkippedErr(err) {
			emitEmbedEvent(h, events.Event{
				Type:      events.TypeCompactSkipped,
				SessionID: sessionID,
				Text:      err.Error(),
				Data:      map[string]any{"status": "skipped", "reason": err.Error()},
			})
		} else {
			emitEmbedEvent(h, events.Event{
				Type:      events.TypeCompactError,
				SessionID: sessionID,
				Text:      err.Error(),
				Data:      map[string]any{"status": "error", "error": err.Error()},
			})
		}
		return agent.CompactResult{}, err
	}
	emitEmbedEvent(h, events.Event{
		Type:      events.TypeCompactDone,
		SessionID: sessionID,
		Text:      res.Label,
		Data: map[string]any{
			"status":            "done",
			"tokens_before":     res.TokensBefore,
			"tokens_after":      res.TokensAfter,
			"duration_ms":       res.DurationMs,
			"compacted_turns":   res.CompactedTurns,
			"kept_recent_turns": res.KeptRecentTurns,
		},
	})
	return res, nil
}

//export taiji_session_compact
func taiji_session_compact(handle C.uint64_t, errorOut **C.char) C.int {
	_, err := compactSessionForHandle(handle, "")
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

//export taiji_session_compact_with_focus
func taiji_session_compact_with_focus(handle C.uint64_t, focus *C.char, errorOut **C.char) *C.char {
	focusStr := ""
	if focus != nil {
		focusStr = C.GoString(focus)
	}
	res, err := compactSessionForHandle(handle, focusStr)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return nil
	}
	raw, err := json.Marshal(res)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return nil
	}
	return C.CString(string(raw))
}

//export taiji_session_hud_line
func taiji_session_hud_line(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return nil
	}
	line := builtin.FormatSessionHUDLine(builtin.GetSessionHUD(h.session.State.ID))
	if strings.TrimSpace(line) == "" {
		return nil
	}
	return C.CString(line)
}

//export taiji_session_todos
func taiji_session_todos(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return nil
	}
	text := builtin.FormatTodosSidebar(h.session.State.ID)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return C.CString(text)
}

//export taiji_session_switch
func taiji_session_switch(handle C.uint64_t, projectRoot *C.char, sessionID *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}

	fallback := ""
	if h.cfg != nil {
		fallback = h.cfg.Root
	}
	root, _, isChats, err := resolveEmbedProjectRoot(C.GoString(projectRoot), fallback)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	id := strings.TrimSpace(C.GoString(sessionID))
	if id == "" {
		if errorOut != nil {
			*errorOut = C.CString("session id is required")
		}
		return 0
	}

	if h.session != nil && session.IsDraft(h.session) && h.session.State.ID != id {
		if err := h.abandonCurrentDraft(); err != nil {
			if errorOut != nil {
				*errorOut = C.CString(err.Error())
			}
			return 0
		}
	}

	if h.cfg != nil && root != h.cfg.Root {
		if err := h.reloadRuntime(context.Background(), root); err != nil {
			if errorOut != nil {
				*errorOut = C.CString(err.Error())
			}
			return 0
		}
	}

	sess, err := session.Load(root, id)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	h.adoptProjectWorkspace(root)
	if err := session.SaveDirBinding(root, h.workDir, sess.State.ID); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	saveLastSessionForHandle(h, root, sess.State.ID, isChats)
	h.setSession(sess)
	if !isChats {
		_ = taijicfg.RegisterProject(root, taijicfg.ProjectStorageLocal(root))
	}
	return 1
}

//export taiji_session_new
func taiji_session_new(handle C.uint64_t, projectRoot *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}

	root, _, isChats, err := resolveEmbedProjectRoot(C.GoString(projectRoot), h.cfg.Root)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}

	if h.session != nil && session.IsDraft(h.session) {
		currentRoot := strings.TrimSpace(session.ProjectRoot(h.session))
		if currentRoot == "" && h.cfg != nil {
			currentRoot = strings.TrimSpace(h.cfg.Root)
		}
		wantRoot := strings.TrimSpace(root)
		if wantRoot == currentRoot {
			h.adoptProjectWorkspace(wantRoot)
			if h.cfg != nil && len(h.session.State.Messages) == 0 {
				if strings.TrimSpace(h.cfg.Project.Provider) != "" {
					h.session.State.Provider = strings.TrimSpace(h.cfg.Project.Provider)
					h.session.State.Settings.Provider = ""
					h.session.State.Settings.Model = ""
				}
				if strings.TrimSpace(h.cfg.Project.Model) != "" {
					h.session.State.Settings.Model = ""
				}
			}
			applyGlobalChatSettings(h.cfg, h.session)
			if !isChats {
				_ = taijicfg.RegisterProject(wantRoot, taijicfg.ProjectStorageLocal(wantRoot))
			}
			return 1
		}
		if err := h.abandonCurrentDraft(); err != nil {
			if errorOut != nil {
				*errorOut = C.CString(err.Error())
			}
			return 0
		}
	}

	if root != h.cfg.Root {
		if err := h.reloadRuntime(context.Background(), root); err != nil {
			if errorOut != nil {
				*errorOut = C.CString(err.Error())
			}
			return 0
		}
	}

	providerID := effectiveProjectProvider(h.cfg)
	if providerID == "" && h.session != nil {
		providerID = strings.TrimSpace(h.session.State.Provider)
	}
	sess, err := session.New(root, "", providerID, "tui-chat")
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	h.adoptProjectWorkspace(root)
	if err := session.SaveDirBinding(root, h.workDir, sess.State.ID); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	saveLastSessionForHandle(h, root, sess.State.ID, isChats)
	h.setSession(sess)
	if !isChats {
		_ = taijicfg.RegisterProject(root, taijicfg.ProjectStorageLocal(root))
	}
	return 1
}

//export taiji_session_is_draft
func taiji_session_is_draft(handle C.uint64_t) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return 0
	}
	if session.IsDraft(h.session) {
		return 1
	}
	return 0
}

//export taiji_session_delete
func taiji_session_delete(handle C.uint64_t, projectRoot *C.char, sessionID *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}

	root, _, _, err := resolveEmbedProjectRoot(C.GoString(projectRoot), h.cfg.Root)
	if err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	id := strings.TrimSpace(C.GoString(sessionID))
	if id == "" {
		if errorOut != nil {
			*errorOut = C.CString("session id is required")
		}
		return 0
	}

	deletingCurrent := h.session != nil && h.session.State.ID == id && root == h.cfg.Root
	if err := session.Delete(root, id); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}

	if !deletingCurrent {
		return 1
	}

	_ = session.ClearDirBinding(h.cfg.Root, h.workDir)
	clearLastSessionIfMatches(root, id)
	h.setSession(nil)
	return 1
}

//export taiji_project_delete
func taiji_project_delete(handle C.uint64_t, projectRoot *C.char, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		if errorOut != nil {
			*errorOut = C.CString("invalid taiji handle")
		}
		return 0
	}

	if err := deleteProjectForHandle(h, C.GoString(projectRoot)); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

func deleteProjectForHandle(h *runtimeHandle, projectRoot string) error {
	root := strings.TrimSpace(projectRoot)
	if root == "" {
		return fmt.Errorf("project root is required")
	}
	abs, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return err
	}
	root = abs

	currentRoot := strings.TrimSpace(h.cfg.Root)
	if currentRoot != "" {
		if currentAbs, err := filepath.Abs(filepath.Clean(currentRoot)); err == nil {
			currentRoot = currentAbs
		}
	}
	deletingCurrent := currentRoot != "" && root == currentRoot

	if err := session.RemoveProject(root); err != nil {
		return err
	}

	if deletingCurrent {
		_ = session.ClearDirBinding(h.cfg.Root, h.workDir)
		clearLastSessionIfMatches(root, "")
		h.setSession(nil)
		if chatsRoot := taijicfg.AdminChatsRoot(); chatsRoot != "" {
			if err := os.MkdirAll(chatsRoot, 0o700); err == nil {
				if err := h.reloadRuntime(context.Background(), chatsRoot); err == nil {
					h.adoptProjectWorkspace(chatsRoot)
				} else {
					h.cfg.Root = chatsRoot
				}
			} else {
				h.cfg.Root = chatsRoot
			}
		}
	}
	return nil
}

//export taiji_question_reply
func taiji_question_reply(handle C.uint64_t, requestID *C.char, answersJSON *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return 0
	}
	rt, err := h.getRuntime()
	if err != nil || rt == nil || rt.Questions == nil {
		return 0
	}
	id := strings.TrimSpace(C.GoString(requestID))
	if id == "" {
		return 0
	}
	raw := strings.TrimSpace(C.GoString(answersJSON))
	if raw == "" {
		return 0
	}
	var answers []question.Answer
	if err := json.Unmarshal([]byte(raw), &answers); err != nil {
		return 0
	}
	if err := rt.Questions.Reply(question.ReplyInput{RequestID: id, Answers: answers}); err != nil {
		return 0
	}
	h.clearPendingPermission(id)
	return 1
}

//export taiji_question_reject
func taiji_question_reject(handle C.uint64_t, requestID *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return 0
	}
	rt, err := h.getRuntime()
	if err != nil || rt == nil || rt.Questions == nil {
		return 0
	}
	id := strings.TrimSpace(C.GoString(requestID))
	if id == "" {
		return 0
	}
	if err := rt.Questions.Reject(id); err != nil {
		return 0
	}
	h.clearPendingPermission(id)
	return 1
}

func (h *runtimeHandle) clearPendingPermission(requestID string) {
	if h == nil || h.session == nil {
		return
	}
	h.mu.Lock()
	p := h.session.State.PendingPermission
	if p != nil && (requestID == "" || p.RequestID == requestID) {
		h.session.State.PendingPermission = nil
		_ = h.session.Save()
	}
	h.mu.Unlock()
}

//export taiji_session_pending_permission
func taiji_session_pending_permission(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("")
	}
	h.mu.Lock()
	p := h.session.State.PendingPermission
	if p != nil && session.IsPendingPermissionExpired(p, time.Now().UTC()) {
		h.session.State.PendingPermission = nil
		_ = h.session.Save()
		p = nil
	}
	var raw []byte
	if p != nil {
		raw, _ = json.Marshal(p)
	}
	h.mu.Unlock()
	return C.CString(string(raw))
}

//export taiji_session_resolve_pending_permission
func taiji_session_resolve_pending_permission(handle C.uint64_t, requestID *C.char, answer *C.char) C.int {
	return taiji_session_resolve_pending_permission_with_goal(handle, requestID, answer, nil)
}

//export taiji_session_resolve_pending_permission_with_goal
func taiji_session_resolve_pending_permission_with_goal(handle C.uint64_t, requestID *C.char, answer *C.char, goalOut **C.char) C.int {
	if goalOut != nil {
		*goalOut = nil
	}
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return -1
	}
	id := strings.TrimSpace(C.GoString(requestID))
	rawAnswer := strings.TrimSpace(C.GoString(answer))
	choice := strings.ToLower(rawAnswer)

	h.mu.Lock()
	p := h.session.State.PendingPermission
	if p == nil || (id != "" && p.RequestID != id) {
		h.mu.Unlock()
		return 0
	}
	saved := *p
	h.session.State.PendingPermission = nil
	if session.IsPendingQuestion(&saved) {
		if strings.HasPrefix(rawAnswer, "[") {
			var parsed [][]string
			if err := json.Unmarshal([]byte(rawAnswer), &parsed); err == nil {
				poppedGoal := h.session.PopTrailingPausedPermissionUser()
				_ = h.session.Save()
				h.mu.Unlock()
				if goalOut != nil {
					resumed := session.FormatPendingQuestionResumePrompt(&saved, poppedGoal, parsed)
					*goalOut = C.CString(resumed)
				}
				return 1
			}
		}
		h.session.RecordSkippedQuestionTurn()
		_ = h.session.Save()
		h.mu.Unlock()
		return 0
	}
	approved := choice == "allow" || choice == "allow always" || choice == "allow_always"
	var poppedGoal string
	if approved {
		poppedGoal = h.session.PopTrailingPausedPermissionUser()
	} else {
		h.session.RecordDeniedPermissionTurn(saved.Action)
	}
	_ = h.session.Save()
	h.mu.Unlock()
	if approved && goalOut != nil && poppedGoal != "" {
		*goalOut = C.CString(poppedGoal)
	}

	applyRule := func(effect string) {
		if h.cfg == nil {
			return
		}
		action := strings.TrimSpace(saved.Action)
		resource := strings.TrimSpace(saved.Resource)
		if resource == "" {
			resource = "*"
		}
		if action == "" {
			return
		}
		h.cfg.Permissions = append(h.cfg.Permissions, taijicfg.PermissionRule{
			Action:   action,
			Resource: resource,
			Effect:   effect,
		})
		_ = taijicfg.SaveGlobalPermissions(h.cfg.Permissions)
		if rt, err := h.getRuntime(); err == nil && rt != nil && rt.Tools != nil {
			extra := make([]permissions.Rule, 0, len(h.cfg.Permissions))
			for _, rule := range h.cfg.Permissions {
				extra = append(extra, permissions.Rule{
					Action:   rule.Action,
					Resource: rule.Resource,
					Effect:   permissions.Effect(rule.Effect),
				})
			}
			permissions.Bind(rt.Tools, extra)
		}
	}

	switch choice {
	case "allow":
		h.mu.Lock()
		h.oneShotAllows = append(h.oneShotAllows, permissions.Rule{
			Action:   strings.TrimSpace(saved.Action),
			Resource: strings.TrimSpace(saved.Resource),
			Effect:   permissions.Allow,
		})
		h.mu.Unlock()
		return 1
	case "allow always", "allow_always":
		applyRule("allow")
		return 1
	case "deny always", "deny_always":
		applyRule("deny")
		return 0
	default:
		return 0
	}
}

//export taiji_agent_transcript
func taiji_agent_transcript(handle C.uint64_t, agentID *C.char) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("")
	}
	h.mu.Lock()
	text := session.FormatAgentTranscript(h.session.State.Settings, h.session.State.Messages, C.GoString(agentID))
	h.mu.Unlock()
	return C.CString(text)
}

//export taiji_cancel_agent
func taiji_cancel_agent(handle C.uint64_t, agentID *C.char) {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return
	}
	id := strings.TrimSpace(C.GoString(agentID))
	h.mu.Lock()
	var cancel context.CancelFunc
	if id != "" && h.agentCancels != nil {
		cancel = h.agentCancels[id]
	} else {
		cancel = h.cancel
	}
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

//export taiji_agent_transcript_view_json
func taiji_agent_transcript_view_json(handle C.uint64_t, agentID *C.char) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString(`{"messages":[]}`)
	}
	h.mu.Lock()
	view := session.AgentTranscriptView(h.session.State.Settings, h.session.State.Messages, C.GoString(agentID))
	h.mu.Unlock()
	data, err := json.Marshal(view)
	if err != nil {
		return C.CString(`{"messages":[]}`)
	}
	return C.CString(string(data))
}

//export taiji_agent_sidebar_json
func taiji_agent_sidebar_json(handle C.uint64_t, agentID *C.char) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString(`{}`)
	}
	snap := buildAgentSidebarSnapshot(h, C.GoString(agentID))
	data, err := json.Marshal(snap)
	if err != nil {
		return C.CString(`{}`)
	}
	return C.CString(string(data))
}

func (h *runtimeHandle) ensureBusWakeup(bus *agent.AgentBus) {
	if h == nil || bus == nil {
		return
	}
	bus.SetOnDeliver(func(msg agent.AgentMessage) {
		target := strings.TrimSpace(msg.To)
		if target == "" {
			return
		}
		h.mu.Lock()
		sess := h.session
		if sess == nil {
			h.mu.Unlock()
			return
		}
		if h.agentCancels == nil {
			h.agentCancels = map[string]context.CancelFunc{}
		}
		if _, running := h.agentCancels[target]; running {
			h.mu.Unlock()
			return
		}
		sub, found := sess.State.Settings.FindSubAgent(target)
		if found {
			if !sub.IsInteractive() && !sub.Persistent {
				h.mu.Unlock()
				return
			}
			ctx, cancel := context.WithCancel(context.Background())
			h.agentCancels[target] = cancel
			h.mu.Unlock()
			go h.runSubAgentFromMailbox(ctx, bus, target)
			return
		}
		primaryID := sess.State.Settings.ActiveAgentID()
		if strings.EqualFold(target, primaryID) || strings.EqualFold(target, "Taiji") {
			if h.cancel != nil {
				h.mu.Unlock()
				return
			}
			if _, running := h.agentCancels[primaryID]; running {
				h.mu.Unlock()
				return
			}
			ctx, cancel := context.WithCancel(context.Background())
			h.agentCancels[primaryID] = cancel
			h.mu.Unlock()
			go h.runRootFromMailbox(ctx, bus, primaryID)
			return
		}
		h.mu.Unlock()
	})
}

func sendAutoReplies(
	bus *agent.AgentBus,
	senderID string,
	replyText string,
	runErr error,
	msgs []agent.AgentMessage,
	tracker *agent.SentTargetsTracker,
	maxHop int,
	sendEvent func(events.Event),
) []string {
	if bus == nil {
		return nil
	}
	targets := agent.CollectAutoReplyTargets(msgs, senderID, tracker)
	if len(targets) == 0 {
		return nil
	}
	text := strings.TrimSpace(replyText)
	if runErr != nil {
		text = fmt.Sprintf("[Error from %s]: %s", senderID, runErr.Error())
	}
	if text == "" {
		return nil
	}
	var sent []string
	for _, to := range targets {
		err := bus.SendEnvelope(agent.AgentMessage{
			From:        senderID,
			To:          to,
			Text:        text,
			Hop:         maxHop,
			IsReply:     true,
			ExpectReply: false,
		})
		if err != nil {
			continue
		}
		sent = append(sent, to)
		if sendEvent != nil {
			sendEvent(events.Event{
				Type: events.TypeAgentMessage,
				Text: text,
				Data: map[string]any{
					"from":         senderID,
					"to":           to,
					"hop":          maxHop,
					"is_reply":     true,
					"expect_reply": false,
					"subagent_id":  senderID,
				},
			})
		}
	}
	return sent
}

func (h *runtimeHandle) runRootFromMailbox(ctx context.Context, bus *agent.AgentBus, primaryID string) {
	defer func() {
		h.mu.Lock()
		if h.agentCancels != nil {
			delete(h.agentCancels, primaryID)
		}
		h.mu.Unlock()
	}()

	for {
		if ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		sess := h.session
		userBusy := h.cancel != nil
		onEvent := h.onEvent
		onEventUser := h.onEventUser
		h.mu.Unlock()
		if sess == nil || userBusy {
			return
		}
		msgs := bus.Drain(primaryID)
		if len(msgs) == 0 {
			return
		}
		var goalParts []string
		maxHop := 0
		for _, m := range msgs {
			if m.Hop+1 > maxHop {
				maxHop = m.Hop + 1
			}
			goalParts = append(goalParts, agent.FormatIncomingAgentMessage(m))
		}
		goalText := strings.Join(goalParts, "\n\n")
		rt, err := h.getRuntime()
		if err != nil {
			return
		}
		sendEvent := func(ev events.Event) {
			if onEvent == nil {
				return
			}
			raw, err := json.Marshal(ev)
			if err != nil {
				return
			}
			cJSON := C.CString(string(raw))
			C.call_event(onEvent, cJSON, onEventUser)
			C.free(unsafe.Pointer(cJSON))
		}
		tracker := agent.NewSentTargetsTracker()
		runCtx := agent.WithAgentBus(ctx, bus)
		runCtx = agent.WithAgentID(runCtx, primaryID)
		runCtx = agent.WithAgentHop(runCtx, maxHop)
		runCtx = agent.WithSentTargetsTracker(runCtx, tracker)

		providerID := chatProviderID("", sess, h.cfg)
		res, runErr := agent.Run(runCtx, agent.RunRequest{
			Goal:             goalText,
			Think:            h.thinkingLevel(),
			ProviderID:       providerID,
			Session:          sess,
			Providers:        rt.Providers,
			Tools:            rt.Tools,
			Skills:           rt.Skills,
			SkillsCatalog:    rt.SkillsCatalog,
			Config:           h.cfg,
			RAG:              rt.RAG,
			Memory:           rt.Memory,
			MCP:              rt.MCP,
			DecisionProfiles: rt.DecisionProfiles,
			PackIndex:        rt.PackIndex,
			Sources:          rt.Sources,
			Artifacts:        rt.Artifacts,
			Hooks:            rt.Hooks,
			Questions:        rt.Questions,
			WorkDir:          h.workDir,
		})
		if runErr != nil {
			sendAutoReplies(bus, primaryID, "", runErr, msgs, tracker, maxHop, sendEvent)
			return
		}
		h.mu.Lock()
		if h.session != nil {
			_ = h.session.Save()
		}
		h.mu.Unlock()
		answer := strings.TrimSpace(res.Answer)
		sentReplies := sendAutoReplies(bus, primaryID, answer, nil, msgs, tracker, maxHop, sendEvent)
		if len(sentReplies) == 0 && answer != "" {
			sendEvent(events.Event{
				Type: events.TypeAgentMessage,
				Text: answer,
				Data: map[string]any{
					"from":         primaryID,
					"to":           "",
					"hop":          maxHop,
					"is_reply":     true,
					"expect_reply": false,
				},
			})
		}
	}
}

func (h *runtimeHandle) runSubAgentFromMailbox(ctx context.Context, bus *agent.AgentBus, targetID string) {
	defer func() {
		h.mu.Lock()
		if h.agentCancels != nil {
			delete(h.agentCancels, targetID)
		}
		h.mu.Unlock()
	}()

	for {
		if ctx.Err() != nil {
			return
		}
		msgs := bus.Drain(targetID)
		if len(msgs) == 0 {
			return
		}
		var goalParts []string
		maxHop := 0
		for _, m := range msgs {
			if m.Hop+1 > maxHop {
				maxHop = m.Hop + 1
			}
			goalParts = append(goalParts, agent.FormatIncomingAgentMessage(m))
		}
		goalText := strings.Join(goalParts, "\n\n")

		h.mu.Lock()
		sub, found := h.session.State.Settings.FindSubAgent(targetID)
		sess := h.session
		onEvent := h.onEvent
		onEventUser := h.onEventUser
		h.mu.Unlock()
		if !found || sess == nil {
			return
		}
		rt, err := h.getRuntime()
		if err != nil {
			return
		}
		sendEvent := func(ev events.Event) {
			if onEvent == nil {
				return
			}
			if ev.Data == nil {
				ev.Data = map[string]any{}
			}
			ev.Data["subagent_id"] = targetID
			raw, err := json.Marshal(ev)
			if err != nil {
				return
			}
			cJSON := C.CString(string(raw))
			C.call_event(onEvent, cJSON, onEventUser)
			C.free(unsafe.Pointer(cJSON))
		}
		sendEvent(events.Event{
			Type: events.TypeSubAgent,
			Text: sub.ID,
			Data: map[string]any{
				"id":                  sub.ID,
				"persona":             sub.Persona,
				"parent_id":           sub.ParentID,
				"status":              "running",
				"persistent":          sub.Persistent,
				"interactive":         sub.IsInteractive(),
				"execution_mode":      sub.ExecutionMode,
				"context_mode":        sub.ContextMode,
				"display_start_index": sub.DisplayStartIndex,
				"prompt":              goalText,
			},
		})
		tracker := agent.NewSentTargetsTracker()
		runCtx := agent.WithAgentBus(ctx, bus)
		runCtx = builtin.WithToolSessionID(runCtx, session.AgentTodoScopeID(sess.State.ID, sub.ID))
		runCtx = agent.WithAgentID(runCtx, sub.ID)
		runCtx = agent.WithAgentParentID(runCtx, sub.ParentID)
		runCtx = agent.WithAgentHop(runCtx, maxHop)
		runCtx = agent.WithSentTargetsTracker(runCtx, tracker)
		if rt.Questions != nil {
			runCtx = permissions.WithQuestionDecider(runCtx, rt.Questions, nil)
			runCtx = question.AttachRun(runCtx, question.RunConfig{
				SessionID: sess.State.ID,
				OnAsk: func(r question.Request) {
					sendEvent(events.Event{
						Type:      events.TypeUserPrompt,
						SessionID: sess.State.ID,
						IsAskUser: true,
						Data: map[string]any{
							"request_id": r.ID,
							"questions":  r.Questions,
						},
					})
				},
			})
		}
		maxSteps := 12
		if h.cfg != nil && h.cfg.Agent.MaxSteps > 0 {
			maxSteps = h.cfg.Agent.MaxSteps
		}
		providerID := chatProviderID("", sess, h.cfg)
		res, runErr := agent.Run(runCtx, agent.RunRequest{
			Goal:       goalText,
			Think:      h.thinkingLevel(),
			ProviderID: providerID,
			Providers:  rt.Providers,
			Tools:      rt.Tools,
			Config:     h.cfg,
			WorkDir:    h.workDir,
			History:    append([]provider.Message(nil), sub.Messages...),
			EventHandler: func(ev events.Event) {
				switch ev.Type {
				case events.TypeDone, events.TypeTurnMetrics, events.TypeMessage:
					return
				}
				sendEvent(ev)
			},
			StreamDelta: func(delta string) error {
				if delta == "" {
					return nil
				}
				sendEvent(events.Event{
					Type: events.TypeMessage,
					Text: delta,
					Data: map[string]any{"delta": true},
				})
				return nil
			},
			StreamThinkDelta: func(delta string) error {
				if delta == "" {
					return nil
				}
				sendEvent(events.Event{
					Type: events.TypeThinkDelta,
					Text: delta,
				})
				return nil
			},
			StreamThoughtStart: func(thoughtNum int) error {
				sendEvent(events.Event{
					Type: events.TypeThoughtStart,
					Data: map[string]any{"thought_num": thoughtNum},
				})
				return nil
			},
			SubRun: agent.SubRunConfig{
				Enabled:          true,
				MaxSteps:         maxSteps,
				SkipTurnRouter:   true,
				SkipHooks:        true,
				SkipMemoryPasses: true,
			},
		})
		if runErr != nil {
			sendEvent(events.Event{
				Type: events.TypeSubAgent,
				Text: sub.ID,
				Data: map[string]any{"id": sub.ID, "parent_id": sub.ParentID, "status": "error", "interactive": sub.IsInteractive()},
			})
			sendAutoReplies(bus, sub.ID, "", runErr, msgs, tracker, maxHop, sendEvent)
			return
		}
		transcript := res.Messages
		if len(transcript) > 0 && transcript[0].Role == provider.RoleSystem {
			transcript = transcript[1:]
		}
		h.mu.Lock()
		h.session.State.Settings.KeepSubAgent(sub.ID, transcript)
		_ = h.session.Save()
		h.mu.Unlock()
		sendEvent(events.Event{
			Type: events.TypeSubAgent,
			Text: sub.ID,
			Data: map[string]any{
				"id":                  sub.ID,
				"persona":             sub.Persona,
				"parent_id":           sub.ParentID,
				"status":              "idle",
				"persistent":          sub.Persistent,
				"interactive":         sub.IsInteractive(),
				"execution_mode":      sub.ExecutionMode,
				"context_mode":        sub.ContextMode,
				"display_start_index": sub.DisplayStartIndex,
			},
		})
		sendAutoReplies(bus, sub.ID, res.Answer, nil, msgs, tracker, maxHop, sendEvent)
	}
}

//export taiji_chat_agent
func taiji_chat_agent(handle C.uint64_t, agentID *C.char, goal *C.char, providerName *C.char, onDelta C.taiji_delta_cb, onDone C.taiji_done_cb, userData unsafe.Pointer) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		cErr := C.CString("invalid taiji handle")
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}
	targetID := strings.TrimSpace(C.GoString(agentID))
	h.mu.Lock()
	sub, found := h.session.State.Settings.FindSubAgent(targetID)
	primaryID := h.session.State.Settings.ActiveAgentID()
	h.mu.Unlock()
	if targetID == "" || (!found && targetID == primaryID) {
		return taiji_chat(handle, goal, providerName, onDelta, onDone, userData)
	}
	if !found {
		cErr := C.CString("sub-agent not found")
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}
	if !sub.IsInteractive() {
		cErr := C.CString("sub-agent is read-only")
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	goalText := strings.TrimSpace(C.GoString(goal))
	providerID := chatProviderID(C.GoString(providerName), h.session, h.cfg)
	rt, rtErr := h.getRuntime()
	if rtErr != nil {
		cErr := C.CString(rtErr.Error())
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	if h.agentCancels == nil {
		h.agentCancels = map[string]context.CancelFunc{}
	}
	h.agentCancels[targetID] = cancel
	onEvent := h.onEvent
	onEventUser := h.onEventUser
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.agentCancels != nil {
			delete(h.agentCancels, targetID)
		}
		h.mu.Unlock()
	}()

	sendEvent := func(ev events.Event) {
		if onEvent == nil {
			return
		}
		if ev.Data == nil {
			ev.Data = map[string]any{}
		}
		ev.Data["subagent_id"] = targetID
		raw, err := json.Marshal(ev)
		if err != nil {
			return
		}
		cJSON := C.CString(string(raw))
		C.call_event(onEvent, cJSON, onEventUser)
		C.free(unsafe.Pointer(cJSON))
	}

	streamed := false
	sendDelta := func(delta string) error {
		if delta == "" {
			return nil
		}
		streamed = true
		cDelta := C.CString(delta)
		C.call_delta(onDelta, cDelta, userData)
		C.free(unsafe.Pointer(cDelta))
		return nil
	}

	sendEvent(events.Event{
		Type: events.TypeSubAgent,
		Text: sub.ID,
		Data: map[string]any{
			"id":                  sub.ID,
			"persona":             sub.Persona,
			"parent_id":           sub.ParentID,
			"status":              "running",
			"persistent":          sub.Persistent,
			"interactive":         true,
			"execution_mode":      sub.ExecutionMode,
			"context_mode":        sub.ContextMode,
			"display_start_index": sub.DisplayStartIndex,
			"prompt":              goalText,
		},
	})

	maxSteps := 12
	if h.cfg != nil && h.cfg.Agent.MaxSteps > 0 {
		maxSteps = h.cfg.Agent.MaxSteps
	}
	if rt.Questions != nil {
		ctx = permissions.WithQuestionDecider(ctx, rt.Questions, nil)
		ctx = question.AttachRun(ctx, question.RunConfig{
			SessionID: h.session.State.ID,
			OnAsk: func(r question.Request) {
				sendEvent(events.Event{
					Type:      events.TypeUserPrompt,
					SessionID: h.session.State.ID,
					IsAskUser: true,
					Data: map[string]any{
						"request_id": r.ID,
						"questions":  r.Questions,
					},
				})
			},
		})
	}

	bus := agent.SessionBus(h.session.State.ID)
	h.ensureBusWakeup(bus)
	ctx = agent.WithAgentBus(ctx, bus)
	ctx = builtin.WithToolSessionID(ctx, session.AgentTodoScopeID(h.session.State.ID, sub.ID))
	ctx = agent.WithAgentID(ctx, sub.ID)
	ctx = agent.WithAgentParentID(ctx, sub.ParentID)
	res, err := agent.Run(ctx, agent.RunRequest{
		Goal:       goalText,
		Think:      h.thinkingLevel(),
		ProviderID: providerID,
		Providers:  rt.Providers,
		Tools:      rt.Tools,
		Config:     h.cfg,
		WorkDir:    h.workDir,
		History:    append([]provider.Message(nil), sub.Messages...),
		EventHandler: func(ev events.Event) {
			switch ev.Type {
			case events.TypeDone, events.TypeTurnMetrics, events.TypeMessage:
				return
			}
			sendEvent(ev)
		},
		StreamDelta: sendDelta,
		StreamThinkDelta: func(delta string) error {
			if delta == "" {
				return nil
			}
			sendEvent(events.Event{
				Type: events.TypeThinkDelta,
				Text: delta,
			})
			return nil
		},
		StreamThoughtStart: func(thoughtNum int) error {
			sendEvent(events.Event{
				Type: events.TypeThoughtStart,
				Data: map[string]any{"thought_num": thoughtNum},
			})
			return nil
		},
		SubRun: agent.SubRunConfig{
			Enabled:          true,
			MaxSteps:         maxSteps,
			SkipTurnRouter:   true,
			SkipHooks:        true,
			SkipMemoryPasses: true,
		},
	})

	if err != nil {
		status := "idle"
		if !isUserCancellation(err) {
			status = "error"
		}
		sendEvent(events.Event{
			Type: events.TypeSubAgent,
			Text: sub.ID,
			Data: map[string]any{"id": sub.ID, "parent_id": sub.ParentID, "status": status, "interactive": true},
		})
		cErr := C.CString(err.Error())
		C.call_done(onDone, 0, cErr, nil, userData)
		C.free(unsafe.Pointer(cErr))
		return 0
	}

	transcript := res.Messages
	if len(transcript) > 0 && transcript[0].Role == provider.RoleSystem {
		transcript = transcript[1:]
	}
	h.mu.Lock()
	h.session.State.Settings.KeepSubAgent(sub.ID, transcript)
	_ = h.session.Save()
	h.mu.Unlock()

	sendEvent(events.Event{
		Type: events.TypeSubAgent,
		Text: sub.ID,
		Data: map[string]any{
			"id":                  sub.ID,
			"persona":             sub.Persona,
			"parent_id":           sub.ParentID,
			"status":              "idle",
			"persistent":          sub.Persistent,
			"interactive":         true,
			"execution_mode":      sub.ExecutionMode,
			"context_mode":        sub.ContextMode,
			"display_start_index": sub.DisplayStartIndex,
		},
	})

	answer := strings.TrimSpace(res.Answer)
	if !streamed && answer != "" {
		cAnswer := C.CString(answer)
		C.call_delta(onDelta, cAnswer, userData)
		C.free(unsafe.Pointer(cAnswer))
	}
	cAnswer := C.CString(answer)
	C.call_done(onDone, 1, nil, cAnswer, userData)
	C.free(unsafe.Pointer(cAnswer))
	return 1
}

//export taiji_agent_transcript_json
func taiji_agent_transcript_json(handle C.uint64_t, agentID *C.char) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("[]")
	}
	h.mu.Lock()
	entries := session.AgentTranscriptMessages(h.session.State.Settings, h.session.State.Messages, C.GoString(agentID))
	h.mu.Unlock()
	if entries == nil {
		entries = []session.AgentTranscriptMessage{}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return C.CString("[]")
	}
	return C.CString(string(data))
}

//export taiji_settings_get_local
func taiji_settings_get_local(handle C.uint64_t, scope *C.char) *C.char {
	return settingsJSON(handle, scope, false)
}

//export taiji_settings_get
func taiji_settings_get(handle C.uint64_t, scope *C.char) *C.char {
	return settingsJSON(handle, scope, true)
}

func settingsJSON(handle C.uint64_t, scope *C.char, refreshProviders bool) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString("{}")
	}
	if refreshProviders && h.cfg != nil {
		res, err := provider.RefreshProvidersFromWuji(context.Background(), h.cfg)
		if err == nil && (res.Added > 0 || res.Updated > 0) {
			_ = h.cfg.Save()
			if rt, rtErr := h.getRuntime(); rtErr == nil && rt != nil && rt.Providers != nil {
				_ = rt.Providers.EnsureFromConfig(h.cfg)
			}
		}
	}
	payload := buildSettingsPayload(h, C.GoString(scope))
	raw, err := json.Marshal(payload)
	if err != nil {
		return C.CString("{}")
	}
	return C.CString(string(raw))
}

//export taiji_settings_apply
func taiji_settings_apply(handle C.uint64_t, jsonPayload *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return 0
	}
	var payload settingsPayload
	if err := json.Unmarshal([]byte(C.GoString(jsonPayload)), &payload); err != nil {
		return 0
	}
	if err := applySettingsPayload(h, payload); err != nil {
		return 0
	}
	return 1
}

//export taiji_set_tool_permission
func taiji_set_tool_permission(handle C.uint64_t, toolName *C.char, effect *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil {
		return 0
	}
	name := strings.TrimSpace(C.GoString(toolName))
	eff := strings.ToLower(strings.TrimSpace(C.GoString(effect)))
	if name == "" || (eff != "allow" && eff != "ask" && eff != "deny") {
		return 0
	}
	h.rtMu.RLock()
	rt := h.rt
	h.rtMu.RUnlock()
	var reg *tools.Registry
	if rt != nil {
		reg = rt.Tools
	}
	var st *session.Settings
	if h.session != nil {
		st = &h.session.State.Settings
	}
	if err := settings.SetToolPermission(h.cfg, reg, st, name, eff); err != nil {
		return 0
	}
	if err := h.cfg.Save(); err != nil {
		return 0
	}
	if h.session != nil {
		_ = h.session.Save()
	}
	return 1
}

func (h *runtimeHandle) emitSTTStopped(errMsg string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	onEvent := h.onEvent
	onEventUser := h.onEventUser
	h.mu.Unlock()
	if onEvent == nil {
		return
	}
	raw, err := json.Marshal(map[string]string{
		"type":  "stt_stopped",
		"error": strings.TrimSpace(errMsg),
	})
	if err != nil {
		return
	}
	cJSON := C.CString(string(raw))
	C.call_event(onEvent, cJSON, onEventUser)
	C.free(unsafe.Pointer(cJSON))
}

func (h *runtimeHandle) emitSTTLevel(level float64, speaking bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	onEvent := h.onEvent
	onEventUser := h.onEventUser
	h.mu.Unlock()
	if onEvent == nil {
		return
	}
	raw, err := json.Marshal(map[string]any{
		"type":     "stt_level",
		"level":    level,
		"speaking": speaking,
	})
	if err != nil {
		return
	}
	cJSON := C.CString(string(raw))
	C.call_event(onEvent, cJSON, onEventUser)
	C.free(unsafe.Pointer(cJSON))
}

func (h *runtimeHandle) emitSTTPartial(text string) {
	if h == nil || strings.TrimSpace(text) == "" {
		return
	}
	h.mu.Lock()
	onEvent := h.onEvent
	onEventUser := h.onEventUser
	h.mu.Unlock()
	if onEvent == nil {
		return
	}
	raw, err := json.Marshal(map[string]string{
		"type": "stt_partial",
		"text": text,
	})
	if err != nil {
		return
	}
	cJSON := C.CString(string(raw))
	C.call_event(onEvent, cJSON, onEventUser)
	C.free(unsafe.Pointer(cJSON))
}

//export taiji_stt_toggle
func taiji_stt_toggle(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString(`{"error":"runtime not ready"}`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out := h.sttToggle(ctx)
	raw, err := json.Marshal(out)
	if err != nil {
		return C.CString(`{"error":"encode result"}`)
	}
	return C.CString(string(raw))
}

//export taiji_tts_speak
func taiji_tts_speak(handle C.uint64_t, text *C.char, key *C.char) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString(`{"error":"runtime not ready"}`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out := h.ttsSpeak(ctx, C.GoString(text), C.GoString(key))
	raw, err := json.Marshal(out)
	if err != nil {
		return C.CString(`{"error":"encode result"}`)
	}
	return C.CString(string(raw))
}

//export taiji_tts_stop
func taiji_tts_stop(handle C.uint64_t) {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if ok && h != nil {
		h.ttsStop()
	}
}

func (h *runtimeHandle) emitCallEvent(payload map[string]any) {
	if h == nil || payload == nil {
		return
	}
	h.mu.Lock()
	onEvent := h.onEvent
	onEventUser := h.onEventUser
	h.mu.Unlock()
	if onEvent == nil {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	cJSON := C.CString(string(raw))
	C.call_event(onEvent, cJSON, onEventUser)
	C.free(unsafe.Pointer(cJSON))
}

//export taiji_call_start
func taiji_call_start(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString(`{"active":false,"state":"idle","error":"runtime not ready"}`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := json.Marshal(h.callStart(ctx))
	if err != nil {
		return C.CString(`{"active":false,"state":"idle","error":"encode result"}`)
	}
	return C.CString(string(raw))
}

//export taiji_call_stop
func taiji_call_stop(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString(`{"active":false,"state":"idle"}`)
	}
	raw, err := json.Marshal(h.callStop())
	if err != nil {
		return C.CString(`{"active":false,"state":"idle"}`)
	}
	return C.CString(string(raw))
}

//export taiji_call_set_muted
func taiji_call_set_muted(handle C.uint64_t, muted C.int) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString(`{"active":false,"state":"idle"}`)
	}
	raw, err := json.Marshal(h.callSetMuted(muted != 0))
	if err != nil {
		return C.CString(`{"active":false,"state":"idle"}`)
	}
	return C.CString(string(raw))
}

//export taiji_call_force_send
func taiji_call_force_send(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString(`{"active":false,"state":"idle"}`)
	}
	raw, err := json.Marshal(h.callForceSend())
	if err != nil {
		return C.CString(`{"active":false,"state":"idle"}`)
	}
	return C.CString(string(raw))
}

//export taiji_tts_status
func taiji_tts_status(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil {
		return C.CString(`{"speaking":false}`)
	}
	raw, err := json.Marshal(h.ttsStatus())
	if err != nil {
		return C.CString(`{"speaking":false}`)
	}
	return C.CString(string(raw))
}

//export taiji_template_apply
func taiji_template_apply(handle C.uint64_t, templateID *C.char) C.int {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.cfg == nil || h.session == nil {
		return 0
	}
	id := strings.TrimSpace(C.GoString(templateID))
	if id == "" {
		return 0
	}
	if err := session.ApplyChatTemplate(h.session, h.cfg.Root, id); err != nil {
		return 0
	}
	return 1
}

//export taiji_presentation_mode
func taiji_presentation_mode(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, ok := handles[uint64(handle)]
	handlesMu.Unlock()
	if !ok || h == nil || h.session == nil {
		return C.CString("markdown")
	}
	return C.CString(h.session.PresentationMode())
}
