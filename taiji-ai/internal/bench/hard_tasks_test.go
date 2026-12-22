package bench

import (
	"context"
	"strings"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
)

func TestHardTasksAre6AndFailBeforeFix(t *testing.T) {
	hard := HardTasks()
	if len(hard) != 6 {
		t.Fatalf("expected 6 hard tasks, got %d", len(hard))
	}
	all := AllTasks()
	if len(all) != 24 {
		t.Fatalf("expected 24 total tasks, got %d", len(all))
	}
	seen := make(map[string]bool, len(all))
	for _, task := range all {
		if seen[task.ID] {
			t.Fatalf("duplicate task id %q", task.ID)
		}
		seen[task.ID] = true
	}

	if _, err := SelectSuiteTasks("bogus", nil); err == nil {
		t.Fatal("expected error for unknown suite")
	}
	if sel, err := SelectSuiteTasks("hard", nil); err != nil || len(sel) != 6 {
		t.Fatalf("SelectSuiteTasks(hard) = %d, err=%v", len(sel), err)
	}
	if sel, err := SelectSuiteTasks("default", []string{"hard-dag-scheduler"}); err != nil || len(sel) != 1 || sel[0].ID != "hard-dag-scheduler" {
		t.Fatalf("explicit task ID selection across suites failed: %+v err=%v", sel, err)
	}

	for _, task := range hard {
		task := task
		t.Run(task.ID, func(t *testing.T) {
			dir, cleanup, err := PrepareTaskWorkspace(task)
			if err != nil {
				t.Fatalf("PrepareTaskWorkspace failed: %v", err)
			}
			defer cleanup()

			// Run without -race for fast fixture sanity check; full VerifyCmd runs in live bench.
			ok, out := RunVerification(context.Background(), dir, "go test ./...", 15*time.Second)
			if ok {
				t.Fatalf("expected hard task %q to FAIL before fix, but go test passed:\n%s", task.ID, out)
			}
			if strings.Contains(out, "[build failed]") {
				t.Fatalf("expected hard task %q fixture to compile cleanly before fix, got build failure:\n%s", task.ID, out)
			}
		})
	}
}

func TestRunSuiteTraceCapturesToolCalls(t *testing.T) {
	p := &scriptedBenchProvider{
		id:     "mock",
		counts: map[string]int{},
		scripts: map[string][]provider.CompletionResponse{
			"paginate.go": {
				{ToolCalls: []provider.ToolCall{{
					ID:   "c1",
					Name: "edit_file",
					Args: `{"path":"paginate.go","old_text":"start := page * pageSize","new_text":"start := (page - 1) * pageSize"}`,
				}}},
				{Content: "Fixed."},
			},
		},
	}
	providers := provider.NewStaticRegistry("mock", map[string]provider.Provider{"mock": p})

	report, err := RunSuite(context.Background(), RunOptions{
		Providers:   providers,
		ProviderID:  "mock",
		ProfileTier: taijicfg.ModelProfileLocal16GB,
		TaskIDs:     []string{"bugfix-off-by-one"},
		TaskTimeout: 30 * time.Second,
		MaxSteps:    8,
		Trace:       true,
	})
	if err != nil {
		t.Fatalf("RunSuite failed: %v", err)
	}
	if len(report.Results) != 1 || !report.Results[0].Passed {
		t.Fatalf("expected pass, got %+v", report.Results)
	}
	if len(report.Results[0].Trace) != 1 || report.Results[0].Trace[0].Tool != "edit_file" {
		t.Fatalf("expected 1 traced edit_file call, got %+v", report.Results[0].Trace)
	}
}
