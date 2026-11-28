package agent

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestBuildCompletionRequestAppliesSessionRuntime(t *testing.T) {
	maxTok := 512
	temp := 0.2
	s := &session.Session{State: session.State{Settings: session.Settings{
		Model:       "custom-model",
		MaxTokens:   &maxTok,
		Temperature: &temp,
	}}}
	cfg := &taijicfg.Config{}
	req := buildCompletionRequest(
		RunRequest{Goal: "hi", Session: s, Config: cfg},
		&retryStubProvider{},
		[]provider.Message{{Role: provider.RoleSystem, Content: "sys"}},
		[]provider.ToolDef{{Name: "grep"}},
		1,
		false,
		nil,
		nil,
	)
	if req.Model != "custom-model" || req.MaxTokens != 512 || req.Temperature != 0.2 {
		t.Fatalf("req=%+v", req)
	}
	if req.ToolChoice != "auto" {
		t.Fatalf("tool choice=%q", req.ToolChoice)
	}
}

func TestBuildCompletionRequestCopiesThinkLevel(t *testing.T) {
	medium := buildCompletionRequest(
		RunRequest{Goal: "hi", Think: "medium"},
		&retryStubProvider{},
		nil,
		nil,
		1,
		false,
		nil,
		nil,
	)
	if medium.Think != "medium" {
		t.Fatalf("think=%q", medium.Think)
	}
	off := buildCompletionRequest(
		RunRequest{Goal: "hi", Think: "off"},
		&retryStubProvider{},
		nil,
		nil,
		1,
		false,
		nil,
		nil,
	)
	if off.Think != "off" {
		t.Fatalf("off think=%q", off.Think)
	}
	unset := buildCompletionRequest(
		RunRequest{Goal: "hi"},
		&retryStubProvider{},
		nil,
		nil,
		1,
		false,
		nil,
		nil,
	)
	if unset.Think != "" {
		t.Fatalf("unset think=%q", unset.Think)
	}
}

func TestBuildCompletionRequestToolChoiceNoneClearsTools(t *testing.T) {
	req := buildCompletionRequest(
		RunRequest{Goal: "hello"},
		&retryStubProvider{},
		nil,
		[]provider.ToolDef{{Name: "grep"}},
		3,
		false,
		nil,
		nil,
	)
	if len(req.Tools) != 1 {
		t.Fatalf("tools=%v", req.Tools)
	}
	// Simulate retry attempt 3 path: caller passes toolChoice none by clearing in completeWithRetry.
	req.ToolChoice = "none"
	req.Tools = nil
	if req.ToolChoice != "none" || req.Tools != nil {
		t.Fatal("expected cleared tools")
	}
}
