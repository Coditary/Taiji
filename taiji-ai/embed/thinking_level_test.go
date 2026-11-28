package main

import "testing"

func TestRuntimeHandleStoresThinkingLevel(t *testing.T) {
	h := &runtimeHandle{}
	h.setThinkingLevel(" medium ")
	if got := h.thinkingLevel(); got != "medium" {
		t.Fatalf("level=%q", got)
	}
	h.setThinkingLevel("off")
	if got := h.thinkingLevel(); got != "off" {
		t.Fatalf("off=%q", got)
	}
	h.setThinkingLevel("")
	if got := h.thinkingLevel(); got != "" {
		t.Fatalf("cleared=%q", got)
	}
}
