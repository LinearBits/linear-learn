package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LinearBits/linear-bits/shared/learncontract/httpport"
	"github.com/LinearBits/linear-bits/shared/serviceauth"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	"github.com/LinearBits/linear-learn/internal/platform/domainevents"
	"github.com/LinearBits/linear-learn/internal/platform/featureflags"
)

func TestBuildLearnPrivacyRegistry(t *testing.T) {
	reg, err := buildLearnPrivacyRegistry(nil)
	if err != nil {
		t.Fatalf("buildLearnPrivacyRegistry failed: %v", err)
	}
	if len(reg.ExportQueries()) == 0 {
		t.Fatal("expected Learn privacy export queries to be registered")
	}
	if len(reg.DeclaredErasureRules()) == 0 {
		t.Fatal("expected Learn privacy erasure rules to be registered")
	}
}

func TestStandaloneInternalAPIAuthAndContracts(t *testing.T) {
	const secret = "learn-standalone-test-secret-0123456789"
	verifier, err := newLearnInternalVerifier(standaloneConfig{
		LearnInternalSecret:  secret,
		LearnServiceAudience: "linear-learn",
	})
	if err != nil {
		t.Fatalf("newLearnInternalVerifier: %v", err)
	}
	app := &learnApp{
		flags: featureflags.StaticGate{
			featureflags.Learn:   true,
			featureflags.Plans:   false,
		},
	}
	app.mcpServer = newLearnMCPServer(app)
	reg, err := buildLearnPrivacyRegistry(nil)
	if err != nil {
		t.Fatal(err)
	}
	app.privacyReg = reg

	handler := wrapLearnInternalRoutes(http.NewServeMux(), app, verifier)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	// Unauthenticated internal request must fail closed.
	resp, err := http.Post(srv.URL+"/api/internal/v1/privacy/export", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without service token, got %d", resp.StatusCode)
	}

	// Untrusted issuer must be rejected.
	badSigner, _ := serviceauth.NewSigner(secret, "untrusted-service", time.Minute)
	badClient, _ := httpport.NewBridgeClient(httpport.BridgeConfig{BaseURL: srv.URL, Signer: badSigner, Audience: "linear-learn"})
	if _, err := badClient.Presence(t.Context(), "u1"); err == nil {
		t.Fatal("expected error for untrusted issuer")
	}

	// Core Platform signed bridge requests succeed.
	coreSigner, _ := serviceauth.NewSigner(secret, "linear-core", time.Minute)
	coreClient, _ := httpport.NewBridgeClient(httpport.BridgeConfig{BaseURL: srv.URL, Signer: coreSigner, Audience: "linear-learn"})

	presence, err := coreClient.Presence(t.Context(), "00000000-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatalf("Presence: %v", err)
	}
	if presence.ProfileID != "00000000-0000-0000-0000-000000000001" {
		t.Fatalf("unexpected ProfileID: %q", presence.ProfileID)
	}

	if _, err := coreClient.Search(t.Context(), "00000000-0000-0000-0000-000000000001", "two sum", 10); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if _, err := coreClient.ValueSummary(t.Context(), "00000000-0000-0000-0000-000000000001"); err != nil {
		t.Fatalf("ValueSummary: %v", err)
	}
	if _, err := coreClient.AdminSummary(t.Context()); err != nil {
		t.Fatalf("AdminSummary: %v", err)
	}
	contrib, err := coreClient.MCPDiscover(t.Context(), "00000000-0000-0000-0000-000000000001", nil)
	if err != nil {
		t.Fatalf("MCPDiscover: %v", err)
	}
	if len(contrib.Prompts) == 0 {
		t.Fatal("expected Learn MCP prompts in discovery")
	}
	prompt, err := coreClient.MCPGetPrompt(t.Context(), "00000000-0000-0000-0000-000000000001", nil, "continue_learning", map[string]string{"courseId": "dsa-101"})
	if err != nil || prompt == "" {
		t.Fatalf("MCPGetPrompt = (%q, %v)", prompt, err)
	}

	bundle, err := coreClient.PrivacyExport(t.Context(), "00000000-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatalf("PrivacyExport: %v", err)
	}
	if bundle.Product != "learn" {
		t.Fatalf("PrivacyExport product = %q", bundle.Product)
	}

	eraseRes, err := coreClient.PrivacyErase(t.Context(), "00000000-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatalf("PrivacyErase: %v", err)
	}
	if eraseRes.Product != "learn" {
		t.Fatalf("PrivacyErase product = %q", eraseRes.Product)
	}
}

func TestHasMCPScopeFailsClosed(t *testing.T) {
	if hasMCPScope(nil, scopeLearnRead) {
		t.Fatal("empty scopes must fail closed")
	}
	if hasMCPScope([]string{scopeLearnRead}, "") {
		t.Fatal("empty required scope must fail closed")
	}
	if hasMCPScope([]string{scopeLearnRead}, scopeLearnWrite) {
		t.Fatal("mismatched scope must fail closed")
	}
	if !hasMCPScope([]string{scopeLearnRead}, scopeLearnRead) {
		t.Fatal("exact scope must be allowed")
	}
	if !hasMCPScope([]string{"*"}, scopeLearnWrite) {
		t.Fatal("wildcard scope must be allowed")
	}
}

func TestInternalAPIIssuerRestrictionsAndInvalidCursor(t *testing.T) {
	const secret = "learn-standalone-test-secret-0123456789"
	verifier, err := newLearnInternalVerifier(standaloneConfig{
		LearnInternalSecret:  secret,
		LearnServiceAudience: "linear-learn",
	})
	if err != nil {
		t.Fatal(err)
	}
	app := &learnApp{
		flags: featureflags.StaticGate{featureflags.Learn: true},
	}
	app.mcpServer = newLearnMCPServer(app)
	reg, err := buildLearnPrivacyRegistry(nil)
	if err != nil {
		t.Fatal(err)
	}
	app.privacyReg = reg
	srv := httptest.NewServer(wrapLearnInternalRoutes(http.NewServeMux(), app, verifier))
	t.Cleanup(srv.Close)

	doSigned := func(issuer, scope, method, path, body string) int {
		signer, err := serviceauth.NewSigner(secret, issuer, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		tok, err := signer.Sign(serviceauth.IdentityClaims{Audience: "linear-learn", Scope: scope})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	// ERP cannot call core-only routes, even with a valid erp token.
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/internal/v1/privacy/export", `{"profile_id":"00000000-0000-0000-0000-000000000001"}`},
		{http.MethodPost, "/api/internal/v1/privacy/erase", `{"profile_id":"00000000-0000-0000-0000-000000000001"}`},
		{http.MethodGet, "/api/internal/v1/billing/learn-value/u1", ""},
		{http.MethodGet, "/api/internal/v1/admin/learn/summary", ""},
		{http.MethodPost, "/api/internal/v1/people/learn-presence", `{"profile_id":"u1"}`},
		{http.MethodPost, "/api/internal/v1/events/webhook", `{"topic":"` + domainevents.AccountCreated.Name() + `","profile_id":"u1"}`},
		{http.MethodPost, "/api/internal/v1/search", `{"query":"two sum","limit":5}`},
		{http.MethodPost, "/api/internal/v1/mcp/discover", `{"profile_id":"u1","scopes":["learn:read"]}`},
	} {
		if code := doSigned("linear-erp", "erp", tc.method, tc.path, tc.body); code != http.StatusForbidden {
			t.Fatalf("linear-erp %s %s = %d, want 403", tc.method, tc.path, code)
		}
	}
	// ERP is permitted on catalog-courses and enrollments.
	if code := doSigned("linear-erp", "erp", http.MethodPost, "/api/internal/v1/learn/catalog-courses", `{"course_ids":["c1"]}`); code != http.StatusOK {
		t.Fatalf("linear-erp catalog-courses = %d, want 200", code)
	}
	// Jobs is denied on enrollments and catalog-courses.
	if code := doSigned("linear-jobs", "jobs", http.MethodPost, "/api/internal/v1/learn/catalog-courses", `{"course_ids":["c1"]}`); code != http.StatusForbidden {
		t.Fatalf("linear-jobs catalog-courses = %d, want 403", code)
	}

	// Malformed after_updated_at must return 400 invalid_cursor before querying the repo.
	req := httptest.NewRequest(http.MethodPost, "/api/internal/v1/learn/enrollments/changed-after", bytes.NewBufferString(`{"after_updated_at":"not-a-date","limit":10}`))
	rec := httptest.NewRecorder()
	handleInternalEnrollmentsChangedAfter(&learnApp{learningRepo: &learning.Repository{}}).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("invalid_cursor")) {
		t.Fatalf("invalid_cursor = (%d, %s), want (400, invalid_cursor)", rec.Code, rec.Body.String())
	}
	// Core webhook accepts account.created cleanly with 204.
	if code := doSigned("linear-core", "platform", http.MethodPost, "/api/internal/v1/events/webhook", `{"topic":"`+domainevents.AccountCreated.Name()+`","profile_id":"00000000-0000-0000-0000-000000000001"}`); code != http.StatusNoContent {
		t.Fatalf("account.created webhook = %d, want 204", code)
	}
}
