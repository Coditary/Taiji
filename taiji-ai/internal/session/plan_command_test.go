package session

import (
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/provider"
)

func TestParsePlanCommandExtractsTask(t *testing.T) {
	task, ok := ParsePlanCommand("/plan add oauth login")
	if !ok {
		t.Fatal("expected /plan with a task to parse")
	}
	if task != "add oauth login" {
		t.Fatalf("task=%q", task)
	}
}

func TestParsePlanCommandAllowsBarePlanAndTab(t *testing.T) {
	task, ok := ParsePlanCommand("/plan")
	if !ok {
		t.Fatal("expected bare /plan to parse")
	}
	if task != "" {
		t.Fatalf("bare /plan task=%q", task)
	}

	task, ok = ParsePlanCommand("/plan\trefactor billing")
	if !ok {
		t.Fatal("expected tab-separated /plan to parse")
	}
	if task != "refactor billing" {
		t.Fatalf("task=%q", task)
	}
}

func TestParsePlanCommandRejectsLookalikes(t *testing.T) {
	if _, ok := ParsePlanCommand("/planner add oauth"); ok {
		t.Fatal("/planner must not parse as /plan")
	}
	if _, ok := ParsePlanCommand("plan add oauth"); ok {
		t.Fatal("missing slash must not parse as /plan")
	}
	if _, ok := ParsePlanCommand("/planning"); ok {
		t.Fatal("/planning must not parse as /plan")
	}
}

func TestApplyPlanCommandRewritesTaskAndSetsPlanMode(t *testing.T) {
	dir := t.TempDir()
	sess := &Session{Dir: dir, State: State{ID: "plan-apply", Settings: Settings{InteractionMode: "agent"}}}
	goal, display, empty, applied := ApplyPlanCommand(sess, "/plan add oauth login", "/plan add oauth login")
	if !applied || empty {
		t.Fatalf("applied=%v empty=%v", applied, empty)
	}
	if sess.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}
	if display != "/plan add oauth login" {
		t.Fatalf("display=%q", display)
	}
	if !strings.Contains(goal, "add oauth login") || !strings.Contains(strings.ToLower(goal), "explore") {
		t.Fatalf("goal=%q", goal)
	}
}

func TestApplyPlanCommandKeepsADifferentTaskAndDisplayGoal(t *testing.T) {
	sess := &Session{State: State{Settings: Settings{InteractionMode: "agent"}}}
	goal, display, empty, applied := ApplyPlanCommand(sess, "ignored", "/plan retry failed invoices")
	if !applied || empty {
		t.Fatalf("applied=%v empty=%v", applied, empty)
	}
	if display != "/plan retry failed invoices" {
		t.Fatalf("display=%q", display)
	}
	if !strings.Contains(goal, "retry failed invoices") {
		t.Fatalf("goal=%q", goal)
	}
	if sess.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}
}

func TestApplyPlanCommandReportsEmptyTaskAndIgnoresOtherGoals(t *testing.T) {
	sess := &Session{State: State{Settings: Settings{InteractionMode: "agent"}}}
	_, _, empty, applied := ApplyPlanCommand(sess, "/plan", "")
	if !applied || !empty {
		t.Fatalf("bare /plan: applied=%v empty=%v", applied, empty)
	}
	if sess.State.Settings.InteractionMode != "agent" {
		t.Fatalf("bare /plan must not switch mode, got %q", sess.State.Settings.InteractionMode)
	}

	goal, display, empty, applied := ApplyPlanCommand(sess, "add oauth login", "add oauth login")
	if applied || empty {
		t.Fatalf("plain goal: applied=%v empty=%v", applied, empty)
	}
	if goal != "add oauth login" || display != "add oauth login" {
		t.Fatalf("goal=%q display=%q", goal, display)
	}
}

func TestParsePlanCommandReadsPlanLineAfterComposerPrefix(t *testing.T) {
	task, ok := ParsePlanCommand("[Mode: Plan]\nPlan-only: outline steps.\n/plan add oauth login")
	if !ok {
		t.Fatal("expected /plan after composer prefix")
	}
	if task != "add oauth login" {
		t.Fatalf("task=%q", task)
	}
}

func TestParsePlanHandoffApproveAndFresh(t *testing.T) {
	h, ok := ParsePlanHandoff("/plan approve")
	if !ok || h.Action != PlanHandoffApprove || h.Fresh {
		t.Fatalf("approve: ok=%v handoff=%+v", ok, h)
	}
	h, ok = ParsePlanHandoff("/plan approve fresh")
	if !ok || h.Action != PlanHandoffApprove || !h.Fresh {
		t.Fatalf("approve fresh: ok=%v handoff=%+v", ok, h)
	}
	h, ok = ParsePlanHandoff("/plan execute fresh")
	if !ok || h.Action != PlanHandoffApprove || !h.Fresh {
		t.Fatalf("execute fresh: ok=%v handoff=%+v", ok, h)
	}
}

func TestParsePlanHandoffExitRefineAndRejectsTasks(t *testing.T) {
	h, ok := ParsePlanHandoff("/plan exit")
	if !ok || h.Action != PlanHandoffExit {
		t.Fatalf("exit: ok=%v handoff=%+v", ok, h)
	}
	h, ok = ParsePlanHandoff("/plan cancel")
	if !ok || h.Action != PlanHandoffExit {
		t.Fatalf("cancel: ok=%v handoff=%+v", ok, h)
	}
	h, ok = ParsePlanHandoff("/plan refine")
	if !ok || h.Action != PlanHandoffRefine {
		t.Fatalf("refine: ok=%v handoff=%+v", ok, h)
	}
	if _, ok := ParsePlanHandoff("/plan add oauth login"); ok {
		t.Fatal("a planning task must not parse as a handoff")
	}
	if _, ok := ParsePlanHandoff("/plan approve oauth"); ok {
		t.Fatal("approve with extra task text must stay a planning task")
	}
}

func TestParsePlanCommandDoesNotTreatHandoffAsTask(t *testing.T) {
	if _, ok := ParsePlanCommand("/plan approve"); ok {
		t.Fatal("/plan approve must not start a new planning task")
	}
	if _, ok := ParsePlanCommand("/plan exit"); ok {
		t.Fatal("/plan exit must not start a new planning task")
	}
	task, ok := ParsePlanCommand("/plan approve oauth login")
	if !ok || task != "approve oauth login" {
		t.Fatalf("task with approve prefix: ok=%v task=%q", ok, task)
	}
}

func TestApplyPlanHandoffApproveSwitchesToAgentAndKeepsPlan(t *testing.T) {
	dir := t.TempDir()
	sess := &Session{
		Dir: dir,
		State: State{
			ID:       "plan-handoff",
			Settings: Settings{InteractionMode: "plan"},
			Plan: &PlanArtifact{
				Goal:        "add oauth login",
				TargetFiles: []string{"auth.go"},
				Steps:       []string{"inspect auth", "add oauth"},
				Risks:       []string{"session fixation"},
				Markdown:    "1. inspect auth\n2. add oauth",
			},
		},
	}
	goal, display, applied, err := ApplyPlanHandoff(sess, "/plan approve", "/plan approve")
	if err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	if sess.State.Settings.InteractionMode != "agent" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}
	if display != "/plan approve" {
		t.Fatalf("display=%q", display)
	}
	if !strings.Contains(goal, "add oauth login") || !strings.Contains(goal, "inspect auth") {
		t.Fatalf("execution goal missing plan: %q", goal)
	}
}

func TestApplyPlanHandoffFreshHidesToolOutputs(t *testing.T) {
	sess := &Session{
		State: State{
			ID:       "plan-fresh",
			Settings: Settings{InteractionMode: "plan"},
			Plan: &PlanArtifact{
				Goal:            "retry invoices",
				Steps:           []string{"read billing"},
				Markdown:        "Read billing, then patch retry.",
				DecisionProfile: "careful",
			},
			Messages: []provider.Message{
				{Role: provider.RoleUser, Content: "/plan retry invoices"},
				{Role: provider.RoleAssistant, Content: "looking"},
				{Role: provider.RoleTool, Content: "grep dump of billing.go"},
				{Role: provider.RoleAssistant, Content: "Plan: read billing"},
			},
		},
	}
	goal, _, applied, err := ApplyPlanHandoff(sess, "/plan approve fresh", "/plan approve fresh")
	if err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	if sess.State.Settings.InteractionMode != "agent" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}
	hiddenTools := 0
	for _, m := range sess.State.Messages {
		if m.Role == provider.RoleTool && m.HiddenFromLLM {
			hiddenTools++
		}
	}
	if hiddenTools != 1 {
		t.Fatalf("fresh handoff must hide discovery tool output, hidden=%d messages=%+v", hiddenTools, sess.State.Messages)
	}
	if !strings.Contains(goal, "Read billing") || !strings.Contains(strings.ToLower(goal), "careful") {
		t.Fatalf("fresh goal=%q", goal)
	}
}

func TestApplyPlanHandoffExitLeavesAgentModeWithoutExecutionGoal(t *testing.T) {
	sess := &Session{State: State{Settings: Settings{InteractionMode: "plan"}}}
	goal, display, applied, err := ApplyPlanHandoff(sess, "/plan exit", "/plan exit")
	if err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	if sess.State.Settings.InteractionMode != "agent" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}
	if display != "/plan exit" {
		t.Fatalf("display=%q", display)
	}
	if strings.Contains(strings.ToLower(goal), "implement the approved plan") {
		t.Fatalf("exit must not start execution: %q", goal)
	}
}

func TestApplyPlanHandoffRefineStaysInPlanMode(t *testing.T) {
	sess := &Session{State: State{Settings: Settings{InteractionMode: "plan"}}}
	_, _, applied, err := ApplyPlanHandoff(sess, "/plan refine", "/plan refine")
	if err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	if sess.State.Settings.InteractionMode != "plan" {
		t.Fatalf("refine must stay in plan mode, got %q", sess.State.Settings.InteractionMode)
	}
}

func TestParsePlanEnterAcceptsOnAndRejectsTasks(t *testing.T) {
	if !ParsePlanEnter("/plan on") {
		t.Fatal("expected /plan on to enter plan mode")
	}
	if !ParsePlanEnter("/PLAN ON") {
		t.Fatal("expected case-insensitive /plan on")
	}
	if ParsePlanEnter("/plan") {
		t.Fatal("bare /plan must not count as /plan on")
	}
	if ParsePlanEnter("/plan onboarding checkout") {
		t.Fatal("/plan onboarding must stay a planning task")
	}
	if ParsePlanEnter("/plan exit") {
		t.Fatal("/plan exit must not count as /plan on")
	}
}

func TestParsePlanCommandDoesNotTreatOnAsATask(t *testing.T) {
	if _, ok := ParsePlanCommand("/plan on"); ok {
		t.Fatal("/plan on must not start a planning task")
	}
	task, ok := ParsePlanCommand("/plan onboarding checkout")
	if !ok || task != "onboarding checkout" {
		t.Fatalf("onboarding task=%q ok=%v", task, ok)
	}
}

func TestApplyPlanEnterSwitchesSessionWithoutAPlanningGoal(t *testing.T) {
	sess := &Session{Dir: t.TempDir(), State: State{ID: "plan-enter", Settings: Settings{InteractionMode: "agent"}}}
	goal, display, applied := ApplyPlanEnter(sess, "/plan on", "/plan on")
	if !applied {
		t.Fatal("expected /plan on to apply")
	}
	if sess.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", sess.State.Settings.InteractionMode)
	}
	if display != "/plan on" {
		t.Fatalf("display=%q", display)
	}
	if strings.Contains(strings.ToLower(goal), "explore the codebase") {
		t.Fatalf("enter must not rewrite a planning task: %q", goal)
	}

	other := &Session{State: State{ID: "stay-agent", Settings: Settings{InteractionMode: "agent"}}}
	if _, _, applied := ApplyPlanEnter(other, "add oauth login", "add oauth login"); applied {
		t.Fatal("plain goals must not enter plan mode")
	}
	if other.State.Settings.InteractionMode != "agent" {
		t.Fatalf("plain goal mutated mode=%q", other.State.Settings.InteractionMode)
	}
}

func TestApplyPlanHandoffIsSessionScoped(t *testing.T) {
	planSess := &Session{State: State{ID: "a", Settings: Settings{InteractionMode: "plan"}}}
	other := &Session{State: State{ID: "b", Settings: Settings{InteractionMode: "agent"}}}
	if _, _, applied, err := ApplyPlanHandoff(planSess, "/plan exit", "/plan exit"); err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	if other.State.Settings.InteractionMode != "agent" {
		t.Fatalf("other session mutated: %q", other.State.Settings.InteractionMode)
	}
	if planSess.State.Settings.InteractionMode != "agent" {
		t.Fatalf("plan session mode=%q", planSess.State.Settings.InteractionMode)
	}
}

func TestApplyPlanHandoffClearsActivePlanOnApproveAndExit(t *testing.T) {
	approveSess := &Session{
		Dir: t.TempDir(),
		State: State{
			ID:       "plan-clear-approve",
			Settings: Settings{InteractionMode: "plan"},
			Plan: &PlanArtifact{
				Goal:     "ship oauth",
				Markdown: "1. inspect\n2. implement",
			},
		},
	}
	goal, _, applied, err := ApplyPlanHandoff(approveSess, "/plan approve", "/plan approve")
	if err != nil || !applied {
		t.Fatalf("approve applied=%v err=%v", applied, err)
	}
	if !strings.Contains(goal, "ship oauth") {
		t.Fatalf("approve must still embed plan in execution goal: %q", goal)
	}
	if approveSess.State.Plan != nil {
		t.Fatalf("approve must clear State.Plan so re-entering plan mode is not stale, got %+v", approveSess.State.Plan)
	}

	exitSess := &Session{
		Dir: t.TempDir(),
		State: State{
			ID:       "plan-clear-exit",
			Settings: Settings{InteractionMode: "plan"},
			Plan: &PlanArtifact{
				Goal:     "old plan",
				Markdown: "stale",
			},
		},
	}
	if _, _, applied, err := ApplyPlanHandoff(exitSess, "/plan exit", "/plan exit"); err != nil || !applied {
		t.Fatalf("exit applied=%v err=%v", applied, err)
	}
	if exitSess.State.Plan != nil {
		t.Fatalf("exit must clear State.Plan so re-entering plan mode is not stale, got %+v", exitSess.State.Plan)
	}
}

func TestApplyPlanHandoffFreshHidesToolCallsWithoutOrphans(t *testing.T) {
	sess := &Session{
		State: State{
			ID:       "plan-fresh-calls",
			Settings: Settings{InteractionMode: "plan"},
			Plan: &PlanArtifact{
				Goal:     "retry invoices",
				Markdown: "Patch retry logic.",
			},
			Messages: []provider.Message{
				{Role: provider.RoleUser, Content: "/plan retry invoices"},
				{
					Role:    provider.RoleAssistant,
					Content: "Checking billing.go",
					ToolCalls: []provider.ToolCall{
						{ID: "call-1", Name: "read_file", Args: `{"path":"billing.go"}`},
					},
				},
				{Role: provider.RoleTool, ToolCallID: "call-1", Name: "read_file", Content: "package billing"},
				{Role: provider.RoleAssistant, Content: "Plan: patch retry logic."},
			},
		},
	}
	if _, _, applied, err := ApplyPlanHandoff(sess, "/plan approve fresh", "/plan approve fresh"); err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	if !sess.State.Messages[1].HiddenFromLLM {
		t.Fatal("fresh handoff must hide assistant messages that carry discovery tool_calls")
	}
	if !sess.State.Messages[2].HiddenFromLLM {
		t.Fatal("fresh handoff must hide tool result messages")
	}
	if sess.State.Messages[3].HiddenFromLLM {
		t.Fatal("fresh handoff should keep plain-text assistant summary visible")
	}
}

func TestParsePlanEnterAndHandoffRejectMultilineExtraContent(t *testing.T) {
	if ParsePlanEnter("/plan on\nadd oauth login") {
		t.Fatal("multiline message with task text must not be swallowed as /plan on")
	}
	if _, ok := ParsePlanHandoff("/plan exit\nadd oauth login"); ok {
		t.Fatal("multiline message with task text must not match /plan exit")
	}
	if !ParsePlanEnter("[Mode: Plan]\n/plan on") {
		t.Fatal("expected /plan on with composer prefix to still parse")
	}
	if h, ok := ParsePlanHandoff("/plan exit\n\nContext: Plan"); !ok || h.Action != PlanHandoffExit {
		t.Fatalf("expected /plan exit with chip context to still parse, got ok=%v handoff=%+v", ok, h)
	}
}
