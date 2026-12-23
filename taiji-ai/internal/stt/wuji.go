package stt

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/wujiscan"
	"github.com/coditary/wuji-core/pkg/capability"
	wujicfg "github.com/coditary/wuji-core/pkg/config"
	"github.com/coditary/wuji-core/pkg/core"
	wujidriver "github.com/coditary/wuji-core/pkg/driver"
	"github.com/coditary/wuji-core/pkg/driver/dummy"
	grpcdriver "github.com/coditary/wuji-core/pkg/driver/grpc"
)

// DriverOption is a selectable Wuji text driver for transcription.
type DriverOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListDrivers returns Wuji drivers that can transcribe audio.
func ListDrivers(ctx context.Context, cfg *taijicfg.Config) ([]DriverOption, error) {
	client, err := dialWuji(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	infos, err := client.ListDrivers(ctx)
	if err != nil {
		return nil, err
	}
	var out []DriverOption
	seen := map[string]struct{}{}
	for _, info := range infos {
		if !driverUsableForSTT(info) {
			continue
		}
		id := strings.TrimSpace(info.ID)
		if id == "" || id == dummy.DriverID {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		name := strings.TrimSpace(info.Name)
		if name == "" {
			name = id
		}
		out = append(out, DriverOption{ID: id, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	wcfg, werr := loadWujiConfig(cfg)
	if werr == nil {
		out = mergeConfiguredDrivers(out, wcfg)
	}
	var taijiRoot string
	if cfg != nil {
		taijiRoot = cfg.Root
	}
	for _, meta := range wujiscan.ScanSTTPlugins(taijiRoot, provider.ResolveWujiRoot(cfg), wcfg) {
		if _, ok := seen[meta.ID]; ok {
			continue
		}
		if !meta.Ready() {
			continue
		}
		seen[meta.ID] = struct{}{}
		out = append(out, DriverOption{ID: meta.ID, Name: meta.DisplayLabel()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func driverUsableForSTT(info wujidriver.Info) bool {
	if !driverSupportsText(info) || isUndesiredSTTDriver(info.ID) {
		return false
	}
	if len(info.TextInputModes) == 0 {
		return true
	}
	for _, mode := range info.TextInputModes {
		if mode == wujidriver.TextInputAudio {
			return true
		}
	}
	return false
}

func driverSupportsText(info wujidriver.Info) bool {
	for _, cap := range info.Capabilities {
		if cap == capability.TextGeneration {
			return true
		}
	}
	return false
}

// ResolveDriver picks the configured driver or Wuji default for text capability.
func ResolveDriver(cfg *taijicfg.Config) string {
	if cfg == nil {
		return ""
	}
	if id := resolveDriverFromList(cfg, nil); id != "" {
		return id
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	drivers, listErr := ListDrivers(ctx, cfg)
	if listErr == nil {
		if id := resolveDriverFromList(cfg, drivers); id != "" {
			return id
		}
	}
	if id := strings.TrimSpace(cfg.ResolvedSTT().Driver); id != "" {
		return id
	}
	return fallbackTextCapabilityDriver(cfg)
}

// resolveDriverFromList picks a usable STT driver from config and an already fetched list.
// It does not dial Wuji again.
func resolveDriverFromList(cfg *taijicfg.Config, drivers []DriverOption) string {
	if cfg != nil {
		stt := cfg.ResolvedSTT()
		if id := strings.TrimSpace(stt.Driver); id != "" && !isUndesiredSTTDriver(id) {
			return id
		}
		if id := capabilitySTTDriver(cfg); id != "" {
			return id
		}
	}
	if drivers != nil {
		if pick := pickPreferredDriver(drivers); pick != "" && !isUndesiredSTTDriver(pick) {
			return pick
		}
		return fallbackTextCapabilityDriver(cfg)
	}
	return ""
}

func capabilitySTTDriver(cfg *taijicfg.Config) string {
	wujiCfg, err := loadWujiConfig(cfg)
	if err != nil || wujiCfg == nil || wujiCfg.CapabilityDrivers == nil {
		return ""
	}
	id := strings.TrimSpace(wujiCfg.CapabilityDrivers["stt"])
	if id == "" || isUndesiredSTTDriver(id) {
		return ""
	}
	return id
}

func fallbackTextCapabilityDriver(cfg *taijicfg.Config) string {
	wujiCfg, err := loadWujiConfig(cfg)
	if err != nil || wujiCfg == nil {
		return ""
	}
	if cap := strings.TrimSpace(wujiCfg.DriverForCapability(capability.TextGeneration)); cap != "" && !isUndesiredSTTDriver(cap) {
		return cap
	}
	defaultDriver := strings.TrimSpace(wujiCfg.DefaultDriver)
	resolved := core.ResolveDriverID(wujiCfg, defaultDriver, "", capability.TextGeneration)
	if !isUndesiredSTTDriver(resolved) {
		return resolved
	}
	return ""
}

// transcribeWujiFile sends audio to Wuji GenerateText (same path as `wuji text --audio`).
func transcribeWujiFile(ctx context.Context, cfg *taijicfg.Config, audioPath string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config not loaded")
	}
	sttCfg := cfg.ResolvedSTT()
	driverID := ResolveDriver(cfg)
	if driverID == "" {
		return "", fmt.Errorf("no STT driver configured (set stt.driver in .taiji/config.yaml or Wuji capability_drivers.text)")
	}
	beam, err := ParseQuality(sttCfg.Quality)
	if err != nil {
		return "", err
	}
	trim := sttCfg.TrimSilenceOrDefault() || sttCfg.SilenceLevel > 0

	req := wujidriver.TextRequest{
		InputMode:    wujidriver.TextInputAudio,
		MediaPath:    audioPath,
		Language:     TranscriptionLanguage(sttCfg.Language),
		Model:        strings.TrimSpace(sttCfg.Model),
		BeamSize:     beam,
		VADEnabled:   trim,
		VADThreshold: sttCfg.SilenceLevel,
	}

	client, err := dialWuji(ctx, cfg)
	if err != nil {
		return "", err
	}
	defer client.Close()
	if err := client.EnsureDriver(ctx, driverID); err != nil {
		return "", err
	}
	resp, err := client.GenerateText(ctx, driverID, req)
	if err != nil && isStaleDriverConnErr(err) {
		endpoint := wujiDriverEndpoint(cfg, driverID)
		if endpoint != "" {
			if direct, dErr := grpcdriver.Connect(ctx, endpoint); dErr == nil {
				defer direct.Close()
				resp, err = direct.GenerateText(ctx, req)
			}
		}
	}
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(resp.Text)
	if text == "" {
		return "", fmt.Errorf("empty transcription")
	}
	return text, nil
}

func isStaleDriverConnErr(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "client connection is closing") ||
		strings.Contains(lower, "transport is closing") ||
		strings.Contains(lower, "connection refused")
}

func wujiDriverEndpoint(cfg *taijicfg.Config, driverID string) string {
	driverID = strings.TrimSpace(driverID)
	if driverID == "" {
		return ""
	}
	if wcfg, err := loadWujiConfig(cfg); err == nil && wcfg != nil {
		if ep := strings.TrimSpace(wcfg.DriverGRPCAddr(driverID)); ep != "" {
			return ep
		}
	}
	root := provider.ResolveWujiRoot(cfg)
	sock := filepath.Join(root, "run", "drivers", driverID+".sock")
	if _, err := os.Stat(sock); err == nil {
		return "unix://" + sock
	}
	return ""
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
	wcfg, err := wujicfg.Load()
	if err != nil {
		return nil, err
	}
	return wcfg, nil
}
