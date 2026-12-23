package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/config"
)

// MoveSession reorders a session within the same group or moves it across groups
// (CHATS, folders, projects) and persists the resulting order in sidebar_order.json.
func MoveSession(srcDiskRoot, srcOrderKey, dstDiskRoot, dstOrderKey, sessionID string, dstIndex int) error {
	id := strings.TrimSpace(sessionID)
	if id == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return fmt.Errorf("invalid session id")
	}
	srcClean := cleanAbs(srcDiskRoot)
	dstClean := cleanAbs(dstDiskRoot)
	if srcClean == "" || dstClean == "" {
		return fmt.Errorf("source and destination roots are required")
	}
	if strings.TrimSpace(srcOrderKey) == "" {
		srcOrderKey = srcClean
	}
	if strings.TrimSpace(dstOrderKey) == "" {
		dstOrderKey = dstClean
	}

	srcList, err := listSessionsForRootWithKey(srcClean, srcOrderKey)
	if err != nil {
		return err
	}
	srcIDs := removeID(extractSessionIDs(srcList), id)

	sameRoot := srcClean == dstClean
	var dstIDs []string
	if sameRoot {
		if _, err := os.Stat(filepath.Join(config.SessionsDir(srcClean), id)); err != nil {
			return err
		}
		dstIDs = insertIDAt(srcIDs, id, dstIndex)
		return config.SetSessionOrder(dstOrderKey, dstIDs)
	}

	srcDir := filepath.Join(config.SessionsDir(srcClean), id)
	if info, err := os.Stat(srcDir); err != nil || !info.IsDir() {
		return fmt.Errorf("session %q not found in source", id)
	}
	dstSessionsDir := config.SessionsDir(dstClean)
	if err := os.MkdirAll(dstSessionsDir, 0o755); err != nil {
		return err
	}
	dstDir := filepath.Join(dstSessionsDir, id)
	if _, err := os.Stat(dstDir); err == nil {
		return fmt.Errorf("session %q already exists in destination", id)
	}

	if err := moveDir(srcDir, dstDir); err != nil {
		return err
	}

	dstList, err := listSessionsForRootWithKey(dstClean, dstOrderKey)
	if err != nil {
		return err
	}
	dstWithout := removeID(extractSessionIDs(dstList), id)
	dstIDs = insertIDAt(dstWithout, id, dstIndex)

	if err := config.SetSessionOrder(srcOrderKey, srcIDs); err != nil {
		return err
	}
	return config.SetSessionOrder(dstOrderKey, dstIDs)
}

func extractSessionIDs(entries []config.SessionEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.ID)
	}
	return out
}

func removeID(ids []string, target string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != target {
			out = append(out, id)
		}
	}
	return out
}

func insertIDAt(ids []string, id string, index int) []string {
	if index < 0 {
		index = 0
	}
	if index > len(ids) {
		index = len(ids)
	}
	out := make([]string, 0, len(ids)+1)
	out = append(out, ids[:index]...)
	out = append(out, id)
	out = append(out, ids[index:]...)
	return out
}

func moveDir(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyDir(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		sp := filepath.Join(src, entry.Name())
		dp := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDir(sp, dp); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(sp, dp); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
