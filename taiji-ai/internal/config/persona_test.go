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
