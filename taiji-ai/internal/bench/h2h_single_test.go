package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

type h2hTaskSpec struct {
	ID          string            `json:"id"`
	Category    string            `json:"category"`
	Prompt      string            `json:"prompt"`
	Files       map[string]string `json:"files"`
	HiddenFiles map[string]string `json:"hidden_files"`
	VerifyCmd   string            `json:"verify_cmd"`
}

type h2hSingleResult struct {
	TaskID              string `json:"task_id"`
	Category            string `json:"category"`
	Passed              bool   `json:"passed"`
	TimedOut            bool   `json:"timed_out"`
	WallClockMs         int64  `json:"wall_clock_ms"`
	GoDiagnosticsMs     int64  `json:"go_diagnostics_ms"`
	Turns               int    `json:"turns"`
	Steps               int    `json:"steps"`
	CachedInputTokens   int    `json:"cached_input_tokens"`
	UncachedInputTokens int    `json:"uncached_input_tokens"`
	OutputTokens        int    `json:"output_tokens"`
	EditAttempts        int    `json:"edit_attempts"`
	EditMatchFailures   int    `json:"edit_match_failures"`
	FormatViolations    int    `json:"format_violations"`
	Error               string `json:"error,omitempty"`
	VerifyTail          string `json:"verify_tail"`
}

func h2hSingleInitGit(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=h2h", "-c", "user.email=h2h@local", "commit", "-q", "-m", "fixture"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
}

type debugProvider struct {
	inner provider.Provider
	start time.Time
}

func (d *debugProvider) ID() string   { return d.inner.ID() }
func (d *debugProvider) Type() string { return d.inner.Type() }
func (d *debugProvider) Complete(ctx context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	t0 := time.Now()
	resp, err := d.inner.Complete(ctx, req)
	dt := time.Since(t0).Seconds()
	if err != nil {
		fmt.Printf("    [llm +%.1fs dt=%.1fs tc=%q mt=%d temp=%.2f] ERR: %v\n", time.Since(d.start).Seconds(), dt, req.ToolChoice, req.MaxTokens, req.Temperature, err)
		return resp, err
	}
	tcNames := make([]string, 0, len(resp.ToolCalls))
	for _, tc := range resp.ToolCalls {
		tcNames = append(tcNames, fmt.Sprintf("%s(%d)", tc.Name, len(tc.Args)))
	}
	fmt.Printf("    [llm +%.1fs dt=%.1fs tc=%q mt=%d temp=%.2f] finish=%s in=%d(c=%d) out=%d clen=%d tlen=%d calls=%v\n",
		time.Since(d.start).Seconds(), dt, req.ToolChoice, req.MaxTokens, req.Temperature,
		resp.FinishReason, resp.Usage.InputTokens, resp.Usage.CachedInputTokens, resp.Usage.OutputTokens,
		len(resp.Content), len(resp.ThinkingBlocks), tcNames)
	return resp, nil
}

func TestH2HSingle(t *testing.T) {
	tasksPath := os.Getenv("H2H_TASKS_JSON")
	onlyEnv := strings.TrimSpace(os.Getenv("H2H_ONLY"))
	if tasksPath == "" || onlyEnv == "" {
		t.Skip("H2H_TASKS_JSON / H2H_ONLY not set")
	}
	outPath := os.Getenv("H2H_OUT_JSON")
	tracesDir := os.Getenv("H2H_TRACES_DIR")
	think := os.Getenv("H2H_THINK")
	var temp float64
	if ts := strings.TrimSpace(os.Getenv("H2H_TEMP")); ts != "" {
		if v, err := strconv.ParseFloat(ts, 64); err == nil {
			temp = v
		}
	}
	maxTokens := 4096
	if mt := strings.TrimSpace(os.Getenv("H2H_MAX_TOKENS")); mt != "" {
		if v, err := strconv.Atoi(mt); err == nil && v >= 0 {
			maxTokens = v
		}
	}
	model := os.Getenv("H2H_MODEL")
	if model == "" {
		model = "gemma4:26b-128k-nothink"
	}
	raw, err := os.ReadFile(tasksPath)
	if err != nil {
		t.Fatal(err)
	}
	var allTasks []h2hTaskSpec
	if err := json.Unmarshal(raw, &allTasks); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, id := range strings.Split(onlyEnv, ",") {
		if s := strings.TrimSpace(id); s != "" {
			want[s] = true
		}
	}
	var tasks []h2hTaskSpec
	for _, tk := range allTasks {
		if want[tk.ID] {
			tasks = append(tasks, tk)
		}
	}
	if len(tasks) == 0 {
		t.Fatalf("no tasks matched H2H_ONLY=%q", onlyEnv)
	}
	if tracesDir != "" {
		_ = os.MkdirAll(tracesDir, 0o755)
	}

	origWD, _ := os.Getwd()
	defer func() {
		if origWD != "" {
			_ = os.Chdir(origWD)
		}
		builtin.SetWorkspaceRootsForTest(".", "")
	}()

	results := make([]h2hSingleResult, 0, len(tasks))
	for i, tk := range tasks {
		fmt.Printf("[h2h %d/%d] %s (model=%s think=%q) ...\n", i+1, len(tasks), tk.ID, model, think)
		dir, err := os.MkdirTemp("", "taiji-h2h-"+tk.ID+"-")
		if err != nil {
			t.Fatal(err)
		}
		h2hSingleInitGit(t, dir, tk.Files)
		_ = os.Chdir(dir)
		builtin.SetWorkspaceRootsForTest(dir, dir)
		builtin.ResetGoDiagnosticsDuration()

		reg := tools.NewRegistry()
		builtin.Register(reg)

		cfg := &taijicfg.Config{
			Root: dir,
			Agent: taijicfg.AgentConfig{
				MaxSteps:     30,
				ModelProfile: string(taijicfg.ModelProfileFrontierChat),
			},
			DefaultProvider: "ollama",
			Providers: map[string]taijicfg.ProviderConfig{
				"ollama": {
					Type:        "openai",
					BaseURL:     "http://127.0.0.1:11434/v1",
					APIKey:      "ollama",
					Model:       model,
					Temperature: temp,
					MaxTokens:   maxTokens,
				},
			},
		}
		providers, err := provider.NewRegistry(context.Background(), cfg, false)
		if err != nil {
			_ = os.RemoveAll(dir)
			t.Fatalf("provider registry: %v", err)
		}

		var trace []map[string]any
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		start := time.Now()
		baseProv, _ := providers.Get("ollama")
		dbgProv := &debugProvider{inner: baseProv, start: start}
		dbgRegistry := provider.NewStaticRegistry("ollama", map[string]provider.Provider{"ollama": dbgProv})
		res, runErr := agent.Run(ctx, agent.RunRequest{
			Goal:       tk.Prompt,
			ProviderID: "ollama",
			Model:      model,
			Think:      think,
			Providers:  dbgRegistry,
			Tools:      reg,
			Config:     cfg,
			WorkDir:    dir,
			EventHandler: func(ev events.Event) {
				if ev.Type == events.TypeStep {
					fmt.Printf("  [step %d] +%.1fs\n", ev.Step, time.Since(start).Seconds())
				}
				if ev.Type == events.TypeToolCall || ev.Type == events.TypeObservation || ev.Type == events.TypeError || ev.Type == events.TypeDone || ev.Type == events.TypeMessage {
					txt := ev.Text
					if len(txt) > 800 {
						txt = txt[:800] + "..."
					}
					trace = append(trace, map[string]any{
						"type":    string(ev.Type),
						"step":    ev.Step,
						"elapsed": time.Since(start).Seconds(),
						"tool":    ev.ToolName,
						"args":    ev.Args,
						"text":    txt,
					})
				}
			},
		})
		wallMs := time.Since(start).Milliseconds()
		goDiagMs := builtin.GoDiagnosticsDurationNs() / 1e6
		cancel()

		if tracesDir != "" {
			tb, _ := json.MarshalIndent(trace, "", "  ")
			_ = os.WriteFile(filepath.Join(tracesDir, tk.ID+".taiji.json"), tb, 0o644)
		}

		for rel, content := range tk.HiddenFiles {
			hp := filepath.Join(dir, rel)
			_ = os.MkdirAll(filepath.Dir(hp), 0o755)
			_ = os.WriteFile(hp, []byte(content), 0o644)
		}

		vctx, vcancel := context.WithTimeout(context.Background(), 45*time.Second)
		vcmd := exec.CommandContext(vctx, "sh", "-c", tk.VerifyCmd)
		vcmd.Dir = dir
		vout, verr := vcmd.CombinedOutput()
		vcancel()
		verifyTail := strings.TrimSpace(string(vout))
		if len(verifyTail) > 800 {
			verifyTail = verifyTail[len(verifyTail)-800:]
		}

		timedOut := runErr != nil && (ctx.Err() == context.DeadlineExceeded || strings.Contains(strings.ToLower(runErr.Error()), "deadline exceeded"))
		hr := h2hSingleResult{
			TaskID:          tk.ID,
			Category:        tk.Category,
			Passed:          verr == nil,
			TimedOut:        timedOut,
			WallClockMs:     wallMs,
			GoDiagnosticsMs: goDiagMs,
			VerifyTail:      verifyTail,
		}
		if res != nil {
			hr.Turns = res.Metrics.Turns
			hr.Steps = res.Metrics.Steps
			hr.CachedInputTokens = res.Metrics.CachedInputTokens
			hr.UncachedInputTokens = res.Metrics.UncachedInputTokens
			hr.OutputTokens = res.Metrics.OutputTokens
			hr.EditAttempts = res.Metrics.EditAttempts
			hr.EditMatchFailures = res.Metrics.EditMatchFailures
			hr.FormatViolations = res.Metrics.FormatViolations
		}
		if runErr != nil {
			hr.Error = runErr.Error()
		}
		results = append(results, hr)
		status := "FAIL"
		if hr.Passed {
			status = "PASS"
		} else if hr.TimedOut {
			status = "TIMEOUT"
		}
		fmt.Printf("  -> %s | %.1fs (godiag=%.2fs) | turns=%d | cached=%d uncached=%d out=%d | edit_fail=%d fmt_viol=%d\n",
			status, float64(hr.WallClockMs)/1000, float64(hr.GoDiagnosticsMs)/1000,
			hr.Turns, hr.CachedInputTokens, hr.UncachedInputTokens, hr.OutputTokens, hr.EditMatchFailures, hr.FormatViolations)
		if !hr.Passed && hr.VerifyTail != "" {
			fmt.Printf("     verify: %s\n", strings.ReplaceAll(hr.VerifyTail, "\n", " | "))
		}
		_ = os.RemoveAll(dir)
	}

	if outPath != "" {
		outBytes, _ := json.MarshalIndent(results, "", "  ")
		if err := os.WriteFile(outPath, outBytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	passed := 0
	for _, r := range results {
		if r.Passed {
			passed++
		}
	}
	fmt.Printf("\nh2h DONE: %d/%d passed\n", passed, len(results))
}
