package tools

import (
	"strings"
	"testing"
)

func TestValidateToolArgsDetectsMalformedAndMissingFields(t *testing.T) {
	def := Definition{
		Name: "edit_file",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":     map[string]any{"type": "string"},
				"old_text": map[string]any{"type": "string"},
				"new_text": map[string]any{"type": "string"},
				"limit":    map[string]any{"type": "integer"},
			},
			"required": []string{"path", "old_text", "new_text"},
		},
	}

	if _, verr := ValidateToolArgs(def, `{bad json`); verr == nil || verr.Kind != "malformed_json" {
		t.Fatalf("expected malformed_json error, got %+v", verr)
	}
	if _, verr := ValidateToolArgs(def, `{"path":"a.go"}`); verr == nil || verr.Kind != "missing_required" || !strings.Contains(verr.Error(), "old_text") {
		t.Fatalf("expected missing_required for old_text, got %+v", verr)
	}
	if _, verr := ValidateToolArgs(def, `{"path":"a.go","old_text":"a","new_text":"b","limit":"ten"}`); verr == nil || verr.Kind != "invalid_type" || !strings.Contains(verr.Error(), "limit") {
		t.Fatalf("expected invalid_type for limit, got %+v", verr)
	}
	parsed, verr := ValidateToolArgs(def, `{"path":"a.go","old_text":"a","new_text":"b","limit":5}`)
	if verr != nil {
		t.Fatalf("unexpected validation error: %v", verr)
	}
	if parsed["path"] != "a.go" {
		t.Fatalf("parsed=%+v", parsed)
	}
}

func TestValidateToolArgsRepairsFencedJSON(t *testing.T) {
	def := Definition{
		Name: "read_file",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
			"required": []string{"path"},
		},
	}
	parsed, verr := ValidateToolArgs(def, "```json\n{\"path\": \"main.go\",}\n```")
	if verr != nil {
		t.Fatalf("expected light repair to succeed, got %v", verr)
	}
	if parsed["path"] != "main.go" {
		t.Fatalf("parsed=%+v", parsed)
	}
}
