package pluginhost

import (
	"path/filepath"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestV8125PluginAuthKindAndFileControlsShareFinalizedStorage(t *testing.T) {
	parsed := []pluginapi.AuthData{
		{
			ID:          "static",
			Provider:    "codex",
			Attributes:  map[string]string{coreauth.AttributeAPIKey: "synthetic-private-key"},
			Metadata:    map[string]any{"proxy_url": "direct", "codex_identity_namespace": "stale"},
			StorageJSON: []byte(`{"child":"static","concurrency_limit":1}`),
		},
		{
			ID:          "siwc",
			Provider:    "codex",
			StorageJSON: []byte(`{"child":"siwc","use_siwc":true}`),
		},
	}
	host, _, dir := multiControlsHostV827(t, &parsed)
	raw := []byte(`{"type":"codex","auth_kind":"apikey","proxy_url":"socks5://parent.invalid:1080","codex_identity_namespace":"source","codex_identity_version":1,"concurrency_limit":4}`)
	auths, errBuild := host.buildAuthsFromFileData(t.Context(), filepath.Join(dir, "expanded.json"), raw)
	if errBuild != nil || len(auths) != 2 {
		t.Fatalf("expanded auth count=%d, err=%v", len(auths), errBuild)
	}
	for _, a := range auths {
		wantKind, wantProxy := coreauth.AuthKindAPIKey, "direct"
		if a.ID == "siwc" {
			wantKind, wantProxy = coreauth.AuthKindOAuth, "socks5://parent.invalid:1080"
		}
		if a.AuthKind() != wantKind || a.Attributes[coreauth.AttributeAuthKind] != wantKind || a.ProxyURL != wantProxy || coreauth.EffectiveConcurrencyLimit(a) != 4 {
			t.Fatalf("%s lost its auth kind, route or file concurrency limit", a.ID)
		}
		var saved map[string]any
		if errDecode := json.Unmarshal(storageJSONFromAuth(a), &saved); errDecode != nil {
			t.Fatal(errDecode)
		}
		if saved["child"] != a.ID || saved[coreauth.AttributeAuthKind] != coreauth.AuthKindAPIKey || saved[codex.CredentialIdentityNamespaceMetadataKey] != "source" || saved["concurrency_limit"] != float64(4) {
			t.Fatalf("%s has stale or mixed plugin storage", a.ID)
		}
		if a.ID == "static" {
			if entry := host.buildHostAuthFileEntry(a); entry == nil || entry.AccountType != "api_key" || entry.Account != "" {
				t.Fatal("static credential account must be redacted")
			}
		}
	}
}
