package agent

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

type streamingSubAgentProvider struct {
	id string
}

func (p *streamingSubAgentProvider) ID() string   { return p.id }
func (p *streamingSubAgentProvider) Type() string { return "mock" }
func (p *streamingSubAgentProvider) Complete(_ context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	if req.OnThinkDelta != nil {
		_ = req.OnThinkDelta("checking logs first")
	}
	if req.OnDelta != nil {
		_ = req.OnDelta("Found 2 warnings.")
	}
	return &provider.CompletionResponse{
		Content:        "Found 2 warnings.",
		ThinkingBlocks: []provider.ThinkingBlock{{Index: 0, Text: "checking logs first", Source: "reasoning"}},
	}, nil
}

func TestDelegateTaskEmitsPromptAndLiveStreamingEvents(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "s", "goal")
	if err != nil {
		t.Fatal(err)
	}
	prov := &streamingSubAgentProvider{id: "s"}
	providers := provider.NewStaticRegistry("s", map[string]provider.Provider{"s": prov})
	reg := tools.NewRegistry()
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})
	tool, ok := reg.Get(delegateTaskToolName)
	if !ok {
		t.Fatal("missing delegate_task")
	}

	var mu sync.Mutex
	var seen []events.Event
	doneCh := make(chan struct{}, 1)
	ctx := session.WithActiveSession(context.Background(), sess)
	ctx = WithEventEmitter(ctx, func(ev events.Event) {
		mu.Lock()
		seen = append(seen, ev)
		mu.Unlock()
		if ev.Type == events.TypeSubAgent && ev.Data != nil {
			if status, _ := ev.Data["status"].(string); status == "idle" {
				select {
				case doneCh <- struct{}{}:
				default:
				}
			}
		}
	})
	if _, err := tool.Run(ctx, map[string]any{
		"prompt":         "inspect the logs",
		"execution_mode": "async",
		"persistent":     true,
	}); err != nil {
		t.Fatalf("delegate_task failed: %v", err)
	}
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async sub-agent to finish streaming")
	}

	mu.Lock()
	snapshot := append([]events.Event(nil), seen...)
	mu.Unlock()

	sawPrompt := false
	sawThink := false
	sawDelta := false
	for _, ev := range snapshot {
		if ev.Type == events.TypeSubAgent && ev.Data != nil {
			if status, _ := ev.Data["status"].(string); status == "running" {
				if p, _ := ev.Data["prompt"].(string); p == "inspect the logs" {
					sawPrompt = true
				}
			}
		}
		if ev.Type == events.TypeThinkDelta && ev.Data != nil {
			if sid, _ := ev.Data["subagent_id"].(string); sid != "" && strings.Contains(ev.Text, "checking logs") {
				sawThink = true
			}
		}
		if ev.Type == events.TypeMessage && ev.Data != nil {
			sid, _ := ev.Data["subagent_id"].(string)
			isDelta, _ := ev.Data["delta"].(bool)
			if sid != "" && isDelta && strings.Contains(ev.Text, "Found 2 warnings") {
				sawDelta = true
			}
		}
	}
	if !sawPrompt {
		t.Fatalf("expected running TypeSubAgent event to include prompt; events=%+v", snapshot)
	}
	if !sawThink {
		t.Fatalf("expected live TypeThinkDelta event tagged with subagent_id; events=%+v", snapshot)
	}
	if !sawDelta {
		t.Fatalf("expected live TypeMessage delta event tagged with subagent_id; events=%+v", snapshot)
	}
}

type askPermissionTool struct{}

func (askPermissionTool) Name() string        { return "write_demo" }
func (askPermissionTool) Description() string { return "demo write requiring permission" }
func (askPermissionTool) Parameters() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}}
}
func (askPermissionTool) Run(ctx context.Context, _ map[string]any) (string, error) {
	if err := permissions.Check(ctx, permissions.Engine{Rules: []permissions.Rule{{Action: "write_demo", Effect: permissions.Ask}}}, "write_demo", []string{"demo.txt"}); err != nil {
		return "", err
	}
	return "written", nil
}

type callWriteDemoOnceProvider struct {
	called bool
}

func (p *callWriteDemoOnceProvider) ID() string   { return "s" }
func (p *callWriteDemoOnceProvider) Type() string { return "mock" }
func (p *callWriteDemoOnceProvider) Complete(_ context.Context, _ provider.CompletionRequest) (*provider.CompletionResponse, error) {
	if !p.called {
		p.called = true
		return &provider.CompletionResponse{
			ToolCalls: []provider.ToolCall{{ID: "tc-1", Name: "write_demo", Args: `{"path":"demo.txt"}`}},
		}, nil
	}
	return &provider.CompletionResponse{Content: "done"}, nil
}

func TestDelegateTaskTagsUserPromptWithSubAgentID(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "s", "goal")
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry()
	reg.Register(askPermissionTool{})
	prov := &callWriteDemoOnceProvider{}
	providers := provider.NewStaticRegistry("s", map[string]provider.Provider{"s": prov})
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})
	tool, _ := reg.Get(delegateTaskToolName)

	qsvc := question.NewService(nil)
	var seen []events.Event
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ctx = session.WithActiveSession(ctx, sess)
	ctx = WithEventEmitter(ctx, func(ev events.Event) {
		seen = append(seen, ev)
		if ev.Type == events.TypeUserPrompt && ev.Data != nil {
			if reqID, _ := ev.Data["request_id"].(string); reqID != "" {
				go func(id string) {
					time.Sleep(15 * time.Millisecond)
					_ = qsvc.Reply(question.ReplyInput{RequestID: id, Answers: []question.Answer{{"Allow"}}})
				}(reqID)
			}
		}
	})
	ctx = permissions.WithQuestionDecider(ctx, qsvc, nil)
	ctx = question.AttachRun(ctx, question.RunConfig{
		SessionID: sess.State.ID,
		OnAsk: func(r question.Request) {
			if emit := EventEmitterFrom(ctx); emit != nil {
				emit(events.Event{
					Type:      events.TypeUserPrompt,
					SessionID: sess.State.ID,
					IsAskUser: true,
					Data: map[string]any{
						"request_id": r.ID,
						"questions":  r.Questions,
					},
				})
			}
		},
	})

	if _, err := tool.Run(ctx, map[string]any{
		"prompt":         "write demo.txt",
		"execution_mode": "sync",
	}); err != nil {
		t.Fatalf("delegate_task failed: %v", err)
	}

	sawTaggedPrompt := false
	for _, ev := range seen {
		if ev.Type == events.TypeUserPrompt && ev.Data != nil {
			if sid, _ := ev.Data["subagent_id"].(string); sid != "" {
				sawTaggedPrompt = true
			}
		}
	}
	if !sawTaggedPrompt {
		t.Fatalf("expected subagent TypeUserPrompt to include subagent_id; events=%+v", seen)
	}
}

func TestDelegateTaskDocumentsAsyncAndContextModeOptions(t *testing.T) {
	tool := DelegateTask{}
	desc := tool.Description()
	note := delegateControlAppendix()

	for _, label := range []struct {
		name string
		text string
	}{
		{"Description", desc},
		{"delegateControlAppendix", note},
	} {
		for _, needle := range []string{"execution_mode", "sync", "async", "context_mode", "clone", "clean", "persistent"} {
			if !strings.Contains(label.text, needle) {
				t.Fatalf("%s missing %q:\n%s", label.name, needle, label.text)
			}
		}
	}
}
