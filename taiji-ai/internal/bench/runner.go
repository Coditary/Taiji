package bench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

// FailureMode classifies why a benchmark task did not pass.
type FailureMode string

const (
	FailureNone            FailureMode = "pass"
	FailureWrongFile       FailureMode = "wrong_file"
	FailureFormatViolation FailureMode = "format_violation"
	FailureTimeout         FailureMode = "timeout"
	FailureLoop            FailureMode = "loop"
	FailureVerify          FailureMode = "verify_failed"
	FailureProviderError   FailureMode = "provider_error"
)

// RunOptions configures a benchmark suite run.
type RunOptions struct {
	BaseConfig  *taijicfg.Config
	Providers   *provider.Registry
	ProviderID  string
	Model       string
	ProfileTier taijicfg.ModelProfileTier
	Suite       string   // default | hard | brutal | brutal-harness | brutal-systems | all
	TaskIDs     []string // empty = all tasks in selected suite
	TaskTimeout time.Duration
	MaxSteps    int
	Trace       bool
}

// TraceEntry records a single tool invocation observed during a benchmark task.
type TraceEntry struct {
	Step       int    `json:"step"`
	Tool       string `json:"tool"`
	Args       string `json:"args,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	ObsPreview string `json:"obs_preview,omitempty"`
}

// TaskResult captures outcome metrics for a single benchmark task.
type TaskResult struct {
	TaskID           string       `json:"task_id"`
	Category         string       `json:"category"`
	Passed           bool         `json:"passed"`
	FailureMode      FailureMode  `json:"failure_mode"`
	WallClockMs      int64        `json:"wall_clock_ms"`
	Steps               int          `json:"steps"`
	Turns               int          `json:"turns,omitempty"`
	CachedInputTokens   int          `json:"cached_input_tokens,omitempty"`
	UncachedInputTokens int          `json:"uncached_input_tokens,omitempty"`
	OutputTokens        int          `json:"output_tokens,omitempty"`
	EstimatedCostUSD    float64      `json:"estimated_cost_usd,omitempty"`
	EditAttempts        int          `json:"edit_attempts,omitempty"`
	EditMatchFailures   int          `json:"edit_match_failures,omitempty"`
	FormatViolations    int          `json:"format_violations,omitempty"`
	StuckLoops       int          `json:"stuck_loops,omitempty"`
	Timeouts         int          `json:"timeouts,omitempty"`
	Compactions      int          `json:"compactions,omitempty"`
	ChangedFiles     []string     `json:"changed_files,omitempty"`
	Error            string       `json:"error,omitempty"`
	VerifyOutput     string       `json:"verify_output,omitempty"`
	Trace            []TraceEntry `json:"trace,omitempty"`
}

// Report aggregates results across the benchmark suite.
type Report struct {
	ProviderID       string              `json:"provider_id"`
	Model            string              `json:"model,omitempty"`
	ProfileTier      string              `json:"profile_tier"`
	Total            int                 `json:"total"`
	Passed           int                 `json:"passed"`
	PassRate         float64             `json:"pass_rate"`
	TotalWallClockMs         int64               `json:"total_wall_clock_ms"`
	TotalCachedInputTokens   int                 `json:"total_cached_input_tokens,omitempty"`
	TotalUncachedInputTokens int                 `json:"total_uncached_input_tokens,omitempty"`
	TotalOutputTokens        int                 `json:"total_output_tokens,omitempty"`
	TotalEstimatedCostUSD    float64             `json:"total_estimated_cost_usd,omitempty"`
	MedianTurns              float64             `json:"median_turns,omitempty"`
	FailureCounts            map[FailureMode]int `json:"failure_counts"`
	Results          []TaskResult        `json:"results"`
}

// PrepareTaskWorkspace writes the task fixture files into an isolated temporary
// git repository with an initial commit so git status/diff cleanly tracks edits.
func PrepareTaskWorkspace(task Task) (string, func(), error) {
	dir, err := os.MkdirTemp("", "taiji-bench-"+task.ID+"-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }

	for rel, content := range task.Files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			cleanup()
			return "", nil, err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			cleanup()
			return "", nil, err
		}
	}

	if err := runGit(dir, "init"); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("git init: %w", err)
	}
	if err := runGit(dir, "add", "-A"); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("git add: %w", err)
	}
	if err := runGit(dir, "-c", "user.name=taiji-bench", "-c", "user.email=bench@taiji.local", "commit", "-q", "-m", "initial fixture"); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("git commit: %w", err)
	}
	return dir, cleanup, nil
}

func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ApplyHiddenFiles writes hidden grading files into dir right before final verification.
// It must only be called after the agent finishes and after changedFilesInRepo is recorded.
func ApplyHiddenFiles(dir string, hidden map[string]string) error {
	for rel, content := range hidden {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// RunVerification executes a task's deterministic verification command in dir.
func RunVerification(ctx context.Context, dir, verifyCmd string, timeout time.Duration) (bool, string) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "sh", "-c", verifyCmd)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := strings.TrimSpace(tools.StripANSI(buf.String()))
	if err != nil {
		if out == "" {
			out = err.Error()
		}
		return false, out
	}
	return true, out
}

func changedFilesInRepo(dir string) []string {
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = strings.TrimSpace(path[idx+4:])
		}
		if path != "" {
			files = append(files, filepath.ToSlash(path))
		}
	}
	sort.Strings(files)
	return files
}

// ClassifyFailure deterministically attributes a benchmark outcome to a standard failure mode.
func ClassifyFailure(verifyOK bool, runErr error, metrics agent.RunMetrics, changedFiles, expectedFiles []string) FailureMode {
	if verifyOK {
		return FailureNone
	}
	if errors.Is(runErr, context.DeadlineExceeded) || metrics.Timeouts > 0 {
		return FailureTimeout
	}
	if runErr != nil {
		msg := strings.ToLower(runErr.Error())
		if strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "timeout") {
			return FailureTimeout
		}
		if errors.Is(runErr, agent.ErrStuckLoop) || strings.Contains(msg, "max steps") {
			return FailureLoop
		}
	}
	if metrics.StuckLoops > 0 {
		return FailureLoop
	}
	if metrics.FormatViolations > 0 {
		return FailureFormatViolation
	}
	if runErr != nil && metrics.Steps == 0 && len(changedFiles) == 0 {
		return FailureProviderError
	}
	if !touchedExpectedFile(changedFiles, expectedFiles) {
		return FailureWrongFile
	}
	return FailureVerify
}

func touchedExpectedFile(changed, expected []string) bool {
	if len(changed) == 0 || len(expected) == 0 {
		return false
	}
	expSet := make(map[string]bool, len(expected))
	for _, f := range expected {
		expSet[filepath.ToSlash(strings.TrimSpace(f))] = true
	}
	for _, c := range changed {
		if expSet[filepath.ToSlash(strings.TrimSpace(c))] {
			return true
		}
	}
	return false
}

// SelectTasks filters DefaultTasks by ID (preserving order). Empty ids returns all 10.
func SelectTasks(ids []string) ([]Task, error) {
	return SelectSuiteTasks("default", ids)
}

// SelectSuiteTasks selects tasks from suite ("default", "hard", "brutal",
// "brutal-harness", "brutal-systems", or "all"), optionally filtered by explicit
// task IDs (which are resolved across all known tasks).
func SelectSuiteTasks(suite string, ids []string) ([]Task, error) {
	var pool []Task
	switch strings.ToLower(strings.TrimSpace(suite)) {
	case "", "default":
		pool = DefaultTasks()
	case "hard":
		pool = HardTasks()
	case "brutal-harness":
		pool = BrutalHarnessTasks()
	case "brutal-systems":
		pool = BrutalSystemsTasks()
	case "brutal":
		pool = BrutalTasks()
	case "all":
		pool = AllTasks()
	default:
		return nil, fmt.Errorf("unknown benchmark suite %q (want default, hard, brutal, brutal-harness, brutal-systems, or all)", suite)
	}
	if len(ids) == 0 {
		return pool, nil
	}
	all := AllTasks()
	byID := make(map[string]Task, len(all))
	for _, t := range all {
		byID[t.ID] = t
	}
	selected := make([]Task, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		t, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown benchmark task %q", id)
		}
		selected = append(selected, t)
	}
	return selected, nil
}

// RunSuite executes the selected benchmark tasks sequentially in isolated temporary git
// workspaces and logs pass rate, wall-clock time, and failure modes.
func RunSuite(ctx context.Context, opts RunOptions) (*Report, error) {
	if opts.Providers == nil {
		return nil, fmt.Errorf("providers registry is required")
	}
	tasks, err := SelectSuiteTasks(opts.Suite, opts.TaskIDs)
	if err != nil {
		return nil, err
	}
	timeout := opts.TaskTimeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	maxSteps := opts.MaxSteps
	if maxSteps <= 0 {
		switch strings.ToLower(strings.TrimSpace(opts.Suite)) {
		case "brutal", "brutal-harness", "brutal-systems", "all":
			maxSteps = 40
		case "hard":
			maxSteps = 25
		default:
			maxSteps = 15
		}
	}
	tier := opts.ProfileTier
	if tier == "" {
		tier = taijicfg.ModelProfileAuto
	}

	origWD, _ := os.Getwd()
	defer func() {
		if origWD != "" {
			_ = os.Chdir(origWD)
		}
		builtin.SetWorkspaceRootsForTest(".", "")
	}()

	report := &Report{
		ProviderID:    opts.ProviderID,
		Model:         opts.Model,
		ProfileTier:   string(tier),
		Total:         len(tasks),
		FailureCounts: make(map[FailureMode]int),
		Results:       make([]TaskResult, 0, len(tasks)),
	}

	for _, task := range tasks {
		res := runSingleTask(ctx, task, opts, tier, timeout, maxSteps)
		report.Results = append(report.Results, res)
		report.TotalWallClockMs += res.WallClockMs
		report.TotalCachedInputTokens += res.CachedInputTokens
		report.TotalUncachedInputTokens += res.UncachedInputTokens
		report.TotalOutputTokens += res.OutputTokens
		report.TotalEstimatedCostUSD += res.EstimatedCostUSD
		if res.Passed {
			report.Passed++
		} else {
			report.FailureCounts[res.FailureMode]++
		}
	}
	report.MedianTurns = computeMedianTurns(report.Results)
	if report.Total > 0 {
		report.PassRate = float64(report.Passed) / float64(report.Total)
	}
	return report, nil
}

func computeMedianTurns(results []TaskResult) float64 {
	if len(results) == 0 {
		return 0
	}
	vals := make([]int, 0, len(results))
	for _, r := range results {
		t := r.Turns
		if t == 0 {
			t = r.Steps
		}
		vals = append(vals, t)
	}
	sort.Ints(vals)
	mid := len(vals) / 2
	if len(vals)%2 == 1 {
		return float64(vals[mid])
	}
	return float64(vals[mid-1]+vals[mid]) / 2.0
}

func runSingleTask(ctx context.Context, task Task, opts RunOptions, tier taijicfg.ModelProfileTier, timeout time.Duration, maxSteps int) TaskResult {
	start := time.Now()
	dir, cleanup, err := PrepareTaskWorkspace(task)
	if err != nil {
		return TaskResult{
			TaskID:      task.ID,
			Category:    task.Category,
			FailureMode: FailureVerify,
			WallClockMs: time.Since(start).Milliseconds(),
			Error:       err.Error(),
		}
	}
	defer cleanup()

	if err := os.Chdir(dir); err != nil {
		return TaskResult{
			TaskID:      task.ID,
			Category:    task.Category,
			FailureMode: FailureVerify,
			WallClockMs: time.Since(start).Milliseconds(),
			Error:       err.Error(),
		}
	}
	builtin.SetWorkspaceRootsForTest(dir, dir)

	reg := tools.NewRegistry()
	builtin.Register(reg)

	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     maxSteps,
			ModelProfile: string(tier),
		},
	}
	if opts.BaseConfig != nil {
		cfg.Providers = opts.BaseConfig.Providers
		cfg.DefaultProvider = opts.BaseConfig.DefaultProvider
		cfg.Tools = opts.BaseConfig.Tools
	}

	taskCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var trace []TraceEntry
	var eventHandler func(events.Event)
	if opts.Trace {
		eventHandler = func(ev events.Event) {
			if ev.ToolName == "turn_route" {
				return
			}
			switch ev.Type {
			case events.TypeToolCall:
				args := strings.TrimSpace(ev.Args)
				if len(args) > 160 {
					args = args[:160] + "..."
				}
				trace = append(trace, TraceEntry{
					Step: ev.Step,
					Tool: ev.ToolName,
					Args: args,
				})
			case events.TypeObservation:
				obs := strings.TrimSpace(ev.Text)
				obs = strings.ReplaceAll(obs, "\n", " | ")
				if len(obs) > 200 {
					obs = obs[:200] + "..."
				}
				if len(trace) > 0 && trace[len(trace)-1].Tool == ev.ToolName && trace[len(trace)-1].ObsPreview == "" {
					trace[len(trace)-1].DurationMs = ev.DurationMs
					trace[len(trace)-1].ObsPreview = obs
				}
			}
		}
	}

	runRes, runErr := agent.Run(taskCtx, agent.RunRequest{
		Goal:         task.Prompt,
		ProviderID:   opts.ProviderID,
		Model:        opts.Model,
		ModelProfile: string(tier),
		Providers:    opts.Providers,
		Tools:        reg,
		Config:       cfg,
		WorkDir:      dir,
		EventHandler: eventHandler,
	})

	var metrics agent.RunMetrics
	steps := 0
	if runRes != nil {
		metrics = runRes.Metrics
		steps = metrics.Steps
		if steps == 0 {
			steps = runRes.Steps
		}
	}

	changed := changedFilesInRepo(dir)
	var verifyOK bool
	var verifyOut string
	if err := ApplyHiddenFiles(dir, task.HiddenFiles); err != nil {
		verifyOK = false
		verifyOut = fmt.Sprintf("apply hidden grading files: %v", err)
	} else {
		verifyTimeout := task.VerifyTimeout
		if verifyTimeout <= 0 {
			verifyTimeout = 45 * time.Second
		}
		verifyOK, verifyOut = RunVerification(ctx, dir, task.VerifyCmd, verifyTimeout)
	}
	mode := ClassifyFailure(verifyOK, runErr, metrics, changed, task.ExpectedFiles)

	tr := TaskResult{
		TaskID:           task.ID,
		Category:         task.Category,
		Passed:           mode == FailureNone,
		FailureMode:      mode,
		WallClockMs:      time.Since(start).Milliseconds(),
		Steps:               steps,
		Turns:               metrics.Turns,
		CachedInputTokens:   metrics.CachedInputTokens,
		UncachedInputTokens: metrics.UncachedInputTokens,
		OutputTokens:        metrics.OutputTokens,
		EstimatedCostUSD:    metrics.EstimatedCostUSD,
		EditAttempts:        metrics.EditAttempts,
		EditMatchFailures:   metrics.EditMatchFailures,
		FormatViolations:    metrics.FormatViolations,
		StuckLoops:       metrics.StuckLoops,
		Timeouts:         metrics.Timeouts,
		Compactions:      metrics.Compactions,
		ChangedFiles:     changed,
		VerifyOutput:     verifyOut,
		Trace:            trace,
	}
	if runErr != nil {
		tr.Error = runErr.Error()
	}
	return tr
}

// FormatTable renders a concise human-readable benchmark report.
func (r *Report) FormatTable() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Taiji Benchmark Report (provider=%s profile=%s)\n", r.ProviderID, r.ProfileTier)
	fmt.Fprintf(&b, "%-30s %-16s %-16s %8s %5s\n", "TASK", "CATEGORY", "RESULT", "TIME(ms)", "STEPS")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 81))
	for _, res := range r.Results {
		fmt.Fprintf(&b, "%-30s %-16s %-16s %8d %5d\n",
			res.TaskID, res.Category, res.FailureMode, res.WallClockMs, res.Steps)
	}
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 81))
	fmt.Fprintf(&b, "Pass rate: %d/%d (%.1f%%) | Median turns: %.1f | Total wall-clock: %dms\n",
		r.Passed, r.Total, r.PassRate*100, r.MedianTurns, r.TotalWallClockMs)
	if r.TotalCachedInputTokens > 0 || r.TotalUncachedInputTokens > 0 || r.TotalOutputTokens > 0 || r.TotalEstimatedCostUSD > 0 {
		fmt.Fprintf(&b, "Tokens: cached_in=%d uncached_in=%d out=%d | Cost: $%.4f\n",
			r.TotalCachedInputTokens, r.TotalUncachedInputTokens, r.TotalOutputTokens, r.TotalEstimatedCostUSD)
	}
	if len(r.FailureCounts) > 0 {
		keys := make([]string, 0, len(r.FailureCounts))
		for k := range r.FailureCounts {
			keys = append(keys, string(k))
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%d", k, r.FailureCounts[FailureMode(k)]))
		}
		fmt.Fprintf(&b, "Failure modes: %s\n", strings.Join(parts, ", "))
	}
	for _, res := range r.Results {
		if !res.Passed && strings.TrimSpace(res.Error) != "" {
			fmt.Fprintf(&b, "  [%s] %s\n", res.TaskID, strings.TrimSpace(res.Error))
		}
	}
	return b.String()
}
