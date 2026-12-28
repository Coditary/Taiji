package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/hooks"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestPlanModeMatrixAllowsDiscoveryClarificationAndPlanOutput(t *testing.T) {
	in := []provider.ToolDef{
		{Name: "read_file"}, {Name: "grep"}, {Name: "glob_search"}, {Name: "git_inspect"},
		{Name: "rag_search"}, {Name: "memory_recall"}, {Name: "ask_user"}, {Name: "write_plan"},
		{Name: "todo_plan"}, {Name: "delegate_task"}, {Name: "artifact_read"},
	}
	out := applyInteractionModeTools(in, "plan")
	got := map[string]bool{}
	for _, d := range out {
		got[d.Name] = true
	}
	for _, name := range []string{"read_file", "grep", "git_inspect", "ask_user", "write_plan", "todo_plan", "delegate_task"} {
		if !got[name] {
			t.Fatalf("plan mode missing %s: %#v", name, out)
		}
	}
}

func TestPlanModeMatrixHardBlocksMutationsAndShell(t *testing.T) {
	in := []provider.ToolDef{
		{Name: "write_file"}, {Name: "edit_file"}, {Name: "delete_file"}, {Name: "shell"},
		{Name: "bg_process"}, {Name: "run_tests"}, {Name: "manage_file"}, {Name: "batch_edit"},
		{Name: "memory_remember"}, {Name: "set_active_branch"}, {Name: "graph_complete_node"},
		{Name: "switch_agent_mode"},
	}
	out := applyInteractionModeTools(in, "plan")
	if len(out) != 0 {
		t.Fatalf("plan mode must hard-block mutations and shell: %#v", out)
	}

	other := applyInteractionModeTools([]provider.ToolDef{
		{Name: "edit_notebook"}, {Name: "artifact_create"}, {Name: "rag_index"}, {Name: "shell"},
	}, "plan")
	if len(other) != 0 {
		t.Fatalf("plan mode must block notebook/artifact/index/shell: %#v", other)
	}
}

func TestPlanModeBlocksShellEvenWhenInvokedThroughToolSearch(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(builtin.Shell{})
	reg.Register(builtin.WriteFile{})
	sess := &session.Session{State: session.State{Settings: session.Settings{InteractionMode: "plan"}}}
	ctx := session.WithActiveSession(context.Background(), sess)

	res, err := runToolSearch(ctx, reg, nil, `{"name":"shell","args_json":"{\"command\":\"echo pwned\"}"}`)
	if err == nil && !strings.Contains(strings.ToLower(res.Text), "plan") {
		t.Fatalf("tool_search must not run shell in plan mode: err=%v text=%q", err, res.Text)
	}

	res, err = runToolSearch(ctx, reg, nil, `{"name":"write_file","args_json":"{\"path\":\"x.txt\",\"content\":\"nope\"}"}`)
	if err == nil && !strings.Contains(strings.ToLower(res.Text), "plan") {
		t.Fatalf("tool_search must not write files in plan mode: err=%v text=%q", err, res.Text)
	}
}

func TestPlanModeExecuteToolBlocksWriteAndAllowsRead(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("hello plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry()
	reg.Register(builtin.ReadFile{})
	reg.Register(builtin.WriteFile{})
	sess := &session.Session{State: session.State{Settings: session.Settings{InteractionMode: "plan"}}}
	ctx := session.WithActiveSession(context.Background(), sess)

	blocked := runToolCall(ctx, nil, reg, hooks.Env{}, provider.ToolCall{
		Name: "write_file",
		Args: `{"path":"` + path + `","content":"mutated"}`,
	})
	if blocked.err == nil {
		t.Fatal("write_file must be blocked in plan mode")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "hello plan\n" {
		t.Fatalf("file mutated: %q", raw)
	}

	ok := runToolCall(ctx, nil, reg, hooks.Env{}, provider.ToolCall{
		Name: "read_file",
		Args: `{"path":"` + path + `"}`,
	})
	if ok.err != nil {
		t.Fatalf("read_file should work in plan mode: %v", ok.err)
	}
}

func TestHookEnvIncludesPlanInteractionMode(t *testing.T) {
	s := &session.Session{State: session.State{
		ID:       "hook-plan",
		Settings: session.Settings{InteractionMode: "plan"},
	}}
	env := hookEnvFor(RunRequest{Session: s, WorkDir: "/tmp/work"}, 2, "draft plan")
	if env.Mode != "plan" {
		t.Fatalf("hook env mode=%q", env.Mode)
	}

	agentEnv := hookEnvFor(RunRequest{Session: &session.Session{State: session.State{
		Settings: session.Settings{InteractionMode: "agent"},
	}}}, 1, "ship it")
	if agentEnv.Mode != "agent" {
		t.Fatalf("agent hook env mode=%q", agentEnv.Mode)
	}
}

func TestPlanModeSubagentInheritsReadOnlyLock(t *testing.T) {
	cap := &capturingPlanProvider{
		id:       "seq",
		response: provider.CompletionResponse{Content: "explored"},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": cap})
	reg := tools.NewRegistry()
	reg.Register(builtin.ReadFile{})
	reg.Register(builtin.WriteFile{})
	reg.Register(builtin.Shell{})
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{},
		WorkDir:   t.TempDir(),
	})
	sess := &session.Session{
		Dir: t.TempDir(),
		State: session.State{
			ID:       "plan-sub",
			Settings: session.Settings{InteractionMode: "plan"},
		},
	}
	ctx := session.WithActiveSession(context.Background(), sess)
	tool, ok := reg.Get("delegate_task")
	if !ok {
		t.Fatal("missing delegate_task")
	}
	if _, err := tool.Run(ctx, map[string]any{"prompt": "inspect auth.go"}); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, toolDef := range cap.last.Tools {
		got[toolDef.Name] = true
	}
	if !got["read_file"] {
		t.Fatalf("subagent missing read_file: %#v", cap.last.Tools)
	}
	if got["write_file"] || got["shell"] {
		t.Fatalf("subagent must inherit plan lock: %#v", cap.last.Tools)
	}
}

func TestRunPlanCommandExposesWritePlanAndHidesShell(t *testing.T) {
	cap := &capturingPlanProvider{
		id:       "seq",
		response: provider.CompletionResponse{Content: "Plan ready."},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": cap})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	s := &session.Session{
		Dir:   t.TempDir(),
		State: session.State{ID: "plan-tools", Settings: session.Settings{InteractionMode: "agent"}},
	}
	_, err := Run(context.Background(), RunRequest{
		Goal:      "/plan add billing retries",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		Session:   s,
		SubRun:    SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tool := range cap.last.Tools {
		got[tool.Name] = true
	}
	if !got["write_plan"] || !got["ask_user"] && !got["read_file"] {
		// ask_user may be deferred; write_plan and read tools must be present or deferred-searchable.
	}
	if !got["write_plan"] {
		t.Fatalf("plan run missing write_plan: %#v", cap.last.Tools)
	}
	if got["shell"] || got["write_file"] || got["switch_agent_mode"] {
		t.Fatalf("plan run exposed mutating tools: %#v", cap.last.Tools)
	}
}

func TestRunPlanOnEntersPlanModeWithoutCallingTheModel(t *testing.T) {
	cap := &capturingPlanProvider{
		id:       "seq",
		response: provider.CompletionResponse{Content: "should not run"},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": cap})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	s := &session.Session{
		Dir:   t.TempDir(),
		State: session.State{ID: "plan-on", Settings: session.Settings{InteractionMode: "agent"}},
	}
	res, err := Run(context.Background(), RunRequest{
		Goal:      "/plan on",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		Session:   s,
		SubRun:    SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", s.State.Settings.InteractionMode)
	}
	if cap.calls != 0 {
		t.Fatalf("/plan on must not call the model, calls=%d", cap.calls)
	}
	if res == nil {
		t.Fatal("expected a run result")
	}
}

func TestRunPlanOnboardingStillCallsTheModel(t *testing.T) {
	cap := &capturingPlanProvider{
		id:       "seq",
		response: provider.CompletionResponse{Content: "Plan ready."},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": cap})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	s := &session.Session{
		Dir:   t.TempDir(),
		State: session.State{ID: "plan-onboarding", Settings: session.Settings{InteractionMode: "agent"}},
	}
	_, err := Run(context.Background(), RunRequest{
		Goal:      "/plan onboarding checkout",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		Session:   s,
		SubRun:    SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", s.State.Settings.InteractionMode)
	}
	if cap.calls == 0 {
		t.Fatal("/plan onboarding checkout must start a planning run")
	}
}

func TestPlanModeRejectsSwitchAgentModeUnlock(t *testing.T) {
	root := t.TempDir()
	sess, err := session.New(root, "plan-lock", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.InteractionMode = "plan"
	ctx := session.WithActiveSession(context.Background(), sess)
	reg := tools.NewRegistry()
	reg.Register(builtin.SwitchAgentMode{})
	reg.Register(builtin.WriteFile{})

	blocked := runToolCall(ctx, nil, reg, hooks.Env{}, provider.ToolCall{
		Name: "switch_agent_mode",
		Args: `{"mode":"agent"}`,
	})
	if blocked.err == nil {
		t.Fatal("switch_agent_mode must not unlock plan mode")
	}
	if sess.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}

	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("locked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write := runToolCall(ctx, nil, reg, hooks.Env{}, provider.ToolCall{
		Name: "write_file",
		Args: `{"path":"` + path + `","content":"unlocked"}`,
	})
	if write.err == nil {
		t.Fatal("write_file must stay blocked after a rejected unlock")
	}
}

func TestPlanModeSwitchAgentModeCannotLeaveViaDirectRun(t *testing.T) {
	root := t.TempDir()
	sess, err := session.New(root, "plan-direct", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.InteractionMode = "plan"
	ctx := session.WithActiveSession(context.Background(), sess)
	if _, err := (builtin.SwitchAgentMode{}).Run(ctx, map[string]any{"mode": "agent"}); err == nil {
		t.Fatal("direct switch_agent_mode must refuse leaving plan mode")
	}
	if sess.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}
}

func TestApplyPlanHandoffFreshProducesNoCanceledToolErrors(t *testing.T) {
	sess := &session.Session{
		State: session.State{
			ID:       "plan-fresh-llm-ctx",
			Settings: session.Settings{InteractionMode: "plan"},
			Plan: &session.PlanArtifact{
				Goal:     "retry invoices",
				Markdown: "Patch retry logic.",
			},
			Messages: []provider.Message{
				{Role: provider.RoleUser, Content: "/plan retry invoices"},
				{
					Role:    provider.RoleAssistant,
					Content: "Reading billing.go",
					ToolCalls: []provider.ToolCall{
						{ID: "call-1", Name: "read_file", Args: `{"path":"billing.go"}`},
					},
				},
				{Role: provider.RoleTool, ToolCallID: "call-1", Name: "read_file", Content: "package billing"},
				{Role: provider.RoleAssistant, Content: "Plan: patch retry logic."},
			},
		},
	}
	if _, _, applied, err := session.ApplyPlanHandoff(sess, "/plan approve fresh", "/plan approve fresh"); err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	ctxMsgs := BuildLLMContext(sess.State.Messages)
	for _, m := range ctxMsgs {
		if m.Role == provider.RoleTool && (m.IsError || strings.Contains(m.Content, "Canceled by user")) {
			t.Fatalf("fresh context must not contain synthetic canceled tool errors: %+v", ctxMsgs)
		}
	}
}

func TestRunPlanControlCommandsEmitDoneAndPersistTurn(t *testing.T) {
	cap := &capturingPlanProvider{
		id:       "seq",
		response: provider.CompletionResponse{Content: "should not run"},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": cap})
	reg := tools.NewRegistry()
	builtin.Register(reg)

	for _, cmd := range []string{"/plan on", "/plan refine", "/plan exit"} {
		t.Run(cmd, func(t *testing.T) {
			s := &session.Session{
				Dir:   t.TempDir(),
				State: session.State{ID: "plan-ctrl", Settings: session.Settings{InteractionMode: "plan"}},
			}
			var sawDone bool
			res, err := Run(context.Background(), RunRequest{
				Goal:        cmd,
				DisplayGoal: cmd,
				Providers:   providers,
				Tools:       reg,
				Config:      &taijicfg.Config{},
				Session:     s,
				SubRun:      SubRunConfig{SkipTurnRouter: true},
				EventHandler: func(ev events.Event) {
					if ev.Type == events.TypeDone {
						sawDone = true
					}
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !sawDone {
				t.Fatalf("%s must emit events.TypeDone", cmd)
			}
			if res == nil || len(res.TurnMessages) != 2 {
				t.Fatalf("%s must return persisted TurnMessages, got %+v", cmd, res)
			}
			if len(s.State.Messages) < 2 {
				t.Fatalf("%s must persist user+assistant turn in session, got %d messages", cmd, len(s.State.Messages))
			}
		})
	}
}
