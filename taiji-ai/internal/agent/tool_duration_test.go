package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

type delayedProvider struct {
	inner provider.Provider
	delay time.Duration
}

func (p delayedProvider) ID() string   { return p.inner.ID() }
func (p delayedProvider) Type() string { return p.inner.Type() }

func (p delayedProvider) Complete(ctx context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	timer := time.NewTimer(p.delay)
	select {
	case <-ctx.Done():
		timer.Stop()
		return nil, ctx.Err()
	case <-timer.C:
	}
	return p.inner.Complete(ctx, req)
}

func TestToolShownDurationIncludesTheModelTimeThatWroteTheCall(t *testing.T) {
	if got := toolShownDurationMs(0, 3500, 1, 0); got != 3500 {
		t.Fatalf("single plan call = %d, want 3500", got)
	}
	if got := toolShownDurationMs(12, 1000, 1, 0); got != 1012 {
		t.Fatalf("exec plus model = %d, want 1012", got)
	}
	if got := toolShownDurationMs(0, 3500, 2, 0); got != 1750 {
		t.Fatalf("first of two = %d, want 1750", got)
	}
	if got := toolShownDurationMs(0, 3501, 2, 0); got != 1751 {
		t.Fatalf("remainder stays on the first call = %d, want 1751", got)
	}
	if got := toolShownDurationMs(4, 3500, 2, 1); got != 1754 {
		t.Fatalf("later call adds its share of the model time = %d, want 1754", got)
	}
}

func TestRunKeepsModelTimeOnTheToolRow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"path": path})
	reg := tools.NewRegistry()
	reg.Register(builtin.ReadFile{})
	seq := &sequenceProvider{
		id: "seq",
		responses: []provider.CompletionResponse{
			{Content: fmt.Sprintf("[tool call] read_file %s", string(args))},
			{Content: "Done reading."},
		},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{
		"seq": delayedProvider{inner: seq, delay: 40 * time.Millisecond},
	})
	var got int64 = -1
	_, err := Run(context.Background(), RunRequest{
		Goal:      "read the note",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		WorkDir:   dir,
		SubRun:    SubRunConfig{SkipTurnRouter: true},
		EventHandler: func(ev events.Event) {
			if ev.Type == events.TypeObservation && ev.ToolName == "read_file" {
				got = ev.DurationMs
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got < 30 {
		t.Fatalf("tool row duration = %d ms, want the model time that wrote the call", got)
	}
}
