package web

import (
	"testing"

	"github.com/coditary/taiji/internal/session"
)

func TestContextPanelSnapshotExposesPlanModeAndReadyPlan(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.InteractionMode = "plan"
	sess.State.Plan = &session.PlanArtifact{
		Goal:     "retry invoices",
		Markdown: "read billing, then patch retry",
	}
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	snap := BuildContextPanelSnapshot(srv.rt, root, sess)
	if snap.InteractionMode != "plan" {
		t.Fatalf("interaction_mode=%q", snap.InteractionMode)
	}
	if !snap.PlanReady {
		t.Fatal("plan_ready should be true after write_plan")
	}
}

func TestContextPanelSnapshotPlanModeIsSessionScoped(t *testing.T) {
	srv, root := newTestServer(t)
	planSess, err := session.New(root, "ctx-plan", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := session.New(root, "ctx-agent", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	planSess.State.Settings.InteractionMode = "plan"
	other.State.Settings.InteractionMode = "agent"

	planSnap := BuildContextPanelSnapshot(srv.rt, root, planSess)
	otherSnap := BuildContextPanelSnapshot(srv.rt, root, other)
	if planSnap.InteractionMode != "plan" {
		t.Fatalf("plan snapshot mode=%q", planSnap.InteractionMode)
	}
	if otherSnap.InteractionMode != "agent" {
		t.Fatalf("other snapshot mode=%q", otherSnap.InteractionMode)
	}
	if otherSnap.PlanReady {
		t.Fatal("agent session must not report plan_ready")
	}
}

func TestChatOnlyContextPanelSnapshotExposesPlanModeAndReadyPlan(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "ctx-chat-only-plan", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.InteractionMode = "plan"
	sess.State.Plan = &session.PlanArtifact{
		Goal:     "outline migration",
		Markdown: "steps",
	}

	snap := BuildChatOnlyContextPanelSnapshot(srv.rt, sess)
	if snap.InteractionMode != "plan" {
		t.Fatalf("chat-only interaction_mode=%q", snap.InteractionMode)
	}
	if !snap.PlanReady {
		t.Fatal("chat-only plan_ready should be true when a plan artifact exists")
	}
}
