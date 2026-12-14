package executor

import (
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	coreexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

func TestUpgrade8125CodexProxyRequiresOAuthRouteWithDerivedAPIKey(t *testing.T) {
	cfg := &config.Config{Codex: config.CodexConfig{CredentialProxyPolicy: config.CodexCredentialProxyPolicyRequire}}
	ctx := coreexecutor.WithRequestProxyURL(t.Context(), "http://request.invalid:8080")
	for _, tc := range []struct {
		name, kind, fileKind string
		siwc, apiKey         bool
	}{
		{"explicit-oauth", "oauth2", "api-key", false, false},
		{"metadata-oauth", "", "oauth", false, false},
		{"siwc", "api_key", "apikey", true, false},
		{"explicit-apikey", "api-key", "oauth", false, true},
		{"legacy-apikey", "", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &coreauth.Auth{
				Provider:   "codex",
				Attributes: map[string]string{coreauth.AttributeAPIKey: "synthetic", coreauth.AttributeAuthKind: tc.kind},
				Metadata:   map[string]any{"auth_kind": tc.fileKind, "use_siwc": tc.siwc},
			}
			if codexAuthUsesAPIKey(a) != tc.apiKey {
				t.Fatal("Codex transport classification disagrees with the credential kind")
			}
			errProxy := validateCodexCredentialProxyPolicy(cfg, a, ctx)
			if tc.apiKey {
				if errProxy != nil {
					t.Fatalf("API key incorrectly required an OAuth route: %v", errProxy)
				}
				return
			}
			if errProxy == nil || !strings.Contains(errProxy.Error(), "required") {
				t.Fatalf("OAuth route requirement bypassed with a derived key: %v", errProxy)
			}
			a.ProxyURL = "direct"
			if err := validateCodexCredentialProxyPolicy(cfg, a); err != nil {
				t.Fatalf("explicit direct route rejected: %v", err)
			}
		})
	}
}
