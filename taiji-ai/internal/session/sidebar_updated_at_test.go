package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/provider"
)

func TestListSessionsForRootExposesLatestUpdatedAt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	root := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().UTC().Add(-30 * 24 * time.Hour).Truncate(time.Second)

	// Session with only created_at falls back to created_at.
	sFallback, err := New(root, "s-old", "dummy", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	sFallback.State.CreatedAt = oldTime
	sFallback.State.Messages = []provider.Message{{Role: provider.RoleUser, Content: "old"}}
	if err := sFallback.Save(); err != nil {
		t.Fatal(err)
	}

	// Session created 30d ago that just got activity (AddUsage updates Stats.UpdatedAt).
	sActive, err := New(root, "s-active", "dummy", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	sActive.State.CreatedAt = oldTime
	sActive.State.Messages = []provider.Message{{Role: provider.RoleUser, Content: "hello again"}}
	sActive.AddUsage(provider.Usage{InputTokens: 10, OutputTokens: 5}, 1)
	if err := sActive.Save(); err != nil {
		t.Fatal(err)
	}

	entries, err := ListSessionsForRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]struct {
		created time.Time
		updated time.Time
	}{}
	for _, e := range entries {
		byID[e.ID] = struct {
			created time.Time
			updated time.Time
		}{created: e.CreatedAt, updated: e.UpdatedAt}
	}

	if got := byID["s-old"].updated; !got.Equal(oldTime) {
		t.Fatalf("s-old updated_at=%v, want fallback %v", got, oldTime)
	}
	if time.Since(byID["s-active"].updated) > time.Minute {
		t.Fatalf("s-active updated_at=%v, expected recent timestamp", byID["s-active"].updated)
	}
	if !byID["s-active"].created.Equal(oldTime) {
		t.Fatalf("s-active created_at=%v must remain %v", byID["s-active"].created, oldTime)
	}
}
