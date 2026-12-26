package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/artifacts"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestToolSearchMatchesGermanArtifactTerms(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)
	artSvc := artifacts.NewService(dir)
	builtin.EnableArtifactTools(reg, artSvc)

	_, deferred := applyDeferredToolSurfaceWithRegistry(toProviderTools(reg.Definitions()), reg, false)

	for _, q := range []string{"Artifakt", "artifakt", "Dokument", "Bericht"} {
		res, err := runToolSearch(context.Background(), reg, deferred, `{"query":"`+q+`"}`)
		if err != nil {
			t.Fatalf("query %q returned error: %v", q, err)
		}
		if !strings.Contains(res.Text, "artifact_create") {
			t.Fatalf("query %q did not match artifact_create; got:\n%s", q, res.Text)
		}
		if !strings.Contains(res.Text, "NOT executed yet") {
			t.Fatalf("query %q must state tool is NOT executed yet; got:\n%s", q, res.Text)
		}
		unlocked, _ := res.Data["unlocked_tools"].([]string)
		if !containsString(unlocked, "artifact_create") {
			t.Fatalf("query %q should unlock artifact_create, got unlocked=%v", q, unlocked)
		}
	}
}

func TestToolSearchRejectsDoubleWrappedArgsJSONAndUnlocksTarget(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)
	artSvc := artifacts.NewService(dir)
	builtin.EnableArtifactTools(reg, artSvc)

	_, deferred := applyDeferredToolSurfaceWithRegistry(toProviderTools(reg.Definitions()), reg, false)

	// Exact double-wrapped payload emitted by gemma4_26b-128k in live testing.
	doubleWrapped := `{"args_json":"{\"name\":\"artifact_create\",\"args_json\":\"{\\\"content\\\":\\\"# Nebel\\\\nText\\\",\\\"description\\\":\\\"Geschichte\\\",\\\"type\\\":\\\"text/markdown\\\"}\"}"}`
	res, err := runToolSearch(context.Background(), reg, deferred, doubleWrapped)
	if err == nil {
		t.Fatalf("expected error for double-wrapped args_json without top-level name, got nil (text=%q)", res.Text)
	}
	if strings.Contains(res.Text, "- ask_user:") {
		t.Fatalf("double-wrapped args_json must NOT silently dump the 20-tool catalog; got:\n%s", res.Text)
	}
	if !strings.Contains(err.Error(), "NOT executed") && !strings.Contains(res.Text, "NOT executed") {
		t.Fatalf("error/text must state nothing was executed; err=%v text=%q", err, res.Text)
	}
	unlocked, _ := res.Data["unlocked_tools"].([]string)
	if !containsString(unlocked, "artifact_create") {
		t.Fatalf("expected artifact_create unlocked for self-recovery, got unlocked=%v data=%+v", unlocked, res.Data)
	}
}

func TestToolSearchRespectsDeniedToolWhenInspectingOrUnlocking(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "local-mock", "deny-test")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.BuiltinToolsDeny = []string{"artifact_create"}

	reg := tools.NewRegistry()
	builtin.Register(reg)
	artSvc := artifacts.NewService(dir)
	builtin.EnableArtifactTools(reg, artSvc)

	_, deferred := applyDeferredToolSurfaceWithRegistry(toProviderTools(reg.Definitions()), reg, false)
	ctx := session.WithRunContext(context.Background(), sess.AgentRuntimeForRun(&taijicfg.Config{Root: dir}))

	res, err := runToolSearch(ctx, reg, deferred, `{"name":"artifact_create"}`)
	if err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected disabled error inspecting denied tool, got res=%+v err=%v", res, err)
	}
	if unlocked, _ := res.Data["unlocked_tools"].([]string); len(unlocked) > 0 {
		t.Fatalf("denied tool must not be unlocked, got %v", unlocked)
	}
}

func TestToolSearchUnlocksArtifactCreateSameTurnAndPersistsAcrossTurns(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "local-mock", "artifact-flow")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clearSessionUnlockedTools(sess.State.ID) })

	reg := tools.NewRegistry()
	builtin.Register(reg)
	artSvc := artifacts.NewService(dir)
	builtin.EnableArtifactTools(reg, artSvc)

	rec1 := &kvRecordingProvider{
		id: "local-mock",
		responses: []provider.CompletionResponse{
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-search-1",
					Name: toolSearchName,
					Args: `{"query":"Artifakt"}`,
				}},
			},
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-create-1",
					Name: "artifact_create",
					Args: `{"kind":"document","title":"Nebel","content":"# Die Begegnung\nKurzgeschichte."}`,
				}},
			},
			{Content: "Artefakt wurde erstellt."},
		},
	}
	providers1 := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": rec1})
	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 6, ModelProfile: string(taijicfg.ModelProfileLocal16GB)},
	}

	res1, err := Run(context.Background(), RunRequest{
		Goal:      "Erstelle ein Artifakt",
		Session:   sess,
		Providers: providers1,
		Tools:     reg,
		Artifacts: artSvc,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Turn 1 Run failed: %v", err)
	}
	if len(rec1.requests) < 3 {
		t.Fatalf("expected 3 provider requests in Turn 1, got %d", len(rec1.requests))
	}
	if hasToolNamed(rec1.requests[0].Tools, "artifact_create") {
		t.Fatalf("Turn 1 step 1 should stay lean without artifact_create, got %v", toolNamesOf(rec1.requests[0].Tools))
	}
	if !hasToolNamed(rec1.requests[1].Tools, "artifact_create") {
		t.Fatalf("Turn 1 step 2 must include unlocked artifact_create schema, got %v", toolNamesOf(rec1.requests[1].Tools))
	}

	items := artSvc.List(artifacts.KindDocument)
	if len(items) != 1 || items[0].Title != "Nebel" {
		t.Fatalf("expected 1 persisted document artifact titled Nebel, got %+v (msgs=%+v)", items, res1.Messages)
	}

	// Verify Turn 2 in the same session still exposes artifact_create directly.
	rec2 := &kvRecordingProvider{
		id:        "local-mock",
		responses: []provider.CompletionResponse{{Content: "Bereit."}},
	}
	providers2 := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": rec2})
	_, err = Run(context.Background(), RunRequest{
		Goal:      "Und noch eine Frage",
		Session:   sess,
		Providers: providers2,
		Tools:     reg,
		Artifacts: artSvc,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Turn 2 Run failed: %v", err)
	}
	if !hasToolNamed(rec2.requests[0].Tools, "artifact_create") {
		t.Fatalf("Turn 2 step 1 must keep artifact_create unlocked for the session, got %v", toolNamesOf(rec2.requests[0].Tools))
	}
}

func TestToolSearchDoubleWrappedArgsJSONSelfRecoversInAgentLoop(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "local-mock", "double-wrap")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clearSessionUnlockedTools(sess.State.ID) })

	reg := tools.NewRegistry()
	builtin.Register(reg)
	artSvc := artifacts.NewService(dir)
	builtin.EnableArtifactTools(reg, artSvc)

	rec := &kvRecordingProvider{
		id: "local-mock",
		responses: []provider.CompletionResponse{
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-wrap",
					Name: toolSearchName,
					Args: `{"args_json":"{\"name\":\"artifact_create\",\"args_json\":\"{\\\"content\\\":\\\"# Text\\\",\\\"description\\\":\\\"Geschichte\\\",\\\"type\\\":\\\"text/markdown\\\"}\"}"}`,
				}},
			},
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-create",
					Name: "artifact_create",
					Args: `{"kind":"document","title":"Fuchs","content":"# Fuchs\nHallo."}`,
				}},
			},
			{Content: "Erstellt."},
		},
	}
	providers := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": rec})
	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 6, ModelProfile: string(taijicfg.ModelProfileLocal16GB)},
	}
	res, err := Run(context.Background(), RunRequest{
		Goal:      "Erstelle ein Dokument-Artefakt",
		Session:   sess,
		Providers: providers,
		Tools:     reg,
		Artifacts: artSvc,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	sawErr := false
	for _, m := range res.Messages {
		if m.Role == provider.RoleTool && m.ToolCallID == "tc-wrap" && m.IsError {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatalf("expected double-wrapped tool_search call to produce IsError=true, messages=%+v", res.Messages)
	}
	if !hasToolNamed(rec.requests[1].Tools, "artifact_create") {
		t.Fatalf("step 2 must expose unlocked artifact_create schema after double-wrap error, got %v", toolNamesOf(rec.requests[1].Tools))
	}
	if items := artSvc.List(artifacts.KindDocument); len(items) != 1 || items[0].Title != "Fuchs" {
		t.Fatalf("expected 1 persisted artifact titled Fuchs, got %+v", items)
	}
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
