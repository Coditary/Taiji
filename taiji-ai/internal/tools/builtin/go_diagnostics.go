package builtin

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var goDiagnosticsDurationNs atomic.Int64

// ResetGoDiagnosticsDuration clears the cumulative Go diagnostics timer.
func ResetGoDiagnosticsDuration() {
	goDiagnosticsDurationNs.Store(0)
}

// GoDiagnosticsDurationNs returns cumulative nanoseconds spent in runGoDiagnostics.
func GoDiagnosticsDurationNs() int64 {
	return goDiagnosticsDurationNs.Load()
}

const (
	goVetTimeout   = 5 * time.Second
	goBuildTimeout = 8 * time.Second
)

func enrichResultWithGoDiagnostics(path string, text string) string {
	if !strings.HasSuffix(strings.ToLower(path), ".go") {
		return text
	}
	note := runGoDiagnostics(path)
	if note == "" {
		return text
	}
	return text + "\n\n" + note
}

func runGoDiagnostics(path string) string {
	warn, note := runGoDiagnosticsWithNote(path)
	if warn == "" {
		return note
	}
	if note == "" {
		return warn
	}
	return note + "\n\n" + warn
}

func runGoDiagnosticsWithNote(path string) (diagWarning, autoNote string) {
	start := time.Now()
	defer func() {
		goDiagnosticsDurationNs.Add(time.Since(start).Nanoseconds())
	}()
	var parts []string
	if toolsSettings.AutoFormatOrDefault() {
		if out := runGofmt(path); out != "" {
			parts = append(parts, out)
		}
	}
	if msg := goSyntaxDiagnostics(path); msg != "" {
		parts = append(parts, msg)
		return "[DIAGNOSTICS WARNING]\n" + strings.Join(parts, "\n"), ""
	}
	if toolsSettings.AutoVetOrDefault() {
		buildOut := runGoBuildModule(path)
		if buildOut != "" && toolsSettings.AutoFormatOrDefault() {
			if removed := autoRemoveUnusedGoImports(path, buildOut); len(removed) > 0 {
				quoted := make([]string, len(removed))
				for i, pkg := range removed {
					quoted[i] = strconv.Quote(pkg)
				}
				autoNote = "(auto-removed unused import(s): " + strings.Join(quoted, ", ") + ")"
				buildOut = runGoBuildModule(path)
			}
		}
		if buildOut != "" {
			parts = append(parts, buildOut)
		} else if out := runGoVetPackage(path); out != "" {
			parts = append(parts, out)
		}
	}
	if len(parts) == 0 {
		return "", autoNote
	}
	return "[DIAGNOSTICS WARNING]\n" + strings.Join(parts, "\n"), autoNote
}

var unusedImportRe = regexp.MustCompile(`([^\s:]+\.go):\d+:\d+:\s*"([^"]+)"\s+imported and not used`)

func autoRemoveUnusedGoImports(path, buildOut string) []string {
	base := filepath.Base(path)
	unused := map[string]bool{}
	for _, m := range unusedImportRe.FindAllStringSubmatch(buildOut, -1) {
		if filepath.Base(m[1]) == base {
			unused[m[2]] = true
		}
	}
	if len(unused) == 0 {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, raw, parser.ParseComments)
	if err != nil {
		return nil
	}
	var removed []string
	var keptDecls []ast.Decl
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT {
			keptDecls = append(keptDecls, decl)
			continue
		}
		var keptSpecs []ast.Spec
		for _, spec := range gd.Specs {
			imp, ok := spec.(*ast.ImportSpec)
			if !ok {
				keptSpecs = append(keptSpecs, spec)
				continue
			}
			// Never touch blank (_) or dot (.) imports.
			if imp.Name != nil && (imp.Name.Name == "_" || imp.Name.Name == ".") {
				keptSpecs = append(keptSpecs, spec)
				continue
			}
			impPath, err := strconv.Unquote(imp.Path.Value)
			if err == nil && unused[impPath] {
				removed = append(removed, impPath)
				continue
			}
			keptSpecs = append(keptSpecs, spec)
		}
		if len(keptSpecs) == 0 {
			continue
		}
		gd.Specs = keptSpecs
		keptDecls = append(keptDecls, gd)
	}
	if len(removed) == 0 {
		return nil
	}
	file.Decls = keptDecls
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, file); err != nil {
		return nil
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return nil
	}
	return removed
}

func findGoModuleRoot(dir string) string {
	cur := dir
	for {
		if _, err := os.Stat(filepath.Join(cur, "go.mod")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func runGoBuildModule(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(abs)
	modRoot := findGoModuleRoot(dir)
	if modRoot == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), goBuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "./...")
	cmd.Dir = modRoot
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	if err == nil {
		return ""
	}
	if ctx.Err() != nil {
		return "go build: timed out after " + goBuildTimeout.String()
	}
	out := capDiagnosticLines(buf.String(), postEditMaxErrorLines)
	if out == "" {
		out = err.Error()
	}
	return "go build ./...:\n" + out
}

func runGofmt(path string) string {
	cmd := exec.Command("gofmt", "-w", path)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return ""
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		text = err.Error()
	}
	return "gofmt: " + text
}

func goSyntaxDiagnostics(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "parse: " + err.Error()
	}
	fset := token.NewFileSet()
	_, err = parser.ParseFile(fset, path, raw, parser.AllErrors)
	if err == nil {
		return ""
	}
	return "go/parser: " + err.Error()
}

func runGoVetPackage(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(abs)
	if !hasGoSourceInDir(dir) || findGoModuleRoot(dir) == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), goVetTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "vet", ".")
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	out := strings.TrimSpace(buf.String())
	if err == nil {
		return ""
	}
	if ctx.Err() != nil {
		return "go vet: timed out after " + goVetTimeout.String()
	}
	if out == "" {
		out = err.Error()
	}
	return "go vet: " + out
}

func hasGoSourceInDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".go") {
			return true
		}
	}
	return false
}
