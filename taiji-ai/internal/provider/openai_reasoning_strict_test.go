package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestIsOpenAICloudEndpoint(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"", true},
		{"https://api.openai.com/v1", true},
		{"https://api.openai.com", true},
		{"http://127.0.0.1:11434/v1", false},
		{"http://localhost:11434/v1", false},
		{"http://192.168.1.5:8080/v1", false},
		{"https://openrouter.ai/api/v1", false},
	}
	for _, tc := range cases {
		if got := isOpenAICloudEndpoint(tc.url); got != tc.want {
			t.Errorf("isOpenAICloudEndpoint(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestOpenAILocalEndpointLeavesOptionalFieldsOptional(t *testing.T) {
	var capturedBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`))
	}))
	defer srv.Close()

	prov, err := newOpenAIProvider("ollama", taijicfg.ProviderConfig{
		Type:    "openai",
		BaseURL: srv.URL,
		APIKey:  "ollama",
		Model:   "gemma4:26b-128k-nothink",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = prov.Complete(context.Background(), CompletionRequest{
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Tools: []ToolDef{{
			Name:        "read_file",
			Description: "read file",
			Strict:      true,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":       map[string]any{"type": "string"},
					"start_line": map[string]any{"type": "integer"},
					"end_line":   map[string]any{"type": "integer"},
				},
				"required": []string{"path"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var body struct {
		Tools []struct {
			Function struct {
				Strict     *bool          `json:"strict"`
				Parameters map[string]any `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(capturedBody, &body); err != nil {
		t.Fatalf("unmarshal request body: %v", err)
	}
	if len(body.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(body.Tools))
	}
	fn := body.Tools[0].Function
	if fn.Strict != nil && *fn.Strict {
		t.Fatalf("local endpoint must NOT send strict=true")
	}
	reqAny, _ := fn.Parameters["required"].([]any)
	if len(reqAny) != 1 || reqAny[0] != "path" {
		t.Fatalf("local endpoint must keep start_line/end_line optional, got required=%v", reqAny)
	}
	startProp := fn.Parameters["properties"].(map[string]any)["start_line"].(map[string]any)
	if startProp["type"] != "integer" {
		t.Fatalf("local endpoint must keep start_line type=integer, got %#v", startProp["type"])
	}
}

func TestParseOpenAIResponseCapturesReasoningFields(t *testing.T) {
	for _, field := range []string{"reasoning", "reasoning_content"} {
		t.Run(field, func(t *testing.T) {
			raw := []byte(`{"choices":[{"message":{"content":"","` + field + `":"Now I will apply the fix."},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":8}}`)
			resp, err := parseOpenAIResponse(raw)
			if err != nil {
				t.Fatalf("parseOpenAIResponse failed: %v", err)
			}
			if len(resp.ThinkingBlocks) != 1 || resp.ThinkingBlocks[0].Text != "Now I will apply the fix." {
				t.Fatalf("expected thinking block from %s, got %#v", field, resp.ThinkingBlocks)
			}
		})
	}
}
