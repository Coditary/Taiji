package provider

import "testing"

func TestWujiRequestBodyIncludesThinkLevel(t *testing.T) {
	p := &wujiProvider{model: "m", temperature: 0.7}
	medium := p.textRequestBody(CompletionRequest{
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Think:    "medium",
	})
	if medium["think"] != "medium" {
		t.Fatalf("think=%v", medium["think"])
	}
	off := p.textRequestBody(CompletionRequest{Think: " off "})
	if off["think"] != "off" {
		t.Fatalf("off think=%v", off["think"])
	}
	unset := p.textRequestBody(CompletionRequest{Think: "  "})
	if _, ok := unset["think"]; ok {
		t.Fatalf("blank think should be omitted, body=%v", unset)
	}
}
