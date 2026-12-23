package web

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
)

const (
	AndroidAppPackage  = "dev.coditary.taiji"
	AndroidAppScheme   = "taiji"
	AndroidAppUAToken  = "TaijiAndroid"
	apkBuildMetaAsset  = "assets/taiji-build.json"
)

// APKBuildMetadata describes build metadata baked into the APK at Gradle build time.
type APKBuildMetadata struct {
	VersionCode int    `json:"version_code"`
	VersionName string `json:"version_name"`
	BuildID     string `json:"build_id"`
}

// MobileStatusResponse is returned by GET /api/v1/mobile/status.
type MobileStatusResponse struct {
	LAN            bool   `json:"lan"`
	APKAvailable   bool   `json:"apk_available"`
	APKVersionCode int    `json:"apk_version_code,omitempty"`
	APKVersionName string `json:"apk_version_name,omitempty"`
	APKBuildID     string `json:"apk_build_id,omitempty"`
	ServerID       string `json:"server_id"`
	ServerName     string `json:"server_name"`
	AppPackage     string `json:"app_package"`
	AppScheme      string `json:"app_scheme"`
}

// ReadAPKBuildMetadata extracts assets/taiji-build.json from an Android APK if present.
func ReadAPKBuildMetadata(apkPath string) APKBuildMetadata {
	if strings.TrimSpace(apkPath) == "" {
		return APKBuildMetadata{}
	}
	zr, err := zip.OpenReader(apkPath)
	if err != nil {
		return APKBuildMetadata{}
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.Name != apkBuildMetaAsset {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return APKBuildMetadata{}
		}
		defer rc.Close()
		raw, err := io.ReadAll(io.LimitReader(rc, 64*1024))
		if err != nil {
			return APKBuildMetadata{}
		}
		var meta APKBuildMetadata
		if err := json.Unmarshal(raw, &meta); err != nil {
			return APKBuildMetadata{}
		}
		meta.VersionName = strings.TrimSpace(meta.VersionName)
		meta.BuildID = strings.TrimSpace(meta.BuildID)
		return meta
	}
	return APKBuildMetadata{}
}

// ServerID returns the stable LAN server identifier.
func (s *Server) ServerID() string {
	return s.devices.ServerID()
}

func (s *Server) serverName() string {
	if name := strings.TrimSpace(s.opts.ServerName); name != "" {
		return name
	}
	if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
		return strings.TrimSpace(h)
	}
	return "Taiji"
}

// ResolveAPKPath locates the pre-built base Taiji Android APK if available.
func (s *Server) ResolveAPKPath() string {
	candidates := []string{
		strings.TrimSpace(s.opts.APKPath),
		strings.TrimSpace(os.Getenv("TAIJI_ANDROID_APK")),
	}
	if stateDir := taijicfg.GlobalStateDir(); stateDir != "" {
		candidates = append(candidates, filepath.Join(stateDir, "taiji.apk"))
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "share", "taiji", "taiji.apk"),
			filepath.Join(exeDir, "..", "share", "taiji", "taiji.apk"),
			filepath.Join(exeDir, "taiji.apk"),
		)
	}
	candidates = append(candidates,
		filepath.Join("taiji-android", "dist", "taiji.apk"),
		filepath.Join("..", "taiji-android", "dist", "taiji.apk"),
	)
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p
		}
	}
	return ""
}

func (s *Server) handleMobileStatus(w http.ResponseWriter, _ *http.Request) {
	apkPath := s.ResolveAPKPath()
	meta := ReadAPKBuildMetadata(apkPath)
	writeJSON(w, http.StatusOK, MobileStatusResponse{
		LAN:            s.opts.LAN,
		APKAvailable:   apkPath != "",
		APKVersionCode: meta.VersionCode,
		APKVersionName: meta.VersionName,
		APKBuildID:     meta.BuildID,
		ServerID:       s.devices.ServerID(),
		ServerName:     s.serverName(),
		AppPackage:     AndroidAppPackage,
		AppScheme:      AndroidAppScheme,
	})
}

func (s *Server) handleDownloadAPK(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeJSON(w, http.StatusUnauthorized, APIError{Error: "authentication required", Code: "unauthorized"})
		return
	}
	apkPath := s.ResolveAPKPath()
	if apkPath == "" {
		writeJSON(w, http.StatusNotFound, APIError{
			Error: "Taiji Android APK not built yet — run `make build-android` on the computer",
			Code:  "not_found",
		})
		return
	}
	baseAPK, err := os.ReadFile(apkPath)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: "failed to read base APK", Code: "internal"})
		return
	}

	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = s.opts.Addr
	}

	var token string
	if p.IsAdmin() {
		token = s.devices.IssueToken()
	} else {
		token = s.devices.IssueTokenForUser(p.UserID, p.Username, p.Role)
	}

	boot := APKBootstrap{
		ServerURL:  fmt.Sprintf("%s://%s", scheme, host),
		Token:      token,
		ServerID:   s.devices.ServerID(),
		ServerName: s.serverName(),
	}
	payload, err := json.Marshal(boot)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: "failed to encode bootstrap config", Code: "internal"})
		return
	}

	personalized, err := InjectAPKBootstrap(baseAPK, payload)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: fmt.Sprintf("failed to personalize APK: %v", err), Code: "internal"})
		return
	}

	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="Taiji.apk"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(personalized)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(personalized)
}

// handlePairLanding routes QR code scans on Android into the installed Taiji app
// when present, or falls back directly to the Taiji Web UI in the browser.
func (s *Server) handlePairLanding(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	ua := r.Header.Get("User-Agent")
	webTarget := "/"
	if code != "" {
		webTarget = "/?code=" + url.QueryEscape(code)
	}

	isAndroid := strings.Contains(ua, "Android")
	isNativeApp := strings.Contains(ua, AndroidAppUAToken)
	forceWeb := r.URL.Query().Get("web") == "1"

	if !isAndroid || isNativeApp || forceWeb || code == "" {
		http.Redirect(w, r, webTarget, http.StatusFound)
		return
	}

	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = s.opts.Addr
	}
	fallbackAbs := fmt.Sprintf("%s://%s/?code=%s&web=1", scheme, host, url.QueryEscape(code))
	intentURL := fmt.Sprintf(
		"intent://%s/pair?code=%s#Intent;scheme=%s;package=%s;S.browser_fallback_url=%s;end",
		host,
		url.QueryEscape(code),
		AndroidAppScheme,
		AndroidAppPackage,
		url.QueryEscape(fallbackAbs),
	)

	intentJSON, _ := json.Marshal(intentURL)
	fallbackJSON, _ := json.Marshal(fallbackAbs)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
  <meta name="theme-color" content="#1a1b26" />
  <title>Opening Taiji…</title>
  <style>
    body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#1a1b26;color:#c0caf5;font-family:system-ui,-apple-system,sans-serif;padding:24px;box-sizing:border-box}
    .card{max-width:360px;width:100%%;text-align:center;background:#24283b;border:1px solid #414868;border-radius:14px;padding:24px}
    h1{margin:0 0 8px;font-size:20px}
    p{margin:0 0 20px;color:#9aa5ce;font-size:14px;line-height:1.45}
    .btn{display:block;width:100%%;box-sizing:border-box;padding:12px 16px;border-radius:10px;text-decoration:none;font-weight:600;font-size:15px;margin-bottom:10px}
    .primary{background:#7aa2f7;color:#1a1b26}
    .secondary{background:#1a1b26;color:#c0caf5;border:1px solid #414868;margin-bottom:0}
  </style>
</head>
<body>
  <div class="card">
    <h1>Taiji</h1>
    <p>Opening the Taiji app if installed, or continuing in your browser…</p>
    <a class="btn primary" href="%s">Open in Taiji App</a>
    <a class="btn secondary" href="%s">Continue in Browser</a>
  </div>
  <script>
    (function () {
      var intentUrl = %s;
      var fallbackUrl = %s;
      var leftPage = false;
      document.addEventListener('visibilitychange', function () {
        if (document.hidden) leftPage = true;
      });
      window.addEventListener('pagehide', function () { leftPage = true; });
      try { window.location.replace(intentUrl); } catch (e) {}
      setTimeout(function () {
        if (!leftPage) window.location.replace(fallbackUrl);
      }, 900);
    })();
  </script>
</body>
</html>`,
		html.EscapeString(intentURL),
		html.EscapeString(fallbackAbs),
		string(intentJSON),
		string(fallbackJSON),
	)
}
