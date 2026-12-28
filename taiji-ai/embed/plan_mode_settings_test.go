package main

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

func TestBuildSettingsPayloadExposesPlanInteractionMode(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{Root: root, DefaultProvider: "dummy"}
	sess, err := session.New(root, "plan-settings", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.InteractionMode = "plan"
	sess.State.Plan = &session.PlanArtifact{Goal: "add oauth login", Markdown: "inspect auth"}
	h := &runtimeHandle{cfg: cfg, session: sess, workDir: root}

	got := buildSettingsPayload(h, "chat")
	if got.InteractionMode != "plan" {
		t.Fatalf("interaction_mode=%q", got.InteractionMode)
	}
	if !got.PlanReady {
		t.Fatal("plan_ready should be true when a plan artifact exists")
	}

	sess.State.Settings.InteractionMode = "agent"
	agent := buildSettingsPayload(h, "chat")
	if agent.InteractionMode != "agent" {
		t.Fatalf("agent interaction_mode=%q", agent.InteractionMode)
	}
}

func TestBuildSettingsPayloadKeepsPlanModeSessionScoped(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{Root: root, DefaultProvider: "dummy"}
	planSess, err := session.New(root, "plan-a", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	other, err := session.New(root, "plan-b", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	planSess.State.Settings.InteractionMode = "plan"
	other.State.Settings.InteractionMode = "agent"

	planPayload := buildSettingsPayload(&runtimeHandle{cfg: cfg, session: planSess, workDir: root}, "chat")
	otherPayload := buildSettingsPayload(&runtimeHandle{cfg: cfg, session: other, workDir: root}, "chat")
	if planPayload.InteractionMode != "plan" {
		t.Fatalf("plan session mode=%q", planPayload.InteractionMode)
	}
	if otherPayload.InteractionMode != "agent" {
		t.Fatalf("other session mode=%q", otherPayload.InteractionMode)
	}
	if otherPayload.PlanReady {
		t.Fatal("other session must not inherit plan_ready")
	}
}
