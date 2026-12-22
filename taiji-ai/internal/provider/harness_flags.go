package provider

import (
	"net/url"
	"sort"
	"strings"
)

// isOpenAICloudEndpoint reports whether baseURL targets OpenAI's hosted cloud API.
// Nullable-required strict JSON schema rewriting is gated strictly to OpenAI cloud;
// local OpenAI-compatible servers (Ollama, llama.cpp, vLLM) keep optional fields optional.
func isOpenAICloudEndpoint(baseURL string) bool {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return true
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "api.openai.com" || strings.HasSuffix(host, ".openai.com")
}

// applyOpenAIStrictToolFlags sets function.strict = true on eligible tool schemas.
// Optional properties are transformed into nullable types (e.g. ["integer", "null"])
// and added to `required` with `additionalProperties: false` so OpenAI strict mode
// actually activates on core tools that have optional fields (read_file, shell, grep, etc.).
func applyOpenAIStrictToolFlags(oaiTools []map[string]any, defs []ToolDef) {
	strictByName := make(map[string]bool, len(defs))
	for _, d := range defs {
		if d.Strict {
			strictByName[d.Name] = true
		}
	}
	if len(strictByName) == 0 {
		return
	}
	for _, tool := range oaiTools {
		fn, ok := tool["function"].(map[string]any)
		if !ok {
			continue
		}
		name, _ := fn["name"].(string)
		if !strictByName[name] {
			continue
		}
		params, ok := fn["parameters"].(map[string]any)
		if !ok {
			continue
		}
		if makeObjectSchemaStrict(params) {
			fn["strict"] = true
		}
	}
}

// makeObjectSchemaStrict mutates params (a fresh copy from chatformat.ToolsOpenAI)
// to satisfy OpenAI's strict JSON schema requirements, returning false if an
// incompatible construct (e.g. open object with no properties, unsupported keywords)
// is encountered.
func makeObjectSchemaStrict(params map[string]any) bool {
	if params == nil {
		return false
	}
	if t, _ := params["type"].(string); t != "object" {
		return false
	}
	props, ok := params["properties"].(map[string]any)
	if !ok || len(props) == 0 {
		return false
	}
	if ap, ok := params["additionalProperties"].(bool); ok && ap {
		return false
	}
	unsupportedKeys := []string{"$ref", "$defs", "definitions", "allOf", "oneOf", "patternProperties", "dependentSchemas", "dependencies", "unevaluatedProperties", "not", "if", "then", "else", "default", "minItems", "maxItems", "format"}
	for _, uk := range unsupportedKeys {
		if _, exists := params[uk]; exists {
			return false
		}
	}

	reqSet := map[string]bool{}
	switch req := params["required"].(type) {
	case []string:
		for _, r := range req {
			reqSet[r] = true
		}
	case []any:
		for _, r := range req {
			if s, ok := r.(string); ok {
				reqSet[s] = true
			}
		}
	}

	allReq := make([]string, 0, len(props))
	for k, rawProp := range props {
		allReq = append(allReq, k)
		propMap, isMap := rawProp.(map[string]any)
		if !isMap {
			return false
		}
		for _, uk := range unsupportedKeys {
			if _, exists := propMap[uk]; exists {
				return false
			}
		}
		// Recurse into nested objects or object arrays first.
		if t, _ := propMap["type"].(string); t == "object" {
			if !makeObjectSchemaStrict(propMap) {
				return false
			}
		} else if t == "array" {
			if items, ok := propMap["items"].(map[string]any); ok {
				if it, _ := items["type"].(string); it == "object" {
					if !makeObjectSchemaStrict(items) {
						return false
					}
				}
			}
		}
		if !reqSet[k] {
			makeNullableSchema(propMap)
		}
	}
	sort.Strings(allReq)
	params["required"] = allReq
	params["additionalProperties"] = false
	return true
}

func makeNullableSchema(prop map[string]any) {
	switch t := prop["type"].(type) {
	case string:
		if t != "null" {
			prop["type"] = []string{t, "null"}
		}
	case []string:
		for _, item := range t {
			if item == "null" {
				return
			}
		}
		prop["type"] = append(t, "null")
	case []any:
		for _, item := range t {
			if s, ok := item.(string); ok && s == "null" {
				return
			}
		}
		prop["type"] = append(t, "null")
	}
}

// applyAnthropicToolErrorFlags sets is_error: true on tool_result blocks whose
// source provider.Message carries IsError == true.
func applyAnthropicToolErrorFlags(anthropicMsgs []map[string]any, srcMsgs []Message) {
	errByID := map[string]bool{}
	for _, m := range srcMsgs {
		if m.Role == RoleTool && m.IsError && m.ToolCallID != "" {
			errByID[m.ToolCallID] = true
		}
	}
	if len(errByID) == 0 {
		return
	}
	for _, msg := range anthropicMsgs {
		blocks, ok := msg["content"].([]map[string]any)
		if !ok {
			if anyBlocks, ok2 := msg["content"].([]any); ok2 {
				for _, b := range anyBlocks {
					bm, ok3 := b.(map[string]any)
					if !ok3 {
						continue
					}
					if bm["type"] == "tool_result" {
						if id, _ := bm["tool_use_id"].(string); errByID[id] {
							bm["is_error"] = true
						}
					}
				}
			}
			continue
		}
		for _, bm := range blocks {
			if bm["type"] == "tool_result" {
				if id, _ := bm["tool_use_id"].(string); errByID[id] {
					bm["is_error"] = true
				}
			}
		}
	}
}
