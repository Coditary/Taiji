package web

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildSyntheticSignedAPK constructs a minimal valid ZIP containing an APK
// Signature Scheme v2 Signing Block (and optional 4096-byte Verity padding).
func buildSyntheticSignedAPK(t *testing.T, withVerityPadding bool) []byte {
	t.Helper()
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("fake-manifest")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := zipBuf.Bytes()

	eocdOff := bytes.LastIndex(raw, []byte{0x50, 0x4b, 0x05, 0x06})
	if eocdOff < 0 {
		t.Fatal("missing EOCD")
	}
	cdOff := binary.LittleEndian.Uint32(raw[eocdOff+16 : eocdOff+20])

	// Build APK Signing Block with a dummy v2 signature entry (ID 0x7109871a).
	var pairs bytes.Buffer
	v2Val := []byte("dummy-v2-signature-payload")
	_ = binary.Write(&pairs, binary.LittleEndian, uint64(4+len(v2Val)))
	_ = binary.Write(&pairs, binary.LittleEndian, uint32(0x7109871a))
	pairs.Write(v2Val)

	if withVerityPadding {
		// Pad total signing block (8 + pairs + 24) to 4096 bytes.
		curTotal := 8 + pairs.Len() + 24
		rem := curTotal % 4096
		need := (4096 - rem) % 4096
		if need < 12 {
			need += 4096
		}
		padPayloadLen := need - 12
		_ = binary.Write(&pairs, binary.LittleEndian, uint64(4+padPayloadLen))
		_ = binary.Write(&pairs, binary.LittleEndian, uint32(apkVerityPaddingBlockID))
		pairs.Write(make([]byte, padPayloadLen))
	}

	sizeOfBlock := uint64(pairs.Len() + 24)
	var block bytes.Buffer
	_ = binary.Write(&block, binary.LittleEndian, sizeOfBlock)
	block.Write(pairs.Bytes())
	_ = binary.Write(&block, binary.LittleEndian, sizeOfBlock)
	block.WriteString("APK Sig Block 42")

	var out bytes.Buffer
	out.Write(raw[:cdOff])
	out.Write(block.Bytes())
	out.Write(raw[cdOff:eocdOff])
	eocd := append([]byte(nil), raw[eocdOff:]...)
	binary.LittleEndian.PutUint32(eocd[16:20], cdOff+uint32(block.Len()))
	out.Write(eocd)
	return out.Bytes()
}

func TestAPKBootstrapInjectAndReadRoundTrip(t *testing.T) {
	for _, withPadding := range []bool{false, true} {
		name := "no_verity_padding"
		if withPadding {
			name = "with_verity_padding"
		}
		t.Run(name, func(t *testing.T) {
			base := buildSyntheticSignedAPK(t, withPadding)
			payload := []byte(`{"server_url":"http://192.168.1.42:7331","token":"secret-tok","server_id":"srv-1"}`)

			injected, err := InjectAPKBootstrap(base, payload)
			if err != nil {
				t.Fatalf("InjectAPKBootstrap: %v", err)
			}

			got, err := ReadAPKBootstrap(injected)
			if err != nil {
				t.Fatalf("ReadAPKBootstrap: %v", err)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("payload mismatch: got %q, want %q", got, payload)
			}

			// Verify ZIP central directory is still valid for standard zip reader.
			zr, err := zip.NewReader(bytes.NewReader(injected), int64(len(injected)))
			if err != nil {
				t.Fatalf("injected APK is not a valid ZIP: %v", err)
			}
			if len(zr.File) != 1 || zr.File[0].Name != "AndroidManifest.xml" {
				t.Fatalf("unexpected zip entries: %+v", zr.File)
			}

			// Re-injecting must replace rather than duplicate the bootstrap entry.
			payload2 := []byte(`{"server_url":"http://10.0.0.5:7331","token":"new-tok"}`)
			replaced, err := InjectAPKBootstrap(injected, payload2)
			if err != nil {
				t.Fatalf("second InjectAPKBootstrap: %v", err)
			}
			got2, err := ReadAPKBootstrap(replaced)
			if err != nil {
				t.Fatalf("second ReadAPKBootstrap: %v", err)
			}
			if !bytes.Equal(got2, payload2) {
				t.Fatalf("replaced payload mismatch: got %q, want %q", got2, payload2)
			}
		})
	}
}

func TestPersistentDeviceStoreSurvivesRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "web_lan_state.json")

	srv1 := NewServer(nil, Options{
		LAN:         true,
		PairingCode: "CODE1111",
		StatePath:   statePath,
		ServerName:  "dev-box",
	})
	defer srv1.Shutdown()

	body, _ := json.Marshal(map[string]string{"code": "CODE1111"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pair", bytes.NewReader(body))
	req.RemoteAddr = "192.168.1.50:4444"
	rr := httptest.NewRecorder()
	srv1.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("pair status=%d body=%s", rr.Code, rr.Body.String())
	}

	var pairResp struct {
		OK         bool   `json:"ok"`
		Token      string `json:"token"`
		ServerID   string `json:"server_id"`
		ServerName string `json:"server_name"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &pairResp); err != nil {
		t.Fatal(err)
	}
	if !pairResp.OK || pairResp.Token == "" || pairResp.ServerID == "" || pairResp.ServerName != "dev-box" {
		t.Fatalf("unexpected pair response: %+v", pairResp)
	}

	// Simulate server restart with a brand new pairing code but same state file.
	srv2 := NewServer(nil, Options{
		LAN:         true,
		PairingCode: "CODE2222",
		StatePath:   statePath,
		ServerName:  "dev-box",
	})
	defer srv2.Shutdown()

	// Previously issued bearer token must still work after restart!
	healthReq := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	healthReq.RemoteAddr = "192.168.1.50:5555"
	healthReq.Header.Set("Authorization", "Bearer "+pairResp.Token)
	rr2 := httptest.NewRecorder()
	srv2.Handler().ServeHTTP(rr2, healthReq)
	if rr2.Code != http.StatusOK {
		t.Fatalf("persisted bearer token failed after restart: status=%d body=%s", rr2.Code, rr2.Body.String())
	}

	// ServerID must stay stable across restarts.
	statusReq := httptest.NewRequest(http.MethodGet, "/api/v1/mobile/status", nil)
	statusReq.RemoteAddr = "192.168.1.50:5555"
	rr3 := httptest.NewRecorder()
	srv2.Handler().ServeHTTP(rr3, statusReq)
	if rr3.Code != http.StatusOK {
		t.Fatalf("mobile status failed: status=%d body=%s", rr3.Code, rr3.Body.String())
	}
	var ms MobileStatusResponse
	if err := json.Unmarshal(rr3.Body.Bytes(), &ms); err != nil {
		t.Fatal(err)
	}
	if ms.ServerID != pairResp.ServerID {
		t.Fatalf("server_id changed across restart: got %q, want %q", ms.ServerID, pairResp.ServerID)
	}
}

func TestDownloadPersonalizedAPKIncludesWorkingDeviceToken(t *testing.T) {
	dir := t.TempDir()
	apkPath := filepath.Join(dir, "taiji.apk")
	if err := os.WriteFile(apkPath, buildSyntheticSignedAPK(t, true), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(nil, Options{
		LAN:         true,
		PairingCode: "PAIR9999",
		StatePath:   filepath.Join(dir, "lan_state.json"),
		APKPath:     apkPath,
		ServerName:  "workstation",
	})
	defer srv.Shutdown()

	// Unauthenticated LAN phone cannot download APK.
	unauth := httptest.NewRequest(http.MethodGet, "/api/v1/mobile/taiji.apk", nil)
	unauth.RemoteAddr = "192.168.1.20:1234"
	rrUnauth := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rrUnauth, unauth)
	if rrUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated apk download status=%d, want 401", rrUnauth.Code)
	}

	// Pair first to get a session cookie.
	pairBody, _ := json.Marshal(map[string]string{"code": "PAIR9999"})
	pairReq := httptest.NewRequest(http.MethodPost, "/api/v1/pair", bytes.NewReader(pairBody))
	pairReq.RemoteAddr = "192.168.1.20:1234"
	pairRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(pairRR, pairReq)
	if pairRR.Code != http.StatusOK {
		t.Fatalf("pair status=%d", pairRR.Code)
	}
	var sessionCookie *http.Cookie
	for _, c := range pairRR.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie")
	}

	// Download personalized APK.
	dlReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:7331/api/v1/mobile/taiji.apk", nil)
	dlReq.RemoteAddr = "192.168.1.20:1234"
	dlReq.AddCookie(sessionCookie)
	dlRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(dlRR, dlReq)
	if dlRR.Code != http.StatusOK {
		t.Fatalf("download apk status=%d body=%s", dlRR.Code, dlRR.Body.String())
	}
	if ct := dlRR.Header().Get("Content-Type"); ct != "application/vnd.android.package-archive" {
		t.Fatalf("Content-Type=%q", ct)
	}

	rawPayload, err := ReadAPKBootstrap(dlRR.Body.Bytes())
	if err != nil {
		t.Fatalf("ReadAPKBootstrap: %v", err)
	}
	var boot APKBootstrap
	if err := json.Unmarshal(rawPayload, &boot); err != nil {
		t.Fatalf("unmarshal bootstrap: %v", err)
	}
	if boot.ServerURL != "http://192.168.1.10:7331" {
		t.Fatalf("ServerURL=%q", boot.ServerURL)
	}
	if boot.Token == "" || boot.Token == sessionCookie.Value {
		t.Fatalf("expected fresh dedicated app token, got %q", boot.Token)
	}
	if boot.ServerName != "workstation" || boot.ServerID == "" {
		t.Fatalf("unexpected server identity: %+v", boot)
	}

	// The embedded token must authenticate immediately against /api/v1/health.
	appReq := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	appReq.RemoteAddr = "192.168.1.20:5555"
	appReq.Header.Set("Authorization", "Bearer "+boot.Token)
	appRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(appRR, appReq)
	if appRR.Code != http.StatusOK {
		t.Fatalf("embedded app token rejected: status=%d body=%s", appRR.Code, appRR.Body.String())
	}
}

func TestPairLandingTrampolineForAndroidVsDesktop(t *testing.T) {
	srv := NewServer(nil, Options{LAN: true, PairingCode: "ABCD1234"})
	defer srv.Shutdown()

	// Desktop browser -> direct 302 redirect to /?code=ABCD1234.
	deskReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:7331/pair?code=ABCD1234", nil)
	deskReq.RemoteAddr = "192.168.1.20:1111"
	deskReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Chrome/130.0")
	deskRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(deskRR, deskReq)
	if deskRR.Code != http.StatusFound || deskRR.Header().Get("Location") != "/?code=ABCD1234" {
		t.Fatalf("desktop /pair: status=%d location=%q", deskRR.Code, deskRR.Header().Get("Location"))
	}

	// Android Chrome browser -> HTML trampoline with intent:// and browser_fallback_url.
	andReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:7331/pair?code=ABCD1234", nil)
	andReq.RemoteAddr = "192.168.1.20:1111"
	andReq.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/130.0 Mobile Safari/537.36")
	andRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(andRR, andReq)
	if andRR.Code != http.StatusOK {
		t.Fatalf("android /pair status=%d", andRR.Code)
	}
	html, _ := io.ReadAll(andRR.Body)
	bodyStr := string(html)
	if !strings.Contains(bodyStr, "intent://192.168.1.10:7331/pair?code=ABCD1234") {
		t.Fatalf("missing intent URL in android trampoline: %s", bodyStr)
	}
	if !strings.Contains(bodyStr, "package="+AndroidAppPackage) || !strings.Contains(bodyStr, "S.browser_fallback_url=") {
		t.Fatalf("missing package or fallback URL: %s", bodyStr)
	}

	// Already inside TaijiAndroid WebView -> direct redirect (no intent loop).
	appReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:7331/pair?code=ABCD1234", nil)
	appReq.RemoteAddr = "192.168.1.20:1111"
	appReq.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 TaijiAndroid/1.0")
	appRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(appRR, appReq)
	if appRR.Code != http.StatusFound {
		t.Fatalf("TaijiAndroid /pair should redirect, got %d", appRR.Code)
	}
}

func TestMDNSPacketBuildAndQueryMatch(t *testing.T) {
	cfg := MDNSConfig{
		InstanceName: "Taiji-workstation",
		HostName:     "workstation",
		Port:         7331,
		IP:           net.ParseIP("192.168.1.10").To4(),
		ServerID:     "srv-abc123",
		ServerName:   "workstation",
	}
	resp := buildMDNSResponse(cfg, 0, 120)
	if len(resp) < 32 {
		t.Fatalf("response too short: %d", len(resp))
	}
	// Flags: standard query response (0x8400)
	if flags := binary.BigEndian.Uint16(resp[2:4]); flags != 0x8400 {
		t.Fatalf("flags=0x%04x, want 0x8400", flags)
	}
	// 4 answer records: PTR, SRV, TXT, A
	if anCount := binary.BigEndian.Uint16(resp[6:8]); anCount != 4 {
		t.Fatalf("ANCOUNT=%d, want 4", anCount)
	}
	if !bytes.Contains(resp, []byte("server_id=srv-abc123")) {
		t.Fatal("TXT record missing server_id")
	}
	if !bytes.Contains(resp, []byte{192, 168, 1, 10}) {
		t.Fatal("A record missing IPv4 address")
	}

	// Build a minimal DNS query for _taiji._tcp.local.
	query := buildMDNSQueryForTest(mdnsServiceType)
	if !isTaijiMDNSQuery(query, cfg.instanceFQDN(), cfg.hostFQDN()) {
		t.Fatal("expected _taiji._tcp.local. query to match")
	}
	unrelated := buildMDNSQueryForTest("_http._tcp.local.")
	if isTaijiMDNSQuery(unrelated, cfg.instanceFQDN(), cfg.hostFQDN()) {
		t.Fatal("unrelated service query must not match")
	}
}

func buildMDNSQueryForTest(name string) []byte {
	var buf bytes.Buffer
	// Header: ID=0, Flags=0, QDCOUNT=1, AN=0, NS=0, AR=0
	buf.Write([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	writeDNSName(&buf, name)
	// QTYPE=PTR (12), QCLASS=IN (1)
	buf.Write([]byte{0, 12, 0, 1})
	return buf.Bytes()
}

func TestRealAPKBootstrapInjectWhenBuilt(t *testing.T) {
	apkPath := filepath.Join("..", "..", "..", "..", "taiji-android", "dist", "taiji.apk")
	raw, err := os.ReadFile(apkPath)
	if err != nil {
		t.Skipf("taiji.apk not built yet (%v)", err)
	}
	payload := []byte(`{"server_url":"http://192.168.178.42:7331","token":"real-tok-123","server_id":"srv-real","server_name":"dev"}`)
	injected, err := InjectAPKBootstrap(raw, payload)
	if err != nil {
		t.Fatalf("InjectAPKBootstrap on real APK failed: %v", err)
	}
	got, err := ReadAPKBootstrap(injected)
	if err != nil {
		t.Fatalf("ReadAPKBootstrap on real APK failed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("real APK payload mismatch: got %q, want %q", got, payload)
	}
	if outPath := os.Getenv("TAIJI_TEST_WRITE_INJECTED_APK"); outPath != "" {
		if err := os.WriteFile(outPath, injected, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMobileStatusIncludesAPKMetadata(t *testing.T) {
	dir := t.TempDir()
	apkPath := filepath.Join(dir, "base.apk")

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w1, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w1.Write([]byte("manifest"))
	w2, err := zw.Create("assets/taiji-build.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w2.Write([]byte(`{"version_code":3,"version_name":"0.3.0","build_id":"abc123def456"}`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apkPath, zipBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(nil, Options{
		LAN:         true,
		PairingCode: "CODE1234",
		APKPath:     apkPath,
		ServerName:  "devbox",
	})
	defer srv.Shutdown()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/mobile/status", nil)
	req.RemoteAddr = "192.168.1.20:4321"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}

	var got MobileStatusResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !got.APKAvailable {
		t.Fatal("expected apk_available=true")
	}
	if got.APKVersionCode != 3 || got.APKVersionName != "0.3.0" || got.APKBuildID != "abc123def456" {
		t.Fatalf("unexpected APK metadata: %+v", got)
	}
}

func TestDownloadPersonalizedAPKForRegularUserIssuesUserScopedToken(t *testing.T) {
	dir := t.TempDir()
	apkPath := filepath.Join(dir, "taiji.apk")
	if err := os.WriteFile(apkPath, buildSyntheticSignedAPK(t, true), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(nil, Options{
		LAN:         true,
		PairingCode: "PAIR9999",
		StatePath:   filepath.Join(dir, "lan_state.json"),
		UsersPath:   filepath.Join(dir, "users.json"),
		APKPath:     apkPath,
		ServerName:  "workstation",
	})
	defer srv.Shutdown()

	user, err := srv.users.Create("alice", "secret123", RoleUser)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	userTok := srv.devices.IssueTokenForUser(user.ID, user.Username, user.Role)

	dlReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:7331/api/v1/mobile/taiji.apk", nil)
	dlReq.RemoteAddr = "192.168.1.25:5555"
	dlReq.Header.Set("Authorization", "Bearer "+userTok)
	dlRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(dlRR, dlReq)
	if dlRR.Code != http.StatusOK {
		t.Fatalf("regular user download apk status=%d body=%s, want 200", dlRR.Code, dlRR.Body.String())
	}

	rawPayload, err := ReadAPKBootstrap(dlRR.Body.Bytes())
	if err != nil {
		t.Fatalf("ReadAPKBootstrap: %v", err)
	}
	var boot APKBootstrap
	if err := json.Unmarshal(rawPayload, &boot); err != nil {
		t.Fatalf("unmarshal bootstrap: %v", err)
	}
	if boot.Token == "" {
		t.Fatal("expected non-empty user-scoped token in bootstrap")
	}

	// Verify the embedded token resolves to alice (RoleUser), NEVER RoleAdmin.
	checkReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	checkReq.RemoteAddr = "192.168.1.25:5555"
	checkReq.Header.Set("Authorization", "Bearer "+boot.Token)
	p := srv.resolvePrincipal(checkReq)
	if !p.Authenticated || p.UserID != user.ID || p.Role != RoleUser || p.IsAdmin() {
		t.Fatalf("embedded token principal mismatch: got %+v, want user=%s role=%s (non-admin)", p, user.ID, RoleUser)
	}
}
