package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Look is a user preference. A local project file must not hide a newer global save.
func TestLoadLocalProjectUsesGlobalLook(t *testing.T) {
	configHome := t.TempDir()
	dataHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_DATA_HOME", dataHome)

	root := filepath.Join(t.TempDir(), "portable")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProject(root, true); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig(root)
	cfg.StorageLocal = true
	cfg.UI.Theme = "nord"
	cfg.UI.UserMessageStyle = "messenger"
	cfg.UI.KeybindingStyle = "standard"
	cfg.UI.ChatMaxWidth = 0
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	globalPath := filepath.Join(GlobalConfigDir(), configFile)
	globalYAML := `ui:
  theme: gruvbox_dark
  keybinding_style: vim
  user_message_style: cornered
  chat_max_width: 88
`
	if err := os.WriteFile(globalPath, []byte(globalYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadAt(root, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UI.Theme != "gruvbox_dark" {
		t.Fatalf("theme = %q, want global gruvbox_dark", loaded.UI.Theme)
	}
	if loaded.UI.UserMessageStyleOrDefault() != "cornered" {
		t.Fatalf("user_message_style = %q, want cornered", loaded.UI.UserMessageStyleOrDefault())
	}
	if loaded.UI.ChatMaxWidth != 88 {
		t.Fatalf("chat_max_width = %d, want 88", loaded.UI.ChatMaxWidth)
	}
	if loaded.UI.KeybindingStyleOrDefault() != "vim" {
		t.Fatalf("keybinding_style = %q, want global vim", loaded.UI.KeybindingStyleOrDefault())
	}
}

func TestSaveLocalProjectAlsoUpdatesGlobalKeybindingStyle(t *testing.T) {
	configHome := t.TempDir()
	dataHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_DATA_HOME", dataHome)

	root := filepath.Join(t.TempDir(), "portable")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProject(root, true); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig(root)
	cfg.StorageLocal = true
	cfg.UI.KeybindingStyle = "standard"
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	globalPath := filepath.Join(GlobalConfigDir(), configFile)
	raw, err := os.ReadFile(globalPath)
	if err != nil {
		t.Fatalf("global config: %v", err)
	}
	if !containsAll(string(raw), "keybinding_style", "standard") {
		t.Fatalf("expected global ui.keybinding_style standard, got:\n%s", string(raw))
	}
}
