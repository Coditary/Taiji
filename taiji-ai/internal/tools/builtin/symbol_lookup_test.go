package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSymbolLookupGoDefRefsAndOutline(t *testing.T) {
	dir := t.TempDir()
	src := `package demo

func ComputeTax(amount int) int {
	return amount / 10
}

func Total(amount int) int {
	return amount + ComputeTax(amount)
}
`
	path := filepath.Join(dir, "tax.go")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	defOut, err := (SymbolLookup{}).Run(t.Context(), map[string]any{
		"action": "def",
		"symbol": "ComputeTax",
		"path":   dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(defOut, "tax.go") || !strings.Contains(defOut, "ComputeTax") {
		t.Fatalf("unexpected def output: %q", defOut)
	}

	refsOut, err := (SymbolLookup{}).Run(t.Context(), map[string]any{
		"action": "refs",
		"symbol": "ComputeTax",
		"path":   dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refsOut, "L8") {
		t.Fatalf("expected usage at line 8, got: %q", refsOut)
	}

	outlineOut, err := (SymbolLookup{}).Run(t.Context(), map[string]any{
		"action": "outline",
		"path":   path,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(outlineOut, "ComputeTax") || !strings.Contains(outlineOut, "Total") {
		t.Fatalf("unexpected outline output: %q", outlineOut)
	}
}

func TestCapDiagnosticLinesCapsAtLimit(t *testing.T) {
	var lines []string
	for i := 1; i <= 25; i++ {
		lines = append(lines, "err line")
	}
	got := capDiagnosticLines(strings.Join(lines, "\n"), 10)
	if !strings.Contains(got, "15 more line(s) truncated") {
		t.Fatalf("expected truncation notice, got:\n%s", got)
	}
	if count := strings.Count(got, "err line"); count != 10 {
		t.Fatalf("expected 10 error lines, got %d", count)
	}
}
