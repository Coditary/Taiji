package tts

import (
	"strings"
	"testing"
)

func TestToSpokenScriptStripsMarkdownAndCode(t *testing.T) {
	md := `# Zusammenfassung

Hier ist ein **wichtiger** Punkt mit *Betonung* und ` + "`foo_bar`" + `.
Mehr dazu unter [OpenAI Docs](https://platform.openai.com/docs/overview).

- Erster Punkt
- [x] Zweiter Punkt

` + "```python\nprint('secret_code')\n```" + `

| Name | Status |
| --- | --- |
| STT | Aktiv |

[[[PERSONA: Ada]]]
Alles klar!
[[[END]]]`

	got := ToSpokenScript(md, "de")
	for _, banned := range []string{"#", "**", "`", "https://", "```", "print(", "secret_code", "---", "|", "[[[", "[x]"} {
		if strings.Contains(got, banned) {
			t.Fatalf("spoken script still contains %q: %q", banned, got)
		}
	}
	for _, want := range []string{"Zusammenfassung.", "wichtiger", "Betonung", "foo_bar", "OpenAI Docs", "Erster Punkt.", "Zweiter Punkt.", "Codeblock in Python.", "Name, Status.", "STT, Aktiv.", "Alles klar!"} {
		if !strings.Contains(got, want) {
			t.Fatalf("spoken script missing %q: %q", want, got)
		}
	}
}

func TestToSpokenScriptEnglishCodeCueAndBareURL(t *testing.T) {
	md := "See https://www.example.com/some/very/long/path?a=1&b=2\n\n```sh\necho hi\n```"
	got := ToSpokenScript(md, "en")
	if strings.Contains(got, "/some/very/long") || strings.Contains(got, "echo hi") {
		t.Fatalf("unexpected raw url or code: %q", got)
	}
	if !strings.Contains(got, "example.com") || !strings.Contains(got, "Shell code block.") {
		t.Fatalf("unexpected english script: %q", got)
	}
}

func TestToSpokenScriptPreservesSnakeCase(t *testing.T) {
	got := ToSpokenScript("Set `my_var_name` to _fast_.", "en")
	if !strings.Contains(got, "my_var_name") || !strings.Contains(got, "fast.") {
		t.Fatalf("unexpected script: %q", got)
	}
}
