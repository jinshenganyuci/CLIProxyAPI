package auth

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestUpgrade8125CodexPluginFileKindAndRefresh(t *testing.T) {
	previous := currentPluginAuthParser()
	t.Cleanup(func() { RegisterPluginAuthParser(previous) })
	for _, tc := range []struct {
		name, pluginKind, useSIWC, wantKind string
		override, canRefresh                bool
	}{
		{"api-key", "", "false", coreauth.AuthKindAPIKey, false, false},
		{"siwc", "", "true", coreauth.AuthKindOAuth, false, true},
		{"plugin-oauth", "oauth2", "false", coreauth.AuthKindOAuth, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "codex.json")
			namespace := codex.NewCredentialIdentityNamespace()
			raw := []byte(`{"type":"codex","auth_kind":"api-key","use_siwc":` + tc.useSIWC + `,"proxy_url":"direct","concurrency_limit":3,"codex_identity_version":1,"codex_identity_namespace":"` + namespace + `","access_token":"old","refresh_token":"old-ref"}`)
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			storage := &codex.CodexTokenStorage{}
			RegisterPluginAuthParser(fileStoreMultiAuthParserFunc(func(_ context.Context, req pluginapi.AuthParseRequest) ([]*coreauth.Auth, bool, error) {
				return []*coreauth.Auth{{
					ID: req.FileName, Provider: "codex", Storage: storage,
					Attributes: map[string]string{coreauth.AttributeAuthKind: tc.pluginKind},
					Metadata:   map[string]any{"type": "codex", "access_token": "old", "refresh_token": "old-ref"},
				}}, true, nil
			}))
			store := NewFileTokenStore()
			store.SetBaseDir(dir)
			auth, errRead := store.readAuthFile(path, dir)
			if errRead != nil || auth == nil {
				t.Fatalf("reading plugin credential: %v", errRead)
			}
			if auth.AuthKind() != tc.wantKind || auth.Attributes[coreauth.AttributeAuthKind] != tc.wantKind ||
				(auth.Attributes["plugin_oauth_override"] == "true") != tc.override {
				t.Fatal("file and plugin auth kinds did not resolve as expected")
			}
			if auth.ProxyURL != "direct" || auth.Attributes["concurrency_limit"] != "3" {
				t.Fatal("file route or concurrency limit was lost")
			}
			for _, metadata := range []map[string]any{auth.Metadata, storage.Metadata} {
				id, _, errID := codex.ParseCredentialIdentity(metadata)
				if errID != nil || id.String() != namespace || metadata["auth_kind"] != "api-key" {
					t.Fatal("plugin snapshot lost the file identity or raw auth kind")
				}
			}
			after := coreauth.CloneMetadata(auth.Metadata)
			after["access_token"], after["refresh_token"] = "new", "new-ref"
			patch := codex.NewCredentialRefreshPatchForChanges(auth.Metadata, after)
			patch.SetAllowDiskAPIKeyMetadata(auth.Attributes["plugin_oauth_override"] == "true")
			if patch.CanApplyTo(auth.Metadata) != tc.canRefresh {
				t.Fatal("refresh permission disagrees with the file auth kind")
			}
			auth.Metadata, auth.CodexRefreshPatch = after, patch
			if _, errSave := store.Save(t.Context(), auth); errSave != nil {
				t.Fatal(errSave)
			}
			saved := readCodexRefreshFixture(t, path)
			want := "old-ref"
			if tc.canRefresh {
				want = "new-ref"
			}
			if saved["refresh_token"] != want || saved["auth_kind"] != "api-key" || saved["proxy_url"] != "direct" ||
				saved[codex.CredentialIdentityNamespaceMetadataKey] != namespace {
				t.Fatal("refresh wrote a disallowed rotation or changed file-owned settings")
			}
		})
	}
}
