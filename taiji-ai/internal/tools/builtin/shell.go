package builtin

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coditary/taiji/internal/tools"
)

const (
	minShellTimeoutSeconds = 1
	maxShellTimeoutSeconds = 300
)

type Shell struct{}

func (Shell) Name() string { return "shell" }

func (Shell) PermissionTarget(args map[string]any) string {
	cwd, _ := args["cwd"].(string)
	return strings.TrimSpace(cwd)
}

// UseTailTruncation keeps compiler/test errors at the end of stdout/stderr visible.
func (Shell) UseTailTruncation() bool { return true }

func (Shell) Description() string {
	return "Run a shell command with a strict timeout (default 45s) and return ANSI-cleaned stdout/stderr (tail-truncated if large, full output saved to temp file)."
}

func (Shell) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{
				"type":        "string",
				"description": "Shell command to execute",
			},
			"cwd": map[string]any{
				"type":        "string",
				"description": "Working directory (optional)",
			},
			"timeout_seconds": map[string]any{
				"type":        "integer",
				"description": "Strict timeout in seconds (default 45, max 300)",
			},
		},
		"required": []string{"command"},
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func resolveShellTimeout(args map[string]any) time.Duration {
	if sec := intArg(args, "timeout_seconds"); sec > 0 {
		if sec < minShellTimeoutSeconds {
			sec = minShellTimeoutSeconds
		}
		if sec > maxShellTimeoutSeconds {
			sec = maxShellTimeoutSeconds
		}
		return time.Duration(sec) * time.Second
	}
	return toolsSettings.ShellTimeoutOrDefault()
}

func (Shell) Run(ctx context.Context, args map[string]any) (string, error) {
	res, err := (Shell{}).RunWithMetadata(ctx, args)
	return res.Text, err
}

func (Shell) RunWithMetadata(ctx context.Context, args map[string]any) (tools.RunResult, error) {
	command, _ := args["command"].(string)
	cwd, _ := args["cwd"].(string)
	command = strings.TrimSpace(command)
	if command == "" {
		return tools.RunResult{}, fmt.Errorf("command is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := resolveShellTimeout(args)
	out, isErr, err := runShellCommandWithStatus(ctx, command, strings.TrimSpace(cwd), timeout)
	if err != nil {
		return tools.RunResult{Text: out, IsError: true}, err
	}
	return tools.RunResult{Text: out, IsError: isErr}, nil
}

func runShellCommand(ctx context.Context, command, cwd string, timeout time.Duration) (string, error) {
	out, _, err := runShellCommandWithStatus(ctx, command, cwd, timeout)
	return out, err
}

func runShellCommandWithStatus(ctx context.Context, command, cwd string, timeout time.Duration) (string, bool, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.Command("sh", "-c", command)
	if cwd != "" {
		cmd.Dir = cwd
	}
	// Put child in its own process group so timeout kills the entire subtree
	// instead of letting grandchild processes keep stdout/stderr pipes open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var buf lockedBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	if err := cmd.Start(); err != nil {
		return "", true, err
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var err error
	timedOut := false
	select {
	case err = <-done:
	case <-runCtx.Done():
		timedOut = runCtx.Err() == context.DeadlineExceeded
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		// Give Wait a brief moment to reap the killed process; don't block forever.
		select {
		case err = <-done:
		case <-time.After(500 * time.Millisecond):
			err = runCtx.Err()
		}
	}

	out := strings.TrimSpace(tools.StripANSI(buf.String()))
	if timedOut {
		notice := fmt.Sprintf("[TIMEOUT: command exceeded %s and was terminated]", timeout)
		if out == "" {
			return notice, true, nil
		}
		return out + "\n" + notice, true, nil
	}
	if ctx.Err() != nil {
		return out, true, ctx.Err()
	}
	if err != nil {
		exitCode := 1
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
		status := fmt.Sprintf("Command exited with code %d", exitCode)
		if out == "" {
			return status, true, nil
		}
		return out + "\n\n" + status, true, nil
	}
	return out, false, nil
}
