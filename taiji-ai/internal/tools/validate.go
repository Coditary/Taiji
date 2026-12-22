package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// ValidationError describes a schema or JSON format violation in tool arguments.
type ValidationError struct {
	Tool    string
	Kind    string // malformed_json | not_object | missing_required | invalid_type | invalid_enum
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

var trailingCommaRegex = regexp.MustCompile(`,(\s*[}\]])`)

// ValidateToolArgs validates raw JSON arguments against a tool's JSON Schema parameters.
// It performs lightweight repair for markdown code fences and trailing commas common in local models.
func ValidateToolArgs(def Definition, argsJSON string) (map[string]any, *ValidationError) {
	raw := strings.TrimSpace(argsJSON)
	if raw == "" {
		raw = "{}"
	}
	parsed, ok := tryParseJSONObject(raw)
	if !ok {
		repaired := repairLightweightJSON(raw)
		if repaired != raw {
			parsed, ok = tryParseJSONObject(repaired)
		}
	}
	if !ok {
		// Distinguish valid non-object JSON from malformed JSON.
		var anyVal any
		if json.Unmarshal([]byte(raw), &anyVal) == nil {
			return nil, &ValidationError{
				Tool:    def.Name,
				Kind:    "not_object",
				Message: fmt.Sprintf("invalid arguments for %s: expected a JSON object%s", def.Name, schemaHint(def.Parameters)),
			}
		}
		return nil, &ValidationError{
			Tool:    def.Name,
			Kind:    "malformed_json",
			Message: fmt.Sprintf("malformed JSON arguments for %s: return a valid flat JSON object%s", def.Name, schemaHint(def.Parameters)),
		}
	}

	if len(def.Parameters) == 0 {
		return parsed, nil
	}

	for _, reqField := range requiredFields(def.Parameters) {
		val, exists := parsed[reqField]
		if !exists || val == nil {
			return nil, &ValidationError{
				Tool:    def.Name,
				Kind:    "missing_required",
				Field:   reqField,
				Message: fmt.Sprintf("invalid arguments for %s: missing required field %q%s", def.Name, reqField, schemaHint(def.Parameters)),
			}
		}
		if s, isStr := val.(string); isStr && strings.TrimSpace(s) == "" {
			// Allow empty string for new_text (deleting text with edit_file).
			if reqField != "new_text" {
				return nil, &ValidationError{
					Tool:    def.Name,
					Kind:    "missing_required",
					Field:   reqField,
					Message: fmt.Sprintf("invalid arguments for %s: required field %q must be non-empty%s", def.Name, reqField, schemaHint(def.Parameters)),
				}
			}
		}
	}

	props, _ := def.Parameters["properties"].(map[string]any)
	for field, val := range parsed {
		propRaw, ok := props[field]
		if !ok || val == nil {
			continue
		}
		prop, ok := propRaw.(map[string]any)
		if !ok {
			continue
		}
		if expectedType, _ := prop["type"].(string); expectedType != "" {
			if !matchesJSONType(val, expectedType) {
				return nil, &ValidationError{
					Tool:    def.Name,
					Kind:    "invalid_type",
					Field:   field,
					Message: fmt.Sprintf("invalid arguments for %s: field %q must be %s", def.Name, field, expectedType),
				}
			}
		}
		if allowed := enumValues(prop["enum"]); len(allowed) > 0 {
			if s, ok := val.(string); ok && !containsString(allowed, s) {
				return nil, &ValidationError{
					Tool:    def.Name,
					Kind:    "invalid_enum",
					Field:   field,
					Message: fmt.Sprintf("invalid arguments for %s: field %q must be one of [%s]", def.Name, field, strings.Join(allowed, ", ")),
				}
			}
		}
	}

	return parsed, nil
}

func tryParseJSONObject(raw string) (map[string]any, bool) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed == nil {
		return nil, false
	}
	return parsed, true
}

func repairLightweightJSON(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		lines := strings.Split(s, "\n")
		if len(lines) >= 2 {
			lines = lines[1:]
			if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
				lines = lines[:len(lines)-1]
			}
			s = strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	s = trailingCommaRegex.ReplaceAllString(s, "$1")
	return s
}

func requiredFields(schema map[string]any) []string {
	raw, ok := schema["required"]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func enumValues(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func matchesJSONType(val any, expected string) bool {
	switch expected {
	case "string":
		_, ok := val.(string)
		return ok
	case "boolean":
		_, ok := val.(bool)
		return ok
	case "integer":
		f, ok := val.(float64)
		return ok && math.Trunc(f) == f
	case "number":
		_, ok := val.(float64)
		return ok
	case "array":
		_, ok := val.([]any)
		return ok
	case "object":
		_, ok := val.(map[string]any)
		return ok
	default:
		return true
	}
}

func schemaHint(schema map[string]any) string {
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		return ""
	}
	reqSet := map[string]bool{}
	for _, r := range requiredFields(schema) {
		reqSet[r] = true
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		label := k
		if reqSet[k] {
			label += "*"
		}
		parts = append(parts, label)
	}
	return " (fields: " + strings.Join(parts, ", ") + ")"
}
