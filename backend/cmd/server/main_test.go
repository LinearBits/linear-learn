package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LinearBits/linear-bits/shared/logging"
	"github.com/LinearBits/linear-learn/internal/platform/config"
	mediaconfig "github.com/LinearBits/linear-learn/internal/platform/media/config"
)

func TestHealthzReadyzAndAPIHealthWithoutDB(t *testing.T) {
	handler := buildHTTPHandler(nil, config.Config{}, mediaconfig.Config{}, nil)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /healthz: %v", err)
	}
	if body["status"] != "ok" || body["scope"] != logging.ScopeLearn {
		t.Fatalf("/healthz body = %+v", body)
	}

	for _, endpoint := range []string{"/readyz", "/api/health"} {
		req = httptest.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503", endpoint, rec.Code)
		}
	}
}

func TestSPADistDirServesStandaloneRoutes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><html><body>Learn SPA</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SPA_DIST_DIR", dir)

	handler := buildHTTPHandler(nil, config.Config{}, mediaconfig.Config{}, nil)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/learn/problems/two-sum", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Learn SPA") {
		t.Fatalf("/learn route status=%d body=%q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/unknown", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/api/unknown status=%d, want 404", rec.Code)
	}
}
