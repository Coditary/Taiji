package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/artifacts"
	"github.com/coditary/taiji/internal/decision"
	"github.com/coditary/taiji/internal/decisions"
	"github.com/coditary/taiji/internal/hooks"
	"github.com/coditary/taiji/internal/memory"
	"github.com/coditary/taiji/internal/packs"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/rag"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/sources"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
	"github.com/coditary/taiji/internal/tools/mcp"
)

// Options configures runtime construction.
type Options struct {
	Local     bool
	LocalOnly bool
	// Quiet suppresses informational stderr lines (embed/TUI startup).
	Quiet bool
}

func logInfo(opts Options, format string, args ...any) {
	if opts.Quiet {
		return
	}
	fmt.Fprintf(os.Stderr, format, args...)
}

// Runtime holds shared Taiji services.
type Runtime struct {
	Config           *taijicfg.Config
	Providers        *provider.Registry
	Tools            *tools.Registry
	Skills           *skills.Loader
	SkillsCatalog    *skills.Catalog
	MCP              *mcp.Bridge
	RAG              *rag.Service
	Decisions        *decision.Service
	DecisionProfiles *decisions.Loader
	Memory           *memory.Service
	PackIndex        *packs.Index
	Sources          *sources.Service
	Artifacts        *artifacts.Service
	Questions        *question.Service
	Hooks            *hooks.Runner
}

// New builds runtime services from config.
func New(ctx context.Context, cfg *taijicfg.Config, opts Options) (*Runtime, error) {
	if cfg != nil {
		root := provider.ResolveWujiRoot(cfg)
		endpoint := provider.ResolveTaijiWujiEndpoint(cfg.Root, cfg.Wuji.Endpoint, cfg.Wuji.WujiRoot)
		if err := provider.EnsureWujiCore(ctx, root, endpoint); err != nil {
			logInfo(opts, "taiji: wuji core unavailable: %v\n", err)
		} else {
			logInfo(opts, "taiji: wuji core: %s\n", endpoint)
		}
	}
	reg, err := provider.NewRegistry(ctx, cfg, opts.Quiet)
	if err != nil {
		return nil, err
	}
	toolReg := tools.NewRegistry()
	builtin.Register(toolReg)
	if cfg != nil {
		builtin.ConfigureTools(cfg)
	}
	skillScopes := taijicfg.InferSkillScopes(cfg.Root, cfg.Skills.Dirs)
	skillsLoader := skills.NewLoaderWithScopes(cfg.Skills.Dirs, skillScopes)
	builtin.EnableSkillOrchestration(toolReg, skillsLoader)

	ragSvc, err := rag.NewService(cfg, rag.Options{Local: opts.Local, LocalOnly: opts.LocalOnly})
	if err != nil {
		logInfo(opts, "taiji: rag unavailable: %v\n", err)
	} else {
		builtin.EnableRAGOrchestration(toolReg, ragSvc)
		logInfo(opts, "taiji: rag scope: %s\n", ragSvc.DescribeScope())
	}
	builtin.ConfigureWorkspace(cfg, ragSvc)
	skillsCatalog := skills.NewCatalog(skillsLoader, ragSvc, cfg)
	if skillsCatalog != nil && skillsCatalog.Enabled() {
		indexSkills := func() {
			if err := skillsCatalog.EnsureIndexed(ctx); err != nil {
				logInfo(opts, "taiji: skills index: %v\n", err)
			} else {
				logInfo(opts, "taiji: skills search: collection=%s\n", skillsCatalog.Collection())
			}
		}
		if opts.Quiet {
			go indexSkills()
		} else {
			indexSkills()
		}
	}
	var artifactsSvc *artifacts.Service
	if cfg != nil {
		if artDir := taijicfg.ProjectArtifactsDir(cfg.Root); artDir != "" {
			artifactsSvc = artifacts.NewService(artDir)
		}
	}
	builtin.EnableImageGenerationWithArtifacts(toolReg, cfg, artifactsSvc)
	if artifactsSvc != nil {
		builtin.EnableArtifactTools(toolReg, artifactsSvc)
	}

	var profileLoader *decisions.Loader
	decSvc, err := decision.NewService(cfg)
	if err != nil {
		if err != decision.ErrDisabled {
			logInfo(opts, "taiji: decisions unavailable: %v\n", err)
		}
	} else {
		profileLoader = decisions.NewLoader(cfg.ResolvedDecision().Dirs)
		builtin.EnableDecisionOrchestration(toolReg, decSvc, profileLoader, taijicfg.ProjectDecisionsDir(cfg.Root))
		logInfo(opts, "taiji: decisions: %s\n", decSvc.DescribeBackend())
		if profiles, err := profileLoader.LoadAll(); err == nil && len(profiles) > 0 {
			logInfo(opts, "taiji: decision profiles: %d loaded\n", len(profiles))
		}
	}

	memSvc := memory.NewService(cfg, ragSvc)
	builtin.EnableMemoryOrchestration(toolReg, memSvc)
	if memSvc != nil && memSvc.Enabled() {
		logInfo(opts, "taiji: memory: %s\n", memSvc.DescribeDirs())
	}

	if len(cfg.Packs.Dirs) == 0 {
		cfg.Packs.Dirs = taijicfg.DefaultPacksDirsForConfig(cfg)
	}
	repoPackDirs := taijicfg.RepoPacksDirs(cfg.Repos)
	writablePackDirs := filterOutDirs(cfg.Packs.Dirs, repoPackDirs)
	packLoader := packs.NewLoader(cfg.Packs.Dirs)
	packLoader.SetReadOnlyDirs(repoPackDirs)
	packIndex := packs.NewIndex(packLoader, ragSvc, cfg, cfg.Root)
	if packIndex != nil {
		if err := packIndex.Reload(); err != nil {
			logInfo(opts, "taiji: packs reload: %v\n", err)
		} else if nodes := packIndex.Nodes(); len(nodes) > 0 {
			logInfo(opts, "taiji: context packs: %d nodes\n", len(nodes))
		}
		indexPacks := func() {
			if err := packIndex.EnsureSemanticIndexed(ctx); err != nil {
				logInfo(opts, "taiji: packs semantic index: %v\n", err)
			}
		}
		if opts.Quiet {
			go indexPacks()
		} else {
			indexPacks()
		}
		builtin.EnablePackRememberWithScope(toolReg, writablePackDirs, taijicfg.GlobalPacksDir(), func() error {
			if packIndex != nil {
				return packIndex.Reload()
			}
			return nil
		}, func(ctx context.Context, path string) error {
			if packIndex != nil {
				return packIndex.ReindexNode(ctx, path)
			}
			return nil
		})
	}

	var globalSourcesSvc *sources.Service
	if globalSrcDir := taijicfg.GlobalSourcesDir(); globalSrcDir != "" {
		globalSourcesSvc = sources.NewService(globalSrcDir, ragSvc, sources.Options{
			Collection: rag.GlobalSourcesCollection,
		})
	}
	sourcesSvc := globalSourcesSvc
	if cfg != nil && taijicfg.IsProjectNotebookDir(cfg.Root) {
		if srcDir := taijicfg.ProjectNotebookSourcesDir(cfg.Root); srcDir != "" {
			projSourcesSvc := sources.NewService(srcDir, ragSvc, sources.Options{})
			projSourcesSvc.SetGlobalLayer(globalSourcesSvc, cfg.Project.GlobalSourceOverrides)
			sourcesSvc = projSourcesSvc
		}
	}
	if sourcesSvc != nil {
		builtin.EnableSourceTools(toolReg, sourcesSvc)
	}

	questionsSvc := question.NewService(question.RejectPrompter{})
	builtin.EnableAskUser(toolReg, questionsSvc)
	builtin.EnableActorTools(toolReg)
	if cfg != nil {
		builtin.EnableGraphTools(toolReg, cfg.Root)
	}
	builtin.EnableCreateChatTool(toolReg)
	permissions.Bind(toolReg, permissionRules(cfg))

	bridge := mcp.NewBridge()

	var hookRunner *hooks.Runner
	if cfg != nil && cfg.Hooks.HooksEnabled() {
		if loaded, err := hooks.LoadFromPaths(taijicfg.HookSearchPaths(cfg)); err != nil {
			logInfo(opts, "taiji: hooks unavailable: %v\n", err)
		} else {
			hookRunner = loaded
			if hookRunner != nil && hookRunner.Enabled() {
				logInfo(opts, "taiji: hooks loaded\n")
			}
		}
	}

	rt := &Runtime{
		Config:           cfg,
		Providers:        reg,
		Tools:            toolReg,
		Skills:           skillsLoader,
		SkillsCatalog:    skillsCatalog,
		MCP:              bridge,
		RAG:              ragSvc,
		Decisions:        decSvc,
		DecisionProfiles: profileLoader,
		Memory:           memSvc,
		PackIndex:        packIndex,
		Sources:          sourcesSvc,
		Artifacts:        artifactsSvc,
		Questions:        questionsSvc,
		Hooks:            hookRunner,
	}
	if opts.Quiet {
		go attachMCPAsync(cfg, toolReg, rt, opts)
	} else if err := attachMCP(ctx, cfg, toolReg, rt, opts); err != nil {
		return nil, err
	}
	runExtendedTools(rt)
	return rt, nil
}

func attachMCP(ctx context.Context, cfg *taijicfg.Config, toolReg *tools.Registry, rt *Runtime, opts Options) error {
	bridge, err := mcp.AttachFromConfig(ctx, cfg, toolReg)
	if err != nil {
		logInfo(opts, "taiji: mcp unavailable: %v\n", err)
		rt.MCP = mcp.NewBridge()
		return nil
	}
	rt.MCP = bridge
	if len(cfg.MCP.Servers) > 0 {
		logInfo(opts, "taiji: mcp connected: %s\n", strings.Join(bridge.ConnectedServers(), ", "))
	}
	return nil
}

func attachMCPAsync(cfg *taijicfg.Config, toolReg *tools.Registry, rt *Runtime, opts Options) {
	_ = attachMCP(context.Background(), cfg, toolReg, rt, opts)
}

// Close releases runtime resources.
func (r *Runtime) Close() error {
	var err error
	if r.RAG != nil {
		if closeErr := r.RAG.Close(); closeErr != nil {
			err = closeErr
		}
	}
	if r.Decisions != nil {
		if closeErr := r.Decisions.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	if r.MCP != nil {
		if closeErr := r.MCP.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	builtin.DefaultJobManager().KillAll()
	return err
}

func permissionRules(cfg *taijicfg.Config) []permissions.Rule {
	if cfg == nil {
		return nil
	}
	out := make([]permissions.Rule, 0, len(cfg.Permissions))
	for _, rule := range cfg.Permissions {
		out = append(out, permissions.Rule{
			Action:   rule.Action,
			Resource: rule.Resource,
			Effect:   permissions.Effect(rule.Effect),
		})
	}
	return out
}

func filterOutDirs(dirs, excluded []string) []string {
	if len(dirs) == 0 || len(excluded) == 0 {
		return dirs
	}
	deny := make(map[string]struct{}, len(excluded))
	for _, d := range excluded {
		if strings.TrimSpace(d) == "" {
			continue
		}
		deny[filepath.Clean(d)] = struct{}{}
	}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if strings.TrimSpace(d) == "" {
			continue
		}
		if _, blocked := deny[filepath.Clean(d)]; blocked {
			continue
		}
		out = append(out, d)
	}
	return out
}
