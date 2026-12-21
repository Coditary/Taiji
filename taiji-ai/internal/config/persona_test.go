package config

import (
	"reflect"
	"testing"
)

func TestParsePersonaSegmentsPlainText(t *testing.T) {
	got := ParsePersonaSegments("Hello world")
	want := []PersonaSegment{{Content: "Hello world", Closed: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v want=%#v", got, want)
	}
}

func TestParsePersonaSegmentsMultipleWithTrailingPlain(t *testing.T) {
	in := `[[[ARCHITECT]]]
Build a clean interface.
[[[END]]]

[[[CRITIC]]]
Watch out for lock contention.
[[[END]]]

Summary: keep it simple.`

	got := ParsePersonaSegments(in)
	want := []PersonaSegment{
		{Persona: "ARCHITECT", Content: "Build a clean interface.", Closed: true},
		{Persona: "CRITIC", Content: "Watch out for lock contention.", Closed: true},
		{Persona: "", Content: "Summary: keep it simple.", Closed: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v want=%#v", got, want)
	}
}

func TestParsePersonaSegmentsImplicitCloseAndStreaming(t *testing.T) {
	in := "[[[ARCHITECT]]]\nFirst view\n[[[CRITIC]]]\nSecond streaming"
	got := ParsePersonaSegments(in)
	want := []PersonaSegment{
		{Persona: "ARCHITECT", Content: "First view", Closed: true},
		{Persona: "CRITIC", Content: "Second streaming", Closed: false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v want=%#v", got, want)
	}
}

func TestParsePersonaSegmentsIncompleteTagHidden(t *testing.T) {
	in := "[[[ARCHITECT]]]\nHello\n[[[EN"
	got := ParsePersonaSegments(in)
	want := []PersonaSegment{
		{Persona: "ARCHITECT", Content: "Hello", Closed: false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v want=%#v", got, want)
	}
}

func TestParsePersonaSegmentsUnicodeDotsSpacesAndHyphens(t *testing.T) {
	in := `[[[DR. WEBER]]]
Bitte setzen Sie sich.
[[[END]]]

[[[ONKEL JÜRGEN]]]
Ich bin etwas nervös.
[[[END]]]

[[[STRUKTUR-ENTHUSIAST]]]
Klare Trennung hilft.
[[[END]]]`

	got := ParsePersonaSegments(in)
	want := []PersonaSegment{
		{Persona: "DR. WEBER", Content: "Bitte setzen Sie sich.", Closed: true},
		{Persona: "ONKEL JÜRGEN", Content: "Ich bin etwas nervös.", Closed: true},
		{Persona: "STRUKTUR-ENTHUSIAST", Content: "Klare Trennung hilft.", Closed: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v want=%#v", got, want)
	}
}

func TestMultiPersonaPromptAppendixCoversRoleplay(t *testing.T) {
	appendix := MultiPersonaPromptAppendix()
	for _, want := range []string{"roleplay", "[[[NAME]]]", "[[[END]]]", "**Name:**", "alternating rounds", "STRICT CLOSING RULE"} {
		if !containsSubstr(appendix, want) {
			t.Fatalf("MultiPersonaPromptAppendix missing %q:\n%s", want, appendix)
		}
	}
}

func containsSubstr(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && indexSubstr(s, sub) >= 0
}

func indexSubstr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
