package session

import (
	"os"

	"github.com/coditary/taiji/internal/config"
)

// RemoveProject deletes all Taiji sessions for root and unregisters it from the sidebar.
func RemoveProject(root string) error {
	dir := config.SessionsDir(root)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := Delete(root, entry.Name()); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(dirBindingsDir(root)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return config.UnregisterProject(root)
}
