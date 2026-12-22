package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/coditary/taiji/internal/bench"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/runtime"
)

func newBenchCmd(app *App) *cobra.Command {
	var providerID string
	var modelName string
	var profileTier string
	var suiteName string
	var taskCSV string
	var timeoutSec int
	var maxSteps int
	var jsonOut bool
	var traceOut bool
	var listOnly bool

	cmd := &cobra.Command{
		Use:   "bench",
		Short: "Run the coding regression benchmark suite (default, hard, brutal, or all)",
		Long: `Run the isolated coding benchmark suite against any configured local or frontier provider.

Logs pass rate, wall-clock time, and failure mode classification (wrong_file, format_violation, timeout, loop, verify_failed).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if listOnly {
				out := cmd.OutOrStdout()
				tasks, err := bench.SelectSuiteTasks(suiteName, nil)
				if err != nil {
					return err
				}
				for i, task := range tasks {
					fmt.Fprintf(out, "%2d. %-30s [%-16s] %s\n", i+1, task.ID, task.Category, task.Summary)
				}
				return nil
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			rt, err := runtime.New(ctx, app.Config, app.runtimeOptions(cmd))
			if err != nil {
				return err
			}
			defer rt.Close()

			var taskIDs []string
			if strings.TrimSpace(taskCSV) != "" {
				for _, part := range strings.Split(taskCSV, ",") {
					if p := strings.TrimSpace(part); p != "" {
						taskIDs = append(taskIDs, p)
					}
				}
			}

			tier := taijicfg.ParseModelProfileTier(profileTier)
			if tier == "" {
				tier = taijicfg.ModelProfileAuto
			}

			report, err := bench.RunSuite(ctx, bench.RunOptions{
				BaseConfig:  app.Config,
				Providers:   rt.Providers,
				ProviderID:  providerID,
				Model:       modelName,
				ProfileTier: tier,
				Suite:       suiteName,
				TaskIDs:     taskIDs,
				TaskTimeout: time.Duration(timeoutSec) * time.Second,
				MaxSteps:    maxSteps,
				Trace:       traceOut,
			})
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if jsonOut {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(report)
			}
			fmt.Fprint(out, report.FormatTable())
			return nil
		},
	}

	cmd.Flags().StringVar(&providerID, "provider", "", "provider id from config (default: default_provider)")
	cmd.Flags().StringVar(&modelName, "model", "", "override model name for the benchmark run")
	cmd.Flags().StringVar(&profileTier, "profile", "auto", "model profile tier: auto | local_16gb | frontier_chat | frontier_reasoning")
	cmd.Flags().StringVar(&suiteName, "suite", "default", "benchmark suite: default (10) | hard (6) | brutal (8) | brutal-harness (4) | brutal-systems (4) | all (24)")
	cmd.Flags().StringVar(&taskCSV, "tasks", "", "comma-separated subset of task IDs to run (default: all tasks in suite)")
	cmd.Flags().IntVar(&timeoutSec, "timeout", 120, "per-task timeout in seconds")
	cmd.Flags().IntVar(&maxSteps, "max-steps", 0, "max agent steps per task (0 = suite default: 15 default, 25 hard, 40 brutal/all)")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "output structured JSON report")
	cmd.Flags().BoolVar(&traceOut, "trace", false, "include per-step tool call trace in JSON report")
	cmd.Flags().BoolVar(&listOnly, "list", false, "list benchmark tasks in the selected suite and exit")
	return cmd
}
