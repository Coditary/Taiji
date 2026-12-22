package provider

import "testing"

func TestApplyOpenAIStrictToolFlagsOnlyMarksAllRequiredObjectSchemas(t *testing.T) {
	oaiTools := []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name": "write_file",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":    map[string]any{"type": "string"},
						"content": map[string]any{"type": "string"},
					},
					"required": []string{"path", "content"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name": "read_file",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":       map[string]any{"type": "string"},
						"start_line": map[string]any{"type": "integer"},
					},
					"required": []string{"path"},
				},
			},
		},
	}
	defs := []ToolDef{
		{Name: "write_file", Strict: true},
		{Name: "read_file", Strict: true},
	}
	applyOpenAIStrictToolFlags(oaiTools, defs)

	fnWrite := oaiTools[0]["function"].(map[string]any)
	if fnWrite["strict"] != true {
		t.Fatalf("write_file (all required) should be strict=true, got %+v", fnWrite)
	}
	paramsWrite := fnWrite["parameters"].(map[string]any)
	if paramsWrite["additionalProperties"] != false {
		t.Fatalf("strict schema must set additionalProperties=false, got %+v", paramsWrite)
	}
	fnRead := oaiTools[1]["function"].(map[string]any)
	if fnRead["strict"] != true {
		t.Fatalf("read_file (optional start_line transformed to nullable) should be strict=true, got %+v", fnRead)
	}
	paramsRead := fnRead["parameters"].(map[string]any)
	if paramsRead["additionalProperties"] != false {
		t.Fatalf("strict read_file must set additionalProperties=false, got %+v", paramsRead)
	}
	startProp := paramsRead["properties"].(map[string]any)["start_line"].(map[string]any)
	types, ok := startProp["type"].([]string)
	if !ok || len(types) != 2 || types[0] != "integer" || types[1] != "null" {
		t.Fatalf("optional start_line should become [integer null], got %#v", startProp["type"])
	}
	reqList := paramsRead["required"].([]string)
	if len(reqList) != 2 {
		t.Fatalf("strict read_file must list all properties in required, got %v", reqList)
	}
}

func TestApplyAnthropicToolErrorFlags(t *testing.T) {
	anthropicMsgs := []map[string]any{
		{
			"role": "user",
			"content": []map[string]any{
				{"type": "tool_result", "tool_use_id": "ok1", "content": "fine"},
				{"type": "tool_result", "tool_use_id": "err1", "content": "boom"},
			},
		},
	}
	src := []Message{
		{Role: RoleTool, ToolCallID: "ok1", Content: "fine", IsError: false},
		{Role: RoleTool, ToolCallID: "err1", Content: "boom", IsError: true},
	}
	applyAnthropicToolErrorFlags(anthropicMsgs, src)
	blocks := anthropicMsgs[0]["content"].([]map[string]any)
	if blocks[0]["is_error"] == true {
		t.Fatal("ok1 must not be marked is_error")
	}
	if blocks[1]["is_error"] != true {
		t.Fatal("err1 should be marked is_error=true")
	}
}
