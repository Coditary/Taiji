package builtin

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/tools"
)

const defaultVerifyTimeout = 45 * time.Second

// Verify runs deterministic build/lint/test verification for a project or path.
type Verify struct{}

func (Verify) Name() string { return "verify" }

// UseTailTruncation keeps failing test/build summaries at the end of output visible.
func (Verify) UseTailTruncation() bool { return true }

func (Verify) Description() string {
	return "Run fast deterministic verification (typecheck/lint/unit tests) for a path or custom command. Returns compact PASS/FAIL feedback."
}

func (Verify) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "File or directory to verify (default: current directory)",
			},
			"command": map[string]any{
				"type":        "string",
				"description": "Optional explicit verification command instead of auto-detection",
			},
			"test_pattern": map[string]any{
				"type":        "string",
				"description": "Optional test filter regex (e.g. TestAuth)",
			},
			"timeout_seconds": map[string]any{
				"type":        "integer",
				"description": "Timeout in seconds (default 45, max 300)",
			},
		},
	}
}

func (Verify) Run(ctx context.Context, args map[string]any) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := defaultVerifyTimeout
	if sec := intArg(args, "timeout_seconds"); sec > 0 {
		if sec > maxShellTimeoutSeconds {
			sec = maxShellTimeoutSeconds
		}
		timeout = time.Duration(sec) * time.Second
	}

	rawPath, _ := args["path"].(string)
	targetDir, err := resolveVerifyDir(ctx, rawPath)
	if err != nil {
		return "", err
	}

	if command, _ := args["command"].(string); strings.TrimSpace(command) != "" {
		out, runErr := runShellCommand(ctx, strings.TrimSpace(command), targetDir, timeout)
		if runErr != nil {
			return out, fmt.Errorf("verify failed: %w", runErr)
		}
		if strings.Contains(out, "[TIMEOUT:") || strings.Contains(out, "(error:") {
			return out, fmt.Errorf("verify command failed")
		}
		if out == "" {
			return "PASS", nil
		}
		return "PASS\n" + out, nil
	}

	testPattern, _ := args["test_pattern"].(string)
	testPattern = strings.TrimSpace(testPattern)

	switch detectProjectToolchain(targetDir) {
	case "go":
		return runGoVerify(ctx, targetDir, testPattern, timeout)
	case "node":
		return runNodeVerify(ctx, targetDir, timeout)
	case "python":
		return runPythonVerify(ctx, targetDir, testPattern, timeout)
	case "rust":
		return runRustVerify(ctx, targetDir, testPattern, timeout)
	default:
		return "", fmt.Errorf("could not auto-detect project toolchain in %s; pass an explicit command", targetDir)
	}
}

func resolveVerifyDir(ctx context.Context, rawPath string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		if root := workspaceProjectRootCtx(ctx); root != "" {
			return root, nil
		}
		return os.Getwd()
	}
	abs, err := explorePath(p)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return filepath.Dir(abs), nil
	}
	return abs, nil
}

func detectProjectToolchain(dir string) string {
	if hasFile(filepath.Join(dir, "go.mod")) || hasGoSourceInDir(dir) {
		return "go"
	}
	if hasFile(filepath.Join(dir, "package.json")) {
		return "node"
	}
	if hasFile(filepath.Join(dir, "Cargo.toml")) {
		return "rust"
	}
	if hasFile(filepath.Join(dir, "pyproject.toml")) || hasFile(filepath.Join(dir, "pytest.ini")) || hasFile(filepath.Join(dir, "setup.py")) {
		return "python"
	}
	return ""
}

func runGoVerify(ctx context.Context, dir, testPattern string, timeout time.Duration) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Step 1: fast go vet
	vetCmd := exec.CommandContext(runCtx, "go", "vet", "./...")
	vetCmd.Dir = dir
	var vetBuf bytes.Buffer
	vetCmd.Stdout = &vetBuf
	vetCmd.Stderr = &vetBuf
	if err := vetCmd.Run(); err != nil {
		out := strings.TrimSpace(tools.StripANSI(vetBuf.String()))
		if runCtx.Err() == context.DeadlineExceeded {
			return out + "\n[TIMEOUT: go vet exceeded " + timeout.String() + "]", fmt.Errorf("verify timed out")
		}
		if out == "" {
			out = err.Error()
		}
		return "FAIL (go vet)\n" + out, fmt.Errorf("go vet failed")
	}

	// Step 2: targeted go test -json
	goArgs := []string{"test", "-json", "./..."}
	if testPattern != "" {
		goArgs = append(goArgs, "-run", testPattern)
	}
	testCmd := exec.CommandContext(runCtx, "go", goArgs...)
	testCmd.Dir = dir
	var testBuf bytes.Buffer
	testCmd.Stdout = &testBuf
	testCmd.Stderr = &testBuf
	cmdErr := testCmd.Run()

	rawJSON := testBuf.String()
	if runCtx.Err() == context.DeadlineExceeded {
		plain := strings.TrimSpace(tools.StripANSI(extractGoTestOutputText(rawJSON)))
		if plain == "" {
			return "[TIMEOUT: go test exceeded " + timeout.String() + "]", fmt.Errorf("verify timed out")
		}
		return plain + "\n[TIMEOUT: go test exceeded " + timeout.String() + "]", fmt.Errorf("verify timed out")
	}

	parsed, parseErr := parseGoTestJSON(strings.NewReader(rawJSON))
	if parseErr == nil && (parsed.TestCount > 0 || parsed.PackageCount > 0 || !parsed.Passed) {
		summary := formatGoTestSummary(parsed)
		if !parsed.Passed || cmdErr != nil {
			return "FAIL (go test)\n" + summary, fmt.Errorf("go tests failed")
		}
		return "PASS (go vet + go test)\n" + summary, nil
	}
	rawOut := strings.TrimSpace(tools.StripANSI(extractGoTestOutputText(rawJSON)))
	if cmdErr != nil {
		if rawOut == "" {
			rawOut = cmdErr.Error()
		}
		return "FAIL (go test)\n" + rawOut, fmt.Errorf("go tests failed")
	}
	return "PASS (go vet + go test)\n" + rawOut, nil
}

func runNodeVerify(ctx context.Context, dir string, timeout time.Duration) (string, error) {
	out, err := runShellCommand(ctx, "npm test --if-present", dir, timeout)
	if err != nil || strings.Contains(out, "[TIMEOUT:") || strings.Contains(out, "(error:") {
		return "FAIL (npm test)\n" + out, fmt.Errorf("node verification failed")
	}
	return "PASS (npm test)\n" + out, nil
}

func runPythonVerify(ctx context.Context, dir, testPattern string, timeout time.Duration) (string, error) {
	cmd := "pytest -q"
	if testPattern != "" {
		cmd = fmt.Sprintf("pytest -q -k %q", testPattern)
	}
	out, err := runShellCommand(ctx, cmd, dir, timeout)
	if err != nil || strings.Contains(out, "[TIMEOUT:") || strings.Contains(out, "(error:") {
		return "FAIL (pytest)\n" + out, fmt.Errorf("python verification failed")
	}
	return "PASS (pytest)\n" + out, nil
}

func runRustVerify(ctx context.Context, dir, testPattern string, timeout time.Duration) (string, error) {
	cmd := "cargo test"
	if testPattern != "" {
		cmd = fmt.Sprintf("cargo test %q", testPattern)
	}
	out, err := runShellCommand(ctx, cmd, dir, timeout)
	if err != nil || strings.Contains(out, "[TIMEOUT:") || strings.Contains(out, "(error:") {
		return "FAIL (cargo test)\n" + out, fmt.Errorf("rust verification failed")
	}
	return "PASS (cargo test)\n" + out, nil
}
