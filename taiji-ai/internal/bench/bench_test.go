package bench

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
)

func TestDefaultTasksAre10AndFailBeforeFix(t *testing.T) {
	tasks := DefaultTasks()
	if len(tasks) != 10 {
		t.Fatalf("expected exactly 10 benchmark tasks, got %d", len(tasks))
	}
	seen := map[string]bool{}
	for _, task := range tasks {
		if task.ID == "" || task.Prompt == "" || task.VerifyCmd == "" || len(task.ExpectedFiles) == 0 {
			t.Fatalf("incomplete task definition: %+v", task)
		}
		if seen[task.ID] {
			t.Fatalf("duplicate task ID: %s", task.ID)
		}
		seen[task.ID] = true

		dir, cleanup, err := PrepareTaskWorkspace(task)
		if err != nil {
			t.Fatalf("PrepareTaskWorkspace(%s) failed: %v", task.ID, err)
		}
		defer cleanup()

		// Confirm isolated git repo with clean initial commit.
		stCmd := exec.Command("git", "status", "--porcelain")
		stCmd.Dir = dir
		stOut, err := stCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("task %s not a valid git repo: %v (%s)", task.ID, err, string(stOut))
		}
		if strings.TrimSpace(string(stOut)) != "" {
			t.Fatalf("task %s workspace not clean initially: %q", task.ID, string(stOut))
		}

		// Confirm verification fails BEFORE fix.
		ok, out := RunVerification(context.Background(), dir, task.VerifyCmd, 20*time.Second)
		if ok {
			t.Fatalf("task %s passed verification BEFORE any fix! output:\n%s", task.ID, out)
		}
	}
}

func TestClassifyFailureModes(t *testing.T) {
	cases := []struct {
		name     string
		verifyOK bool
		runErr   error
		metrics  agent.RunMetrics
		changed  []string
		expected []string
		want     FailureMode
	}{
		{
			name:     "pass",
			verifyOK: true,
			changed:  []string{"paginate.go"},
			expected: []string{"paginate.go"},
			want:     FailureNone,
		},
		{
			name:     "timeout via deadline",
			verifyOK: false,
			runErr:   context.DeadlineExceeded,
			expected: []string{"paginate.go"},
			want:     FailureTimeout,
		},
		{
			name:     "timeout via metrics",
			verifyOK: false,
			metrics:  agent.RunMetrics{Timeouts: 1},
			changed:  []string{"paginate.go"},
			expected: []string{"paginate.go"},
			want:     FailureTimeout,
		},
		{
			name:     "loop via ErrStuckLoop",
			verifyOK: false,
			runErr:   agent.ErrStuckLoop,
			expected: []string{"paginate.go"},
			want:     FailureLoop,
		},
		{
			name:     "loop via max steps",
			verifyOK: false,
			runErr:   errors.New("max steps (10) reached"),
			expected: []string{"paginate.go"},
			want:     FailureLoop,
		},
		{
			name:     "format violation",
			verifyOK: false,
			metrics:  agent.RunMetrics{FormatViolations: 2},
			expected: []string{"paginate.go"},
			want:     FailureFormatViolation,
		},
		{
			name:     "wrong file edited",
			verifyOK: false,
			changed:  []string{"README.md"},
			expected: []string{"paginate.go"},
			want:     FailureWrongFile,
		},
		{
			name:     "no expected file touched",
			verifyOK: false,
			changed:  nil,
			expected: []string{"paginate.go"},
			want:     FailureWrongFile,
		},
		{
			name:     "provider connection error with 0 steps",
			verifyOK: false,
			runErr:   errors.New("connect wuji core: socket not found"),
			expected: []string{"paginate.go"},
			want:     FailureProviderError,
		},
		{
			name:     "right file edited but verify failed",
			verifyOK: false,
			changed:  []string{"paginate.go"},
			expected: []string{"paginate.go"},
			want:     FailureVerify,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyFailure(tc.verifyOK, tc.runErr, tc.metrics, tc.changed, tc.expected)
			if got != tc.want {
				t.Fatalf("ClassifyFailure = %q, want %q", got, tc.want)
			}
		})
	}
}

type scriptedBenchProvider struct {
	id      string
	scripts map[string][]provider.CompletionResponse
	counts  map[string]int
}

func (p *scriptedBenchProvider) ID() string   { return p.id }
func (p *scriptedBenchProvider) Type() string { return "dummy" }
func (p *scriptedBenchProvider) Complete(_ context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	goal := ""
	for _, m := range req.Messages {
		if m.Role == provider.RoleUser {
			goal = m.Content
			break
		}
	}
	for key, seq := range p.scripts {
		if strings.Contains(goal, key) {
			idx := p.counts[key]
			p.counts[key] = idx + 1
			if idx < len(seq) {
				r := seq[idx]
				return &r, nil
			}
			return &provider.CompletionResponse{Content: "done"}, nil
		}
	}
	return &provider.CompletionResponse{Content: "done"}, nil
}

func TestRunSuiteEndToEndWithMockProvider(t *testing.T) {
	p := &scriptedBenchProvider{
		id:     "mock",
		counts: map[string]int{},
		scripts: map[string][]provider.CompletionResponse{
			// Task 1: solves bugfix-off-by-one cleanly.
			"paginate.go": {
				{ToolCalls: []provider.ToolCall{{
					ID:   "c1",
					Name: "edit_file",
					Args: `{"path":"paginate.go","old_text":"start := page * pageSize","new_text":"start := (page - 1) * pageSize"}`,
				}}},
				{Content: "Fixed 1-indexed pagination offset in paginate.go."},
			},
			// Task 2: hits stuck loop on local_16gb.
			"merge.go": {
				{ToolCalls: []provider.ToolCall{{ID: "l1", Name: "shell", Args: `{"command":"exit 1"}`}}},
				{ToolCalls: []provider.ToolCall{{ID: "l2", Name: "shell", Args: `{"command":"exit 1"}`}}},
				{ToolCalls: []provider.ToolCall{{ID: "l3", Name: "shell", Args: `{"command":"exit 1"}`}}},
			},
		},
	}
	providers := provider.NewStaticRegistry("mock", map[string]provider.Provider{"mock": p})

	report, err := RunSuite(context.Background(), RunOptions{
		Providers:   providers,
		ProviderID:  "mock",
		ProfileTier: taijicfg.ModelProfileLocal16GB,
		TaskIDs:     []string{"bugfix-off-by-one", "bugfix-nil-deref"},
		TaskTimeout: 30 * time.Second,
		MaxSteps:    8,
	})
	if err != nil {
		t.Fatalf("RunSuite failed: %v", err)
	}
	if report.Total != 2 || report.Passed != 1 {
		t.Fatalf("expected 1/2 passed, got %+v", report)
	}
	if report.PassRate != 0.5 {
		t.Fatalf("expected pass rate 0.5, got %v", report.PassRate)
	}
	if report.Results[0].Steps != 2 {
		t.Fatalf("expected actual loop step count 2 for task 1 (not message count), got %d", report.Results[0].Steps)
	}
	if report.FailureCounts[FailureLoop] != 1 {
		t.Fatalf("expected 1 loop failure, got %+v", report.FailureCounts)
	}
	table := report.FormatTable()
	if !strings.Contains(table, "bugfix-off-by-one") || !strings.Contains(table, "loop") {
		t.Fatalf("unexpected report table:\n%s", table)
	}
	raw, err := json.Marshal(report)
	if err != nil || !strings.Contains(string(raw), `"pass_rate":0.5`) {
		t.Fatalf("unexpected report JSON: err=%v json=%s", err, string(raw))
	}
}
