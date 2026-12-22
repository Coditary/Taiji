package bench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
)

func TestBrutalSuitesCountsAndSelection(t *testing.T) {
	harness := BrutalHarnessTasks()
	if len(harness) != 4 {
		t.Fatalf("expected 4 brutal-harness tasks, got %d", len(harness))
	}
	systems := BrutalSystemsTasks()
	if len(systems) != 4 {
		t.Fatalf("expected 4 brutal-systems tasks, got %d", len(systems))
	}
	brutal := BrutalTasks()
	if len(brutal) != 8 {
		t.Fatalf("expected 8 brutal tasks, got %d", len(brutal))
	}
	all := AllTasks()
	if len(all) != 24 {
		t.Fatalf("expected 24 total tasks (10 default + 6 hard + 8 brutal), got %d", len(all))
	}

	seen := make(map[string]bool, len(all))
	for _, task := range all {
		if seen[task.ID] {
			t.Fatalf("duplicate task id %q", task.ID)
		}
		seen[task.ID] = true
	}

	for _, tc := range []struct {
		suite string
		want  int
	}{
		{"default", 10},
		{"hard", 6},
		{"brutal-harness", 4},
		{"brutal-systems", 4},
		{"brutal", 8},
		{"all", 24},
	} {
		sel, err := SelectSuiteTasks(tc.suite, nil)
		if err != nil {
			t.Fatalf("SelectSuiteTasks(%q) unexpected err: %v", tc.suite, err)
		}
		if len(sel) != tc.want {
			t.Fatalf("SelectSuiteTasks(%q) = %d tasks, want %d", tc.suite, len(sel), tc.want)
		}
	}
}

func TestHiddenFilesAreExcludedFromWorkspaceAndUsedInGrading(t *testing.T) {
	task := Task{
		ID:            "hidden-check",
		Category:      "test",
		Prompt:        "Fix paginate.go",
		VerifyCmd:     "go test -v ./...",
		ExpectedFiles: []string{"paginate.go"},
		Files: map[string]string{
			"go.mod":      "module example.com/bench/hidden\n\ngo 1.22\n",
			"paginate.go": "package hidden\n\nfunc Add(a, b int) int { return a + b }\n",
			"visible_test.go": `package hidden
import "testing"
func TestVisible(t *testing.T) {
	if Add(1, 2) != 3 { t.Fatal("bad") }
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_grading_test.go": `package hidden
import "testing"
func TestHiddenEdge(t *testing.T) {
	if Add(2, 2) != 5 { t.Fatal("hidden edge failed") }
}
`,
		},
	}

	dir, cleanup, err := PrepareTaskWorkspace(task)
	if err != nil {
		t.Fatalf("PrepareTaskWorkspace failed: %v", err)
	}
	defer cleanup()

	// Hidden test must NOT exist in agent workspace initially.
	if _, err := os.Stat(filepath.Join(dir, "hidden_grading_test.go")); !os.IsNotExist(err) {
		t.Fatalf("expected hidden test file to be absent from workspace, err=%v", err)
	}

	// Visible tests pass before hidden files are injected.
	ok, out := RunVerification(context.Background(), dir, task.VerifyCmd, 15*time.Second)
	if !ok {
		t.Fatalf("expected visible test to pass before hidden injection, got:\n%s", out)
	}

	// Inject hidden files for final grading; now verification must fail.
	if err := ApplyHiddenFiles(dir, task.HiddenFiles); err != nil {
		t.Fatalf("ApplyHiddenFiles failed: %v", err)
	}
	ok, out = RunVerification(context.Background(), dir, task.VerifyCmd, 15*time.Second)
	if ok {
		t.Fatalf("expected verification to fail after hidden test injection, got:\n%s", out)
	}
	if !strings.Contains(out, "TestHiddenEdge") {
		t.Fatalf("expected hidden test failure in output, got:\n%s", out)
	}
}

func TestRunSuiteHiddenTestsRejectCheatingAgent(t *testing.T) {
	// Verify that RunSuite does not expose HiddenFiles to the agent and does not
	// include hidden files in ChangedFiles, while still failing grading if hidden tests fail.
	p := &scriptedBenchProvider{
		id:     "mock",
		counts: map[string]int{},
		scripts: map[string][]provider.CompletionResponse{
			"brutal-perf-regression": {
				{Content: "Looks fine already, all tests pass!"},
			},
		},
	}
	providers := provider.NewStaticRegistry("mock", map[string]provider.Provider{"mock": p})

	report, err := RunSuite(context.Background(), RunOptions{
		Providers:   providers,
		ProviderID:  "mock",
		ProfileTier: taijicfg.ModelProfileLocal16GB,
		TaskIDs:     []string{"brutal-perf-regression"},
		TaskTimeout: 30 * time.Second,
		MaxSteps:    4,
	})
	if err != nil {
		t.Fatalf("RunSuite failed: %v", err)
	}
	if len(report.Results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(report.Results))
	}
	res := report.Results[0]
	if res.Passed {
		t.Fatalf("expected brutal-perf-regression to fail grading when untouched, got pass")
	}
	for _, f := range res.ChangedFiles {
		if strings.Contains(f, "hidden") {
			t.Fatalf("hidden grading file leaked into ChangedFiles: %v", res.ChangedFiles)
		}
	}
}

func TestBrutalTasksStructureAndFailBeforeFix(t *testing.T) {
	for _, task := range BrutalTasks() {
		task := task
		t.Run(task.ID, func(t *testing.T) {
			if task.ID == "" || task.Prompt == "" || task.VerifyCmd == "" || len(task.ExpectedFiles) == 0 {
				t.Fatalf("incomplete brutal task definition: %+v", task)
			}
			if len(task.HiddenFiles) == 0 {
				t.Fatalf("brutal task %q must define HiddenFiles for anti-overfitting grading", task.ID)
			}

			// Structural checks for harness-stressing Tier 1 tasks.
			switch task.ID {
			case "brutal-heisenbug-hunt":
				totalLines := 0
				for name, content := range task.Files {
					if strings.HasSuffix(name, ".go") {
						totalLines += strings.Count(content, "\n")
					}
				}
				if totalLines < 1500 {
					t.Fatalf("brutal-heisenbug-hunt should have >=1500 lines of Go code, got %d", totalLines)
				}
			case "brutal-cross-pkg-refactor":
				goFiles := 0
				internalPkgs := map[string]bool{}
				for name := range task.Files {
					if strings.HasSuffix(name, ".go") {
						goFiles++
					}
					if strings.HasPrefix(name, "internal/") {
						parts := strings.Split(name, "/")
						if len(parts) >= 3 {
							internalPkgs[parts[1]] = true
						}
					}
				}
				if goFiles < 25 {
					t.Fatalf("brutal-cross-pkg-refactor should have >=25 Go files, got %d", goFiles)
				}
				if len(internalPkgs) < 6 {
					t.Fatalf("brutal-cross-pkg-refactor should have >=6 internal packages, got %d (%v)", len(internalPkgs), internalPkgs)
				}
			}

			dir, cleanup, err := PrepareTaskWorkspace(task)
			if err != nil {
				t.Fatalf("PrepareTaskWorkspace failed: %v", err)
			}
			defer cleanup()

			// Confirm hidden files are NOT in workspace before ApplyHiddenFiles.
			for rel := range task.HiddenFiles {
				if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
					t.Fatalf("hidden file %q leaked into initial workspace", rel)
				}
			}

			// Confirm visible workspace compiles cleanly.
			_, visOut := RunVerification(context.Background(), dir, "go test -run=^$ ./...", 30*time.Second)
			if strings.Contains(visOut, "[build failed]") || strings.Contains(visOut, "FAIL\t") {
				t.Fatalf("visible fixture for %q failed to compile:\n%s", task.ID, visOut)
			}

			// Apply hidden files and confirm full grading compiles cleanly AND fails before fix.
			if err := ApplyHiddenFiles(dir, task.HiddenFiles); err != nil {
				t.Fatalf("ApplyHiddenFiles failed: %v", err)
			}
			ok, out := RunVerification(context.Background(), dir, task.VerifyCmd, 60*time.Second)
			if ok {
				t.Fatalf("expected brutal task %q to FAIL verification before fix, but passed:\n%s", task.ID, out)
			}
			if strings.Contains(out, "[build failed]") {
				t.Fatalf("expected brutal task %q (with hidden tests) to compile cleanly before fix, got build failure:\n%s", task.ID, out)
			}
		})
	}
}
