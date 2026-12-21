package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLANBindDoesNotRequireStaticToken(t *testing.T) {
	if err := ValidateListenAddr("0.0.0.0:7331", Options{LAN: true}); err != nil {
		t.Fatal(err)
	}
}

func TestLANRejectsPublicClientIP(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.opts.LAN = true
	srv.opts.PairingCode = "PAIRCODE1234"
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.RemoteAddr = "8.8.8.8:1234"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestLANLoopbackSkipsPairing(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.opts.LAN = true
	srv.opts.PairingCode = "PAIRCODE1234"

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("loopback status=%d body=%s", rr.Code, rr.Body.String())
	}

	phone := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	phone.RemoteAddr = "192.168.1.20:9"
	rr = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, phone)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unpaired phone status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestLANPairingIssuesCookieAndUnlocksAPI(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.opts.LAN = true
	srv.opts.PairingCode = "PAIRCODE1234"
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	phone := httptest.NewRequest(http.MethodGet, "/api/v1/sidebar", nil)
	phone.RemoteAddr = "192.168.1.20:9"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, phone)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("sidebar without pair status=%d body=%s", rr.Code, rr.Body.String())
	}

	body, _ := json.Marshal(map[string]string{"code": "wrong"})
	bad, err := http.Post(ts.URL+"/api/v1/pair", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(bad.Body)
	_ = bad.Body.Close()
	if bad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad pair status=%d", bad.StatusCode)
	}

	body, _ = json.Marshal(map[string]string{"code": "PAIRCODE1234"})
	ok, err := http.Post(ts.URL+"/api/v1/pair", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(ok.Body)
	_ = ok.Body.Close()
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("pair status=%d", ok.StatusCode)
	}
	var cookie *http.Cookie
	for _, c := range ok.Cookies() {
		if c.Name == sessionCookieName {
			cookie = c
		}
	}
	if cookie == nil || cookie.Value == "" {
		t.Fatal("missing session cookie")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.RemoteAddr = "192.168.1.20:9"
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("health with cookie status=%d body=%s", rr.Code, rr.Body.String())
	}

	secondBody, _ := json.Marshal(map[string]string{"code": "PAIRCODE1234"})
	second, err := http.Post(ts.URL+"/api/v1/pair", "application/json", bytes.NewReader(secondBody))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(second.Body)
	_ = second.Body.Close()
	if second.StatusCode != http.StatusOK {
		t.Fatalf("second pair status=%d", second.StatusCode)
	}
	var secondCookie *http.Cookie
	for _, c := range second.Cookies() {
		if c.Name == sessionCookieName {
			secondCookie = c
		}
	}
	if secondCookie == nil || secondCookie.Value == "" || secondCookie.Value == cookie.Value {
		t.Fatal("second device must get its own session cookie")
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.RemoteAddr = "192.168.1.21:9"
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("first device after second pair status=%d", rr.Code)
	}
}

func TestCheckWSOriginAllowsPrivateLAN(t *testing.T) {
	if !checkWSOrigin("http://192.168.178.42:7331", true) {
		t.Fatal("expected private LAN origin")
	}
	if checkWSOrigin("http://192.168.178.42:7331", false) {
		t.Fatal("LAN origin must stay blocked without LAN mode")
	}
	if checkWSOrigin("https://evil.example.com", true) {
		t.Fatal("public origin must stay blocked in LAN mode")
	}
}
