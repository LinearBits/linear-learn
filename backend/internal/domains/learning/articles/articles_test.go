package articles

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestParseExpectedUpdatedAt(t *testing.T) {
	if got, err := parseExpectedUpdatedAt("  "); err != nil || got != nil {
		t.Fatalf("empty = (%v, %v), want (nil, nil)", got, err)
	}
	if _, err := parseExpectedUpdatedAt("not-a-timestamp"); !errors.Is(err, ErrInvalidArticleInput) {
		t.Fatalf("malformed err = %v, want ErrInvalidArticleInput", err)
	}
	got, err := parseExpectedUpdatedAt("2026-12-31T10:20:30.123456Z")
	if err != nil || got == nil || got.Year() != 2026 {
		t.Fatalf("valid = (%v, %v)", got, err)
	}
}

func TestWriteMutationErrorStatusAndNoLeak(t *testing.T) {
	cases := []struct {
		err     error
		want    int
		noMatch string
	}{
		{ErrInvalidArticleInput, http.StatusBadRequest, ""},
		{ErrArticleNotFound, http.StatusNotFound, ""},
		{ErrArticleConflict, http.StatusConflict, ""},
		{errors.New("pq: secret internal detail"), http.StatusInternalServerError, "secret internal detail"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/admin/youtube/articles/x", nil)
		writeMutationError(rec, req, tc.err)
		if rec.Code != tc.want {
			t.Fatalf("err=%v status=%d want %d body=%s", tc.err, rec.Code, tc.want, rec.Body.String())
		}
		if tc.noMatch != "" && strings.Contains(rec.Body.String(), tc.noMatch) {
			t.Fatalf("leaked internal error in body: %s", rec.Body.String())
		}
	}
}
