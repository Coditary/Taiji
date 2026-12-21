package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIndexResponsesAreNotCachedAndExposeUIBuild(t *testing.T) {
	srv, _ := newTestServer(t)

	for _, path := range []string{"/", "/index.html", "/sessions/abc"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status=%d want 200", path, rec.Code)
		}
		cc := strings.ToLower(rec.Header().Get("Cache-Control"))
		if !strings.Contains(cc, "no-store") || !strings.Contains(cc, "no-cache") {
			t.Fatalf("GET %s: Cache-Control=%q must disable caching (no-store, no-cache)", path, cc)
		}
		if pragma := strings.ToLower(rec.Header().Get("Pragma")); pragma != "no-cache" {
			t.Fatalf("GET %s: Pragma=%q want no-cache", path, pragma)
		}
		if build := strings.TrimSpace(rec.Header().Get("X-Taiji-UI-Build")); build == "" {
			t.Fatalf("GET %s: expected non-empty X-Taiji-UI-Build header", path)
		}
	}
}

func TestMissingAssetReturns404NotIndexHTML(t *testing.T) {
	srv, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/assets/stale-old-bundle-deadbeef.js", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing asset: status=%d want 404 (body=%q)", rec.Code, rec.Body.String())
	}
}

func TestHealthExposesUIBuildMatchingIndexHeaderAndNoStore(t *testing.T) {
	srv, _ := newTestServer(t)

	indexReq := httptest.NewRequest(http.MethodGet, "/", nil)
	indexRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(indexRec, indexReq)
	indexBuild := strings.TrimSpace(indexRec.Header().Get("X-Taiji-UI-Build"))

	healthReq := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	healthRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(healthRec, healthReq)

	if healthRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/health: status=%d want 200", healthRec.Code)
	}
	if cc := strings.ToLower(healthRec.Header().Get("Cache-Control")); !strings.Contains(cc, "no-store") {
		t.Fatalf("GET /api/v1/health: Cache-Control=%q want no-store", cc)
	}

	var payload struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
		UIBuild string `json:"ui_build"`
	}
	if err := json.Unmarshal(healthRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health json: %v", err)
	}
	if payload.UIBuild == "" {
		t.Fatalf("expected non-empty ui_build in /api/v1/health, got %+v", payload)
	}
	if payload.UIBuild != indexBuild {
		t.Fatalf("health ui_build=%q != index X-Taiji-UI-Build=%q", payload.UIBuild, indexBuild)
	}
}
