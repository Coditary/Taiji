package stt

import "testing"

func TestTranscriptionLanguageOmitsAuto(t *testing.T) {
	if got := TranscriptionLanguage("auto"); got != "" {
		t.Fatalf("auto=%q", got)
	}
	if got := TranscriptionLanguage("AUTO"); got != "" {
		t.Fatalf("AUTO=%q", got)
	}
	if got := TranscriptionLanguage(" de "); got != "de" {
		t.Fatalf("de=%q", got)
	}
	if got := TranscriptionLanguage(""); got != "" {
		t.Fatalf("empty=%q", got)
	}
}
