package config

import (
	"strings"
)

// PersonaSegment represents a single persona-tagged or untagged block in an assistant reply.
type PersonaSegment struct {
	Persona string `json:"persona,omitempty"`
	Content string `json:"content"`
	Closed  bool   `json:"closed"`
}

// HasPersonaTags reports whether text contains any [[[NAME]]] or [[[END]]] marker.
func HasPersonaTags(text string) bool {
	return strings.Contains(text, "[[[") && strings.Contains(text, "]]]")
}

// ParsePersonaSegments splits an assistant reply on [[[PERSONA]]] ... [[[END]]] tags.
// Text outside persona tags is emitted with Persona == "".
// If a persona tag is still open (streaming), Closed is false.
func ParsePersonaSegments(text string) []PersonaSegment {
	if !HasPersonaTags(text) {
		if text == "" {
			return nil
		}
		return []PersonaSegment{{Content: text, Closed: true}}
	}

	var segments []PersonaSegment
	currentPersona := ""
	var buf strings.Builder

	flush := func(closed bool) {
		content := strings.TrimSpace(buf.String())
		buf.Reset()
		if content == "" && currentPersona == "" {
			return
		}
		if content == "" && !closed {
			// Streaming: tag just opened, no body yet.
			segments = append(segments, PersonaSegment{
				Persona: currentPersona,
				Content: "",
				Closed:  false,
			})
			return
		}
		if content == "" {
			return
		}
		segments = append(segments, PersonaSegment{
			Persona: currentPersona,
			Content: content,
			Closed:  closed,
		})
	}

	i := 0
	for i < len(text) {
		openIdx := strings.Index(text[i:], "[[[")
		if openIdx < 0 {
			buf.WriteString(text[i:])
			break
		}
		openAbs := i + openIdx
		closeIdx := strings.Index(text[openAbs+3:], "]]]")
		if closeIdx < 0 {
			// Incomplete tag while streaming: wait for closing ]]] instead of flashing raw "[[[".
			buf.WriteString(text[i:openAbs])
			break
		}
		tagEnd := openAbs + 3 + closeIdx
		rawTag := text[openAbs+3 : tagEnd]
		tag := strings.TrimSpace(rawTag)

		if isValidPersonaTag(tag) {
			buf.WriteString(text[i:openAbs])
			if strings.EqualFold(tag, "END") {
				if currentPersona != "" {
					flush(true)
					currentPersona = ""
				} else {
					flush(true)
				}
			} else {
				flush(true)
				currentPersona = tag
			}
			i = tagEnd + 3
			continue
		}

		// Not a valid persona tag; keep literal text.
		buf.WriteString(text[i : tagEnd+3])
		i = tagEnd + 3
	}

	flush(currentPersona == "")
	return segments
}

func isValidPersonaTag(tag string) bool {
	if tag == "" || len(tag) > 48 {
		return false
	}
	for _, r := range tag {
		if r == '\n' || r == '\r' || r == '[' || r == ']' {
			return false
		}
	}
	return true
}
