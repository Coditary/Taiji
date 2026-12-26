package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

// RepoScopedTools returns the ordered list of tool names governed by per-repo
// scoping and permission overrides when a project defines repositories.
func RepoScopedTools() []string {
	return []string{
		"list_dir",
		"glob_search",
		"workspace_find",
		"grep",
		"read_file",
		"write_file",
		"edit_file",
		"batch_edit",
		"manage_file",
		"delete_file",
		"go_symbol_intel",
		"symbol_lookup",
		"file_outline",
		"bg_process",
		"shell",
		"run_tests",
		"verify",
		"git_inspect",
		"read_lints",
		"edit_notebook",
	}
}

var repoScopedToolSet = func() map[string]bool {
	m := make(map[string]bool, len(RepoScopedTools()))
	for _, name := range RepoScopedTools() {
		m[name] = true
	}
	return m
}()

func isRepoScopedTool(name string) bool {
	return repoScopedToolSet[strings.TrimSpace(name)]
}

// wrapRegistryForRepos returns a registry that enforces named repository
// selection, relative path resolution, escape prevention, and per-repo tool
// permissions whenever repos is non-empty. When repos is empty, reg is returned
// unchanged.
func wrapRegistryForRepos(reg *tools.Registry, repos []taijicfg.ProjectRepo) *tools.Registry {
	return wrapRegistryForReposWithDenied(reg, repos, nil)
}

// wrapRegistryForReposWithDenied behaves like wrapRegistryForRepos while also
// enforcing global Tools deny rules (builtin_tools_deny / "*" permission deny)
// so a repo preset can never re-enable a tool disabled globally under Tools.
func wrapRegistryForReposWithDenied(reg *tools.Registry, repos []taijicfg.ProjectRepo, globalDenied map[string]bool) *tools.Registry {
	norm := taijicfg.NormalizeRepos(repos)
	if reg == nil || len(norm) == 0 {
		return reg
	}
	parentGate := reg.Permission()
	out := tools.NewRegistry()
	for _, t := range reg.List() {
		if t == nil {
			continue
		}
		if isRepoScopedTool(t.Name()) {
			out.Register(&repoScopedTool{
				inner:        t,
				repos:        norm,
				parentGate:   parentGate,
				globalDenied: globalDenied,
			})
			continue
		}
		if parentGate != nil {
			out.Register(&gatedPassthroughTool{
				inner:      t,
				parentGate: parentGate,
			})
			continue
		}
		out.Register(t)
	}
	return out
}

type gatedPassthroughTool struct {
	inner      tools.Tool
	parentGate tools.PermissionFunc
}

func (g *gatedPassthroughTool) Name() string        { return g.inner.Name() }
func (g *gatedPassthroughTool) Description() string { return g.inner.Description() }
func (g *gatedPassthroughTool) Parameters() map[string]any {
	return g.inner.Parameters()
}
func (g *gatedPassthroughTool) HideFromCatalog() bool {
	if h, ok := g.inner.(tools.CatalogHidden); ok {
		return h.HideFromCatalog()
	}
	return false
}
func (g *gatedPassthroughTool) SkipOutputCap() bool {
	if s, ok := g.inner.(tools.OutputCapOptOut); ok {
		return s.SkipOutputCap()
	}
	return false
}
func (g *gatedPassthroughTool) UseTailTruncation() bool {
	if s, ok := g.inner.(tools.TailOutputTool); ok {
		return s.UseTailTruncation()
	}
	return false
}
func (g *gatedPassthroughTool) Run(ctx context.Context, args map[string]any) (string, error) {
	res, err := g.RunWithMetadata(ctx, args)
	return res.Text, err
}
func (g *gatedPassthroughTool) RunWithMetadata(ctx context.Context, args map[string]any) (tools.RunResult, error) {
	if g.parentGate != nil {
		if err := g.parentGate(ctx, g.inner.Name(), args); err != nil {
			return tools.RunResult{}, err
		}
	}
	if mt, ok := g.inner.(tools.MetadataTool); ok {
		return mt.RunWithMetadata(ctx, args)
	}
	out, err := g.inner.Run(ctx, args)
	return tools.RunResult{Text: out}, err
}

type repoScopedTool struct {
	inner        tools.Tool
	repos        []taijicfg.ProjectRepo
	parentGate   tools.PermissionFunc
	globalDenied map[string]bool
}

func (s *repoScopedTool) Name() string        { return s.inner.Name() }
func (s *repoScopedTool) Description() string { return s.inner.Description() }

func (s *repoScopedTool) HideFromCatalog() bool {
	if h, ok := s.inner.(tools.CatalogHidden); ok {
		return h.HideFromCatalog()
	}
	return false
}

func (s *repoScopedTool) SkipOutputCap() bool {
	if u, ok := s.inner.(tools.OutputCapOptOut); ok {
		return u.SkipOutputCap()
	}
	return false
}

func (s *repoScopedTool) UseTailTruncation() bool {
	if u, ok := s.inner.(tools.TailOutputTool); ok {
		return u.UseTailTruncation()
	}
	return false
}

func (s *repoScopedTool) allowedRepoNames() []string {
	if s.globalDenied[s.inner.Name()] {
		return nil
	}
	names := make([]string, 0, len(s.repos))
	for _, r := range s.repos {
		if !r.IsEnabled() || !r.PathExists() {
			continue
		}
		if taijicfg.RepoToolEffect(r, s.inner.Name()) == "deny" {
			continue
		}
		names = append(names, r.Name)
	}
	return names
}

func (s *repoScopedTool) allRepoNames() []string {
	names := make([]string, 0, len(s.repos))
	for _, r := range s.repos {
		names = append(names, r.Name)
	}
	return names
}

func (s *repoScopedTool) Parameters() map[string]any {
	src := s.inner.Parameters()
	out := make(map[string]any, len(src)+1)
	for k, v := range src {
		out[k] = v
	}
	props := map[string]any{}
	if existing, ok := src["properties"].(map[string]any); ok {
		for k, v := range existing {
			props[k] = v
		}
	}
	names := s.allowedRepoNames()
	desc := "Target repo alias (required in this multi-repo project"
	if len(names) > 0 {
		desc += ": " + strings.Join(names, ", ") + ")"
	} else {
		desc += "; no enabled repos permit this tool)"
	}
	props["repo"] = map[string]any{
		"type":        "string",
		"enum":        names,
		"description": desc,
	}
	out["properties"] = props

	req := []string{}
	switch existing := src["required"].(type) {
	case []string:
		req = append(req, existing...)
	case []any:
		for _, v := range existing {
			if str, ok := v.(string); ok {
				req = append(req, str)
			}
		}
	}
	found := false
	for _, r := range req {
		if r == "repo" {
			found = true
			break
		}
	}
	if !found {
		req = append([]string{"repo"}, req...)
	}
	out["required"] = req
	return out
}

func (s *repoScopedTool) Run(ctx context.Context, args map[string]any) (string, error) {
	res, err := s.RunWithMetadata(ctx, args)
	return res.Text, err
}

func (s *repoScopedTool) RunWithMetadata(ctx context.Context, args map[string]any) (tools.RunResult, error) {
	rawRepo, _ := args["repo"].(string)
	repoName := strings.TrimSpace(rawRepo)
	names := s.allowedRepoNames()
	if repoName == "" {
		return tools.RunResult{}, fmt.Errorf("repository name is required for %s; specify \"repo\" (available: %s)", s.inner.Name(), strings.Join(names, ", "))
	}
	repo, ok := taijicfg.FindRepo(s.repos, repoName)
	if !ok {
		return tools.RunResult{}, fmt.Errorf("unknown repository %q; available repositories: %s", repoName, strings.Join(s.allRepoNames(), ", "))
	}
	if !repo.IsEnabled() {
		return tools.RunResult{}, fmt.Errorf("repository %q is disabled", repo.Name)
	}
	if !repo.PathExists() {
		return tools.RunResult{}, fmt.Errorf("repository %q path does not exist: %s", repo.Name, repo.Path)
	}

	resolvedArgs, err := resolveArgsForRepo(s.inner.Name(), repo, args)
	if err != nil {
		return tools.RunResult{}, err
	}

	// Global Tools deny rules always win over per-repo presets.
	if s.globalDenied[s.inner.Name()] {
		return tools.RunResult{}, &permissions.Denied{
			Action:   s.inner.Name(),
			Resource: "*",
			Effect:   permissions.Deny,
		}
	}

	// Enforce per-repo tool permission policy before calling the underlying tool.
	effect := taijicfg.RepoToolEffect(repo, s.inner.Name())
	switch effect {
	case "deny":
		return tools.RunResult{}, &permissions.Denied{
			Action:   s.inner.Name(),
			Resource: "repo:" + repo.Name,
			Effect:   permissions.Deny,
		}
	case "ask":
		resource := "repo:" + repo.Name
		if primary := permissions.Resources(resolvedArgs); len(primary) > 0 && primary[0] != "*" {
			resource = "repo:" + repo.Name + ":" + primary[0]
		}
		askEngine := permissions.Engine{
			Rules: []permissions.Rule{{Action: "*", Resource: "*", Effect: permissions.Ask}},
		}
		if err := permissions.Check(ctx, askEngine, s.inner.Name(), []string{resource}); err != nil {
			return tools.RunResult{}, err
		}
	case "allow":
		// Explicitly permitted for this repository; bypass global gate.
	default:
		if s.parentGate != nil {
			if err := s.parentGate(ctx, s.inner.Name(), resolvedArgs); err != nil {
				return tools.RunResult{}, err
			}
		}
	}

	scopedCtx := builtin.WithWorkspaceProjectRoot(ctx, repo.Path)
	var res tools.RunResult
	if mt, ok := s.inner.(tools.MetadataTool); ok {
		res, err = mt.RunWithMetadata(scopedCtx, resolvedArgs)
	} else {
		var text string
		text, err = s.inner.Run(scopedCtx, resolvedArgs)
		res = tools.RunResult{Text: text}
	}
	if err == nil {
		prefix := "[" + repo.Name + "] "
		if !strings.HasPrefix(res.Text, prefix) {
			res.Text = prefix + res.Text
		}
		if res.Data == nil {
			res.Data = map[string]any{}
		}
		res.Data["repo"] = repo.Name
	}
	return res, err
}

func resolveArgsForRepo(toolName string, repo taijicfg.ProjectRepo, raw map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		if k == "repo" {
			continue
		}
		out[k] = v
	}

	resolveOne := func(rawPath string) (string, error) {
		p := strings.TrimSpace(rawPath)
		if p == "" {
			return repo.Path, nil
		}
		var abs string
		if filepath.IsAbs(p) {
			abs = filepath.Clean(p)
		} else {
			abs = filepath.Clean(filepath.Join(repo.Path, p))
		}
		rel, err := filepath.Rel(repo.Path, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("path %q escapes repository %q (%s)", rawPath, repo.Name, repo.Path)
		}
		return abs, nil
	}

	switch toolName {
	case "shell", "bg_process":
		rawCWD, _ := out["cwd"].(string)
		cwd, err := resolveOne(rawCWD)
		if err != nil {
			return nil, err
		}
		out["cwd"] = cwd
	case "list_dir", "glob_search", "workspace_find", "grep", "symbol_lookup":
		rawPath, _ := out["path"].(string)
		p, err := resolveOne(rawPath)
		if err != nil {
			return nil, err
		}
		out["path"] = p
	case "go_symbol_intel":
		if rawDir, ok := out["dir"].(string); ok && strings.TrimSpace(rawDir) != "" {
			dir, err := resolveOne(rawDir)
			if err != nil {
				return nil, err
			}
			out["dir"] = dir
		} else {
			out["dir"] = repo.Path
		}
	case "read_lints":
		rawPaths, ok := out["paths"].([]any)
		if !ok || len(rawPaths) == 0 {
			out["paths"] = []any{repo.Path}
		} else {
			resolved := make([]any, 0, len(rawPaths))
			for _, item := range rawPaths {
				str, _ := item.(string)
				p, err := resolveOne(str)
				if err != nil {
					return nil, err
				}
				resolved = append(resolved, p)
			}
			out["paths"] = resolved
		}
	case "batch_edit":
		if rawFiles, ok := out["files"].([]any); ok {
			resolved := make([]any, 0, len(rawFiles))
			for _, item := range rawFiles {
				m, ok := item.(map[string]any)
				if !ok {
					resolved = append(resolved, item)
					continue
				}
				cp := make(map[string]any, len(m))
				for k, v := range m {
					cp[k] = v
				}
				rawPath, _ := cp["path"].(string)
				p, err := resolveOne(rawPath)
				if err != nil {
					return nil, err
				}
				cp["path"] = p
				resolved = append(resolved, cp)
			}
			out["files"] = resolved
		}
	case "manage_file":
		if rawPath, ok := out["path"].(string); ok {
			p, err := resolveOne(rawPath)
			if err != nil {
				return nil, err
			}
			out["path"] = p
		}
		if rawDest, ok := out["dest"].(string); ok && strings.TrimSpace(rawDest) != "" {
			d, err := resolveOne(rawDest)
			if err != nil {
				return nil, err
			}
			out["dest"] = d
		}
	case "git_inspect":
		if rawPath, ok := out["path"].(string); ok && strings.TrimSpace(rawPath) != "" {
			p, err := resolveOne(rawPath)
			if err != nil {
				return nil, err
			}
			out["path"] = p
		}
	case "verify":
		if rawPath, ok := out["path"].(string); ok && strings.TrimSpace(rawPath) != "" {
			p, err := resolveOne(rawPath)
			if err != nil {
				return nil, err
			}
			out["path"] = p
		}
	case "read_file", "write_file", "edit_file", "delete_file", "file_outline", "edit_notebook":
		if rawPath, ok := out["path"].(string); ok {
			p, err := resolveOne(rawPath)
			if err != nil {
				return nil, err
			}
			out["path"] = p
		}
	}

	return out, nil
}
