package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/coditary/taiji/internal/config"
)

// DirBinding maps a working directory to the active chat session id.
type DirBinding struct {
	WorkDir   string    `json:"work_dir"`
	SessionID string    `json:"session_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

func dirBindingsDir(root string) string {
	return filepath.Join(config.RuntimeDir(root), "dir-sessions")
}

func dirKey(workDir string) (string, error) {
	abs, err := filepath.Abs(filepath.Clean(workDir))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(abs))
	return hex.EncodeToString(sum[:16]), nil
}

func bindingPath(root, workDir string) (string, error) {
	key, err := dirKey(workDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(dirBindingsDir(root), key+".json"), nil
}

// LoadDirBinding returns the session binding for workDir, if any.
func LoadDirBinding(root, workDir string) (DirBinding, bool, error) {
	path, err := bindingPath(root, workDir)
	if err != nil {
		return DirBinding{}, false, err
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return DirBinding{}, false, nil
	}
	if err != nil {
		return DirBinding{}, false, err
	}
	var binding DirBinding
	if err := json.Unmarshal(raw, &binding); err != nil {
		return DirBinding{}, false, fmt.Errorf("parse dir session binding: %w", err)
	}
	return binding, true, nil
}

// SaveDirBinding records workDir -> sessionID under the Taiji runtime root.
func SaveDirBinding(root, workDir, sessionID string) error {
	abs, err := filepath.Abs(filepath.Clean(workDir))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dirBindingsDir(root), 0o755); err != nil {
		return err
	}
	path, err := bindingPath(root, workDir)
	if err != nil {
		return err
	}
	binding := DirBinding{
		WorkDir:   abs,
		SessionID: sessionID,
		UpdatedAt: time.Now().UTC(),
	}
	raw, err := json.MarshalIndent(binding, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// ClearDirBinding removes the workDir session binding, if any.
func ClearDirBinding(root, workDir string) error {
	path, err := bindingPath(root, workDir)
	if err != nil {
		return err
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// LastSession records the most recently opened chat globally across projects,
// folders, and standalone CHATS so restarting Taiji returns to that exact chat.
type LastSession struct {
	ProjectRoot string    `json:"project_root"`
	SessionID   string    `json:"session_id"`
	IsChats     bool      `json:"is_chats,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func lastSessionPath() (string, error) {
	dir := config.GlobalStateDir()
	if dir == "" {
		return "", fmt.Errorf("cannot resolve global state dir")
	}
	return filepath.Join(dir, "last-session.json"), nil
}

// LoadLastSession reads the globally last opened chat pointer, if present.
func LoadLastSession() (LastSession, bool, error) {
	path, err := lastSessionPath()
	if err != nil {
		return LastSession{}, false, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return LastSession{}, false, nil
	}
	if err != nil {
		return LastSession{}, false, err
	}
	var last LastSession
	if err := json.Unmarshal(raw, &last); err != nil {
		return LastSession{}, false, fmt.Errorf("parse last session: %w", err)
	}
	if last.ProjectRoot == "" || last.SessionID == "" {
		return LastSession{}, false, nil
	}
	return last, true, nil
}

// SaveLastSession persists the globally last opened chat pointer.
func SaveLastSession(projectRoot, sessionID string, isChats bool) error {
	if projectRoot == "" || sessionID == "" {
		return nil
	}
	abs, err := filepath.Abs(filepath.Clean(projectRoot))
	if err != nil {
		return err
	}
	path, err := lastSessionPath()
	if err != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	last := LastSession{
		ProjectRoot: abs,
		SessionID:   sessionID,
		IsChats:     isChats,
		UpdatedAt:   time.Now().UTC(),
	}
	raw, err := json.MarshalIndent(last, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// ClearLastSession removes the globally last opened chat pointer, if any.
func ClearLastSession() error {
	path, err := lastSessionPath()
	if err != nil {
		return nil
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
