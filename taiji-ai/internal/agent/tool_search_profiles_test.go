package agent

import (
	"context"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func hasToolNamed(defs []provider.ToolDef, name string) bool {
	for _, d := range defs {
		if d.Name == name {
			return true
		}
	}
	return false
}

func TestLocal16GBExposesToolSearchAndDocumentsDeferredToolsAndSubAgents(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id:        "local-mock",
		responses: []provider.CompletionResponse{{Content: "ok"}},
	}
	providers := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": rec})
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})

	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 4, ModelProfile: string(taijicfg.ModelProfileLocal16GB)},
	}
	_, err := Run(context.Background(), RunRequest{
		Goal:      "Start a subagent to tell a story",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(rec.requests) == 0 {
		t.Fatal("expected at least one provider request")
	}
	req := rec.requests[0]
	if !hasToolNamed(req.Tools, toolSearchName) {
		t.Fatalf("local_16gb must expose %s, got tools: %v", toolSearchName, toolNamesOf(req.Tools))
	}
	if len(req.Tools) > 8 {
		t.Fatalf("local_16gb should stay lean (<= 8 tools including tool_search), got %d: %v", len(req.Tools), toolNamesOf(req.Tools))
	}
	sys := ""
	if len(req.Messages) > 0 {
		sys = req.Messages[0].Content
	}
	if !strings.Contains(sys, "tool_search") {
		t.Fatalf("system prompt must document tool_search:\n%s", sys)
	}
	if !strings.Contains(sys, "delegate_task") {
		t.Fatalf("system prompt must list delegate_task as available via tool_search:\n%s", sys)
	}
	if !strings.Contains(sys, "continue_id") {
		t.Fatalf("system prompt must include delegateControlAppendix when delegate_task is allowed:\n%s", sys)
	}
}

func TestFrontierExposesToolSearchAppendixAndDelegateControls(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id:        "frontier-mock",
		responses: []provider.CompletionResponse{{Content: "ok"}},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})

	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 4, ModelProfile: string(taijicfg.ModelProfileFrontierChat)},
	}
	_, err := Run(context.Background(), RunRequest{
		Goal:      "Start a subagent",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	req := rec.requests[0]
	if !hasToolNamed(req.Tools, toolSearchName) {
		t.Fatalf("frontier_chat must expose %s, got tools: %v", toolSearchName, toolNamesOf(req.Tools))
	}
	sys := req.Messages[0].Content
	if !strings.Contains(sys, "Available via tool_search:") {
		t.Fatalf("frontier_chat system prompt must list available deferred tools:\n%s", sys)
	}
	if !strings.Contains(sys, "delegate_task") || !strings.Contains(sys, "continue_id") {
		t.Fatalf("frontier_chat system prompt must include delegate_task controls:\n%s", sys)
	}
}

func TestToolSearchRespectsDeniedBuiltinTool(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "local-mock", "goal")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.BuiltinToolsDeny = []string{"delegate_task"}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id:        "local-mock",
		responses: []provider.CompletionResponse{{Content: "ok"}},
	}
	providers := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": rec})
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})

	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 4, ModelProfile: string(taijicfg.ModelProfileLocal16GB)},
	}
	_, err = Run(context.Background(), RunRequest{
		Goal:      "Do work",
		Session:   sess,
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	sys := rec.requests[0].Messages[0].Content
	if strings.Contains(sys, "continue_id") || strings.Contains(sys, "delegate_task") {
		t.Fatalf("denied delegate_task must not appear in system prompt:\n%s", sys)
	}

	ctx := session.WithRunContext(context.Background(), sess.AgentRuntimeForRun(cfg))
	_, err = runToolSearch(ctx, reg, nil, `{"name":"delegate_task","args_json":"{\"prompt\":\"hi\"}"}`)
	if err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected tool_search invocation of denied delegate_task to fail as disabled, got err=%v", err)
	}
}

func TestLocal16GBCanSearchAndInvokeDelegateTaskViaToolSearch(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "local-mock", "story")
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry()
	builtin.Register(reg)

	seq := &sequenceProvider{
		id: "local-mock",
		responses: []provider.CompletionResponse{
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-search",
					Name: toolSearchName,
					Args: `{"query":"delegate"}`,
				}},
			},
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-call",
					Name: toolSearchName,
					Args: `{"name":"delegate_task","args_json":"{\"prompt\":\"tell a short story\"}"}`,
				}},
			},
			// Sub-agent response inside delegate_task:
			{Content: "Once upon a time, a tiny robot learned to sing."},
			// Parent final response:
			{Content: "Subagent finished telling the story."},
		},
	}
	providers := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": seq})
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})

	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 6, ModelProfile: string(taijicfg.ModelProfileLocal16GB)},
	}
	res, err := Run(context.Background(), RunRequest{
		Goal:      "Start a subagent to tell a short story",
		Session:   sess,
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	sawSearchHit := false
	sawSubAgentStory := false
	for _, m := range res.Messages {
		if m.Role == provider.RoleTool && m.ToolCallID == "tc-search" && strings.Contains(m.Content, "delegate_task") {
			sawSearchHit = true
		}
		if m.Role == provider.RoleTool && m.ToolCallID == "tc-call" && strings.Contains(m.Content, "tiny robot") {
			sawSubAgentStory = true
		}
	}
	if !sawSearchHit {
		t.Fatalf("expected tool_search query to find delegate_task; messages=%+v", res.Messages)
	}
	if !sawSubAgentStory {
		t.Fatalf("expected tool_search call to run delegate_task and return subagent story; messages=%+v", res.Messages)
	}
}

func TestToolSearchEmptyQueryIndicatesRemainingTools(t *testing.T) {
	reg := tools.NewRegistry()
	builtin.Register(reg)
	_, deferred := applyDeferredToolSurfaceWithRegistry(toProviderTools(reg.Definitions()), reg, false)
	if len(deferred) <= 20 {
		t.Skipf("expected > 20 deferred builtin tools, got %d", len(deferred))
	}
	res, err := runToolSearch(context.Background(), reg, deferred, `{"query":""}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "more; pass query to filter") {
		t.Fatalf("expected truncation notice in empty-query listing, got:\n%s", res.Text)
	}
}
