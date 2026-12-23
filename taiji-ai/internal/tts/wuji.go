package tts

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/wujiscan"
	"github.com/coditary/wuji-core/pkg/capability"
	wujicfg "github.com/coditary/wuji-core/pkg/config"
	wujidriver "github.com/coditary/wuji-core/pkg/driver"
	"github.com/coditary/wuji-core/pkg/driver/dummy"
	"gopkg.in/yaml.v3"
)

// DriverOption is a selectable Wuji TTS driver.
type DriverOption struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
}

var ttsModelExts = map[string]struct{}{
	".onnx":        {},
	".bin":         {},
	".gguf":        {},
	".pt":          {},
	".pth":         {},
	".safetensors": {},
	".ckpt":        {},
}

func isUndesiredTTSDriver(id string) bool {
	id = strings.TrimSpace(id)
	return id == "" || strings.EqualFold(id, dummy.DriverID)
}

// ListDrivers returns Wuji TTS drivers discovered from live wuji-core,
// ~/.wuji/config.yaml, and reqpack.lua manifests under the Wuji plugins directory.
func ListDrivers(ctx context.Context, cfg *taijicfg.Config) ([]DriverOption, error) {
	var out []DriverOption
	seen := map[string]int{}
	add := func(opt DriverOption) {
		opt.ID = strings.TrimSpace(opt.ID)
		if isUndesiredTTSDriver(opt.ID) {
			return
		}
		if strings.TrimSpace(opt.Name) == "" {
			opt.Name = opt.ID
		}
		if idx, ok := seen[opt.ID]; ok {
			if opt.Ready {
				out[idx].Ready = true
			}
			if strings.Contains(out[idx].Name, "(not built)") || strings.Contains(out[idx].Name, "(built)") || strings.Contains(out[idx].Name, "(configured)") {
				if !strings.Contains(opt.Name, "(not built)") {
					out[idx].Name = opt.Name
				}
			}
			return
		}
		seen[opt.ID] = len(out)
		out = append(out, opt)
	}

	var dialErr error
	if client, err := dialWuji(ctx, cfg); err == nil {
		defer client.Close()
		if infos, err := client.ListDrivers(ctx); err == nil {
			for _, info := range infos {
				if !driverUsableForTTS(info) {
					continue
				}
				add(DriverOption{ID: info.ID, Name: strings.TrimSpace(info.Name), Ready: true})
			}
		} else {
			dialErr = err
		}
	} else {
		dialErr = err
	}

	wcfg, _ := loadWujiConfig(cfg)
	var taijiRoot string
	if cfg != nil {
		taijiRoot = cfg.Root
	}
	wujiRoot := provider.ResolveWujiRoot(cfg)
	scanned := wujiscan.ScanTTSPlugins(taijiRoot, wujiRoot, wcfg)
	for _, meta := range scanned {
		add(DriverOption{
			ID:    meta.ID,
			Name:  meta.DisplayLabel(),
			Ready: meta.Ready(),
		})
	}

	if wcfg != nil && wcfg.CapabilityDrivers != nil {
		if id := strings.TrimSpace(wcfg.CapabilityDrivers["tts"]); !isUndesiredTTSDriver(id) {
			add(DriverOption{ID: id, Name: id + " (configured)", Ready: true})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Ready != out[j].Ready {
			return out[i].Ready
		}
		return out[i].ID < out[j].ID
	})

	if len(out) == 0 && dialErr != nil {
		return nil, dialErr
	}
	return out, nil
}

func driverUsableForTTS(info wujidriver.Info) bool {
	if isUndesiredTTSDriver(info.ID) {
		return false
	}
	hasAudio := false
	for _, cap := range info.Capabilities {
		if cap == capability.AudioGeneration {
			hasAudio = true
			break
		}
	}
	if !hasAudio {
		return false
	}
	if len(info.AudioTasks) == 0 {
		return true
	}
	for _, task := range info.AudioTasks {
		if task == wujidriver.AudioTaskTextToSpeech {
			return true
		}
	}
	return false
}

func pickPreferredTTSDriver(drivers []DriverOption) string {
	for _, d := range drivers {
		if d.Ready && !isUndesiredTTSDriver(d.ID) {
			return d.ID
		}
	}
	return ""
}

// ResolveDriver picks the configured TTS driver or Wuji capability_drivers.tts.
func ResolveDriver(cfg *taijicfg.Config) string {
	if cfg == nil {
		return ""
	}
	if id := resolveDriverFromList(cfg, nil); id != "" {
		return id
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if drivers, err := ListDrivers(ctx, cfg); err == nil {
		if id := resolveDriverFromList(cfg, drivers); id != "" {
			return id
		}
	}
	return ""
}

func resolveDriverFromList(cfg *taijicfg.Config, drivers []DriverOption) string {
	if cfg != nil {
		if id := strings.TrimSpace(cfg.ResolvedTTS().Driver); id != "" && !isUndesiredTTSDriver(id) {
			return id
		}
		if id := capabilityTTSDriver(cfg); id != "" {
			return id
		}
	}
	if drivers != nil {
		return pickPreferredTTSDriver(drivers)
	}
	return ""
}

func capabilityTTSDriver(cfg *taijicfg.Config) string {
	wcfg, err := loadWujiConfig(cfg)
	if err != nil || wcfg == nil || wcfg.CapabilityDrivers == nil {
		return ""
	}
	id := strings.TrimSpace(wcfg.CapabilityDrivers["tts"])
	if isUndesiredTTSDriver(id) {
		return ""
	}
	return id
}

// ListModels returns discovered model files for a Wuji TTS driver.
// It checks explicit tts.model, Wuji drivers.<id>.models_dir/default_model,
// and automatically scans <pluginDir>/models even when models_dir is omitted.
func ListModels(cfg *taijicfg.Config, driverID string) []string {
	if cfg == nil {
		return nil
	}
	seen := map[string]struct{}{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" {
			seen[name] = struct{}{}
		}
	}
	add(cfg.ResolvedTTS().Model)
	if driverID = strings.TrimSpace(driverID); driverID != "" {
		root := provider.ResolveWujiRoot(cfg)
		entry := readWujiDriverTTSConfig(root, driverID)
		add(entry.DefaultModel)
		if entry.ModelsDir != "" {
			for _, f := range wujiscan.ListModelFiles(entry.ModelsDir, ttsModelExts) {
				add(f)
			}
		}
		wcfg, _ := loadWujiConfig(cfg)
		for _, meta := range wujiscan.ScanTTSPlugins(cfg.Root, root, wcfg) {
			if meta.ID != driverID {
				continue
			}
			for _, f := range wujiscan.ListModelFiles(filepath.Join(meta.Dir, "models"), ttsModelExts) {
				add(f)
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ListVoices returns selectable voices for a Wuji TTS driver (e.g. espeak-ng --voices).
func ListVoices(cfg *taijicfg.Config, driverID string) []string {
	if cfg == nil {
		return nil
	}
	seen := map[string]struct{}{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" {
			seen[name] = struct{}{}
		}
	}
	add(cfg.ResolvedTTS().Voice)
	if driverID = strings.TrimSpace(driverID); driverID != "" {
		root := provider.ResolveWujiRoot(cfg)
		entry := readWujiDriverTTSConfig(root, driverID)
		add(entry.DefaultVoice)
		cli := strings.TrimSpace(entry.CLIBin)
		if strings.Contains(strings.ToLower(cli), "espeak") || strings.EqualFold(driverID, "espeak") {
			if cli == "" {
				cli = "espeak-ng"
			}
			for _, v := range listEspeakVoices(cli) {
				add(v)
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func listEspeakVoices(bin string) []string {
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return nil
	}
	raw, err := exec.Command(resolved, "--voices").Output()
	if err != nil {
		return nil
	}
	var out []string
	for i, line := range strings.Split(string(raw), "\n") {
		if i == 0 {
			continue // header
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		file := fields[4]
		if strings.HasPrefix(file, "mb/") {
			continue // skip uninstalled mbrola aliases
		}
		lang := strings.TrimSpace(fields[1])
		if lang != "" {
			out = append(out, lang)
		}
	}
	return out
}

type wujiTTSDriverConfig struct {
	ModelsDir    string
	DefaultModel string
	DefaultVoice string
	CLIBin       string
}

func readWujiDriverTTSConfig(wujiRoot, driverID string) wujiTTSDriverConfig {
	if strings.TrimSpace(wujiRoot) == "" || strings.TrimSpace(driverID) == "" {
		return wujiTTSDriverConfig{}
	}
	raw, err := os.ReadFile(filepath.Join(wujiRoot, ".wuji", "config.yaml"))
	if err != nil {
		return wujiTTSDriverConfig{}
	}
	var doc struct {
		Drivers map[string]struct {
			ModelsDir    string `yaml:"models_dir"`
			DefaultModel string `yaml:"default_model"`
			DefaultVoice string `yaml:"default_voice"`
			CLIBin       string `yaml:"cli_bin"`
		} `yaml:"drivers"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return wujiTTSDriverConfig{}
	}
	entry, ok := doc.Drivers[driverID]
	if !ok {
		return wujiTTSDriverConfig{}
	}
	dir := strings.TrimSpace(entry.ModelsDir)
	if dir != "" && !filepath.IsAbs(dir) {
		dir = filepath.Join(wujiRoot, dir)
	}
	return wujiTTSDriverConfig{
		ModelsDir:    dir,
		DefaultModel: strings.TrimSpace(entry.DefaultModel),
		DefaultVoice: strings.TrimSpace(entry.DefaultVoice),
		CLIBin:       strings.TrimSpace(entry.CLIBin),
	}
}

func synthesizeWuji(ctx context.Context, cfg *taijicfg.Config, driverID, script string) ([]byte, string, string, error) {
	if cfg == nil {
		return nil, "", "", fmt.Errorf("config not loaded")
	}
	ttsCfg := cfg.ResolvedTTS()
	if driverID == "" {
		driverID = ResolveDriver(cfg)
	}
	if driverID == "" {
		return nil, "", "", fmt.Errorf("no TTS driver configured (set tts.driver or Wuji capability_drivers.tts)")
	}
	req := wujidriver.AudioRequest{
		Task:     wujidriver.AudioTaskTextToSpeech,
		Prompt:   script,
		Model:    strings.TrimSpace(ttsCfg.Model),
		Voice:    strings.TrimSpace(ttsCfg.Voice),
		Language: strings.TrimSpace(ttsCfg.Language),
		Speed:    ttsCfg.SpeedOrDefault(),
	}
	client, err := dialWuji(ctx, cfg)
	if err != nil {
		return nil, "", "", err
	}
	defer client.Close()
	if err := client.EnsureDriver(ctx, driverID); err != nil {
		// An already-running wuji-core won't see newly added drivers until restarted;
		// start the configured local driver on its socket so EnsureDriver can attach.
		if startErr := maybeStartLocalWujiDriver(ctx, cfg, driverID, err); startErr != nil {
			return nil, "", "", err
		}
		if retryErr := client.EnsureDriver(ctx, driverID); retryErr != nil {
			return nil, "", "", retryErr
		}
	}
	resp, err := client.GenerateAudio(ctx, driverID, req)
	if err != nil {
		return nil, "", "", err
	}
	if resp == nil || strings.TrimSpace(resp.Path) == "" {
		return nil, "", "", fmt.Errorf("wuji tts returned empty audio path")
	}
	data, err := os.ReadFile(resp.Path)
	if err != nil {
		return nil, "", "", fmt.Errorf("read wuji tts output: %w", err)
	}
	_ = os.Remove(resp.Path)
	format := strings.ToLower(strings.TrimSpace(resp.Format))
	if format == "" {
		format = "wav"
	}
	contentType := "audio/wav"
	if format == "mp3" {
		contentType = "audio/mpeg"
	} else if format == "ogg" {
		contentType = "audio/ogg"
	}
	return data, contentType, format, nil
}

func maybeStartLocalWujiDriver(ctx context.Context, cfg *taijicfg.Config, driverID string, ensureErr error) error {
	if ensureErr == nil || !strings.Contains(strings.ToLower(ensureErr.Error()), "not running") {
		return ensureErr
	}
	wcfg, err := loadWujiConfig(cfg)
	if err != nil || wcfg == nil || !wcfg.AutoStartDriverEnabled(driverID) {
		return ensureErr
	}
	bin := strings.TrimSpace(wcfg.DriverBinaryPath(driverID))
	endpoint := strings.TrimSpace(wcfg.DriverGRPCAddr(driverID))
	if bin == "" || endpoint == "" {
		return ensureErr
	}
	if _, err := os.Stat(bin); err != nil {
		return ensureErr
	}
	logPath := filepath.Join(wcfg.Root, ".wuji", "logs", fmt.Sprintf("driver-%s.log", driverID))
	_ = os.MkdirAll(filepath.Dir(logPath), 0o755)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, "--addr", endpoint)
	cmd.Dir = wcfg.Root
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return err
	}
	_ = logFile.Close()
	go func() { _ = cmd.Wait() }()

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if wujiEndpointReady(endpoint) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return fmt.Errorf("timed out waiting for driver %q at %s", driverID, endpoint)
}

func wujiEndpointReady(endpoint string) bool {
	if strings.HasPrefix(endpoint, "unix://") {
		conn, err := net.DialTimeout("unix", strings.TrimPrefix(endpoint, "unix://"), 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		return false
	}
	conn, err := net.DialTimeout("tcp", endpoint, 150*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return true
	}
	return false
}

func dialWuji(ctx context.Context, cfg *taijicfg.Config) (*provider.WujiCoreClient, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config not loaded")
	}
	root := provider.ResolveWujiRoot(cfg)
	ep := provider.ResolveTaijiWujiEndpoint(cfg.Root, cfg.Wuji.Endpoint, cfg.Wuji.WujiRoot)
	return provider.DialWujiCore(ctx, ep, root)
}

func loadWujiConfig(cfg *taijicfg.Config) (*wujicfg.Config, error) {
	root := provider.ResolveWujiRoot(cfg)
	prev, had := os.LookupEnv("WUJI_ROOT")
	os.Setenv("WUJI_ROOT", root)
	defer func() {
		if had {
			os.Setenv("WUJI_ROOT", prev)
		} else {
			os.Unsetenv("WUJI_ROOT")
		}
	}()
	return wujicfg.Load()
}
