package events

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFileHandlesEventsLargerThan64KB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	w := NewWriter(path)
	big := strings.Repeat("x", 128*1024)
	if err := w.Emit(Event{Type: TypeObservation, Step: 1, ToolName: "read_file", Text: big}); err != nil {
		t.Fatalf("emit big event: %v", err)
	}
	if err := w.Emit(Event{Type: TypeDone, Step: 1, Text: "finished"}); err != nil {
		t.Fatalf("emit done event: %v", err)
	}

	got, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d want=2", len(got))
	}
	if got[1].Type != TypeDone || got[1].Text != "finished" {
		t.Fatalf("unexpected second event: %+v", got[1])
	}
}
