package articles

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LinearBits/linear-bits/shared/httproute"
)

func TestHandlerPublishedWithoutDBReturnsEmptyJSON(t *testing.T) {
	mux := http.NewServeMux()
	NewHandler(nil, nil).Register(httproute.NewRegistry(mux).Module("articles"))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/articles/published", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Articles     []any             `json:"articles"`
		StatusBySlug map[string]string `json:"statusBySlug"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Articles) != 0 || len(body.StatusBySlug) != 0 {
		t.Fatalf("unexpected non-empty payload: %+v", body)
	}
}

func TestRedactStudioKeysDropsInternalStagingFields(t *testing.T) {
	raw := json.RawMessage(`{"body":"ok","isStaged":true,"stagedNote":"internal","isArchived":true}`)
	got := string(redactStudioKeys(raw))
	if got != `{"body":"ok"}` {
		t.Fatalf("got %s, want {\"body\":\"ok\"}", got)
	}
}
