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

func TestOpenAIForwardsReasoningEffort(t *testing.T) {
	cases := []struct {
		name  string
		model string
		think string
		want  string
		has   bool
	}{
		{name: "think_off", model: "gemma4:26b", think: "off", want: "none", has: true},
		{name: "think_none", model: "gemma4:26b", think: "none", want: "none", has: true},
		{name: "think_low", model: "o3-mini", think: "low", want: "low", has: true},
		{name: "think_high", model: "o3-mini", think: "high", want: "high", has: true},
		{name: "nothink_model_default", model: "gemma4:26b-128k-nothink", think: "", want: "none", has: true},
		{name: "normal_model_omits", model: "gpt-4o", think: "", want: "", has: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captured map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(b, &captured)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`))
			}))
			defer srv.Close()

			prov, err := newOpenAIProvider("ollama", taijicfg.ProviderConfig{
				Type:    "openai",
				BaseURL: srv.URL,
				APIKey:  "ollama",
				Model:   tc.model,
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = prov.Complete(context.Background(), CompletionRequest{
				Messages: []Message{{Role: RoleUser, Content: "hi"}},
				Think:    tc.think,
			})
			if err != nil {
				t.Fatal(err)
			}
			got, ok := captured["reasoning_effort"]
			if ok != tc.has {
				t.Fatalf("reasoning_effort present=%v (val=%#v), want present=%v", ok, got, tc.has)
			}
			if tc.has && got != tc.want {
				t.Fatalf("reasoning_effort = %#v, want %q", got, tc.want)
			}
		})
	}
}
