package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LinearBits/linear-bits/shared/learncontract/httpport"
	"github.com/LinearBits/linear-bits/shared/serviceauth"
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
