package builtin

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

type goTestEvent struct {
	Action     string  `json:"Action"`
	Package    string  `json:"Package"`
	ImportPath string  `json:"ImportPath"`
	Test       string  `json:"Test"`
	Output     string  `json:"Output"`
	Elapsed    float64 `json:"Elapsed"`
}

type goTestParseResult struct {
	Passed         bool
	TestCount      int
	PackageCount   int
	ElapsedSeconds float64
	Failures       []goTestFailure
}

type goTestFailure struct {
	Label string
	Log   string
}

func parseGoTestJSON(r io.Reader) (goTestParseResult, error) {
	res := goTestParseResult{Passed: true}
	packages := map[string]bool{}
	failLogs := map[string]string{}
	failed := map[string]bool{}
	pkgHasTestFail := map[string]bool{}
	buildLogs := map[string]string{}
	buildFailed := map[string]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev goTestEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Package != "" {
			packages[ev.Package] = true
		}
		switch ev.Action {
		case "build-output":
			key := strings.TrimSpace(ev.ImportPath)
			if key == "" {
				key = strings.TrimSpace(ev.Package)
			}
			if key == "" {
				key = "build"
			}
			buildLogs[key] += ev.Output
		case "build-fail":
			res.Passed = false
			key := strings.TrimSpace(ev.ImportPath)
			if key == "" {
				key = strings.TrimSpace(ev.Package)
			}
			if key == "" {
				key = "build"
			}
			buildFailed[key] = true
		case "pass":
			if ev.Test != "" {
				res.TestCount++
			} else if ev.Elapsed > 0 {
				res.ElapsedSeconds += ev.Elapsed
			}
		case "fail":
			res.Passed = false
			if ev.Test != "" {
				res.TestCount++
				if ev.Package != "" {
					pkgHasTestFail[ev.Package] = true
				}
			}
			key := failureKey(ev.Package, ev.Test)
			if key != "" {
				failed[key] = true
				if _, ok := failLogs[key]; !ok {
					failLogs[key] = ""
				}
			}
		case "output":
			if ev.Output == "" {
				continue
			}
			key := failureKey(ev.Package, ev.Test)
			if key == "" {
				continue
			}
			failLogs[key] += ev.Output
		}
	}
	if err := sc.Err(); err != nil {
		return res, err
	}
	res.PackageCount = len(packages)
	if res.ElapsedSeconds <= 0 {
		res.ElapsedSeconds = 0
	}
	buildKeys := make([]string, 0, len(buildFailed))
	for key := range buildFailed {
		buildKeys = append(buildKeys, key)
	}
	sort.Strings(buildKeys)
	for _, key := range buildKeys {
		log := strings.TrimSpace(buildLogs[key])
		if log == "" {
			// Fallback to any accumulated build logs if ImportPath differed between build-output and build-fail.
			var all []string
			for _, v := range buildLogs {
				if s := strings.TrimSpace(v); s != "" {
					all = append(all, s)
				}
			}
			sort.Strings(all)
			log = strings.Join(all, "\n")
		}
		res.Failures = append(res.Failures, goTestFailure{
			Label: "FAIL (build): " + key,
			Log:   log,
		})
	}
	keys := make([]string, 0, len(failed))
	for key := range failed {
		pkg, test, _ := strings.Cut(key, "\t")
		if strings.TrimSpace(test) == "" && pkgHasTestFail[pkg] {
			// Skip redundant package-level failure summary when individual tests already report failures.
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		log := strings.TrimSpace(failLogs[key])
		res.Failures = append(res.Failures, goTestFailure{
			Label: formatFailureLabel(key),
			Log:   log,
		})
	}
	if len(res.Failures) > 0 {
		res.Passed = false
	}
	return res, nil
}

// extractGoTestOutputText converts raw go test -json NDJSON into plain human-readable lines.
func extractGoTestOutputText(raw string) string {
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	sawJSON := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev goTestEvent
		if err := json.Unmarshal([]byte(line), &ev); err == nil && ev.Action != "" {
			sawJSON = true
			if ev.Output != "" {
				out := strings.TrimRight(ev.Output, "\r\n")
				if out != "" {
					lines = append(lines, out)
				}
			} else if ev.Action == "run" && ev.Test != "" {
				lines = append(lines, "running "+ev.Test)
			}
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 && sawJSON {
		return ""
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func failureKey(pkg, test string) string {
	pkg = strings.TrimSpace(pkg)
	test = strings.TrimSpace(test)
	if pkg == "" {
		return ""
	}
	if test == "" {
		return pkg + "\t"
	}
	return pkg + "\t" + test
}

func formatFailureLabel(key string) string {
	pkg, test, _ := strings.Cut(key, "\t")
	if strings.TrimSpace(test) == "" {
		return "FAIL: package " + pkg
	}
	return fmt.Sprintf("FAIL: %s (%s)", test, pkg)
}

func formatGoTestSummary(res goTestParseResult) string {
	if res.Passed {
		return fmt.Sprintf("✅ PASS: %d tests across %d packages (%.2fs)",
			res.TestCount, res.PackageCount, res.ElapsedSeconds)
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("❌ FAIL: %d failed of %d tests across %d packages (%.2fs)\n",
		len(res.Failures), res.TestCount, res.PackageCount, res.ElapsedSeconds))
	for i, f := range res.Failures {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(f.Label)
		b.WriteString("\n")
		b.WriteString(f.Log)
	}
	return strings.TrimSpace(b.String())
}

func parseTestTimeout(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 30 * time.Second, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout %q: %w", raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("timeout must be positive")
	}
	return d, nil
}
