package auth

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpgrade8125LegacyCodexRefreshRequiresOriginalPluginOverride(t *testing.T) {
	for _, tc := range []struct {
		name, pluginKind, fileKind string
		owned, rotateDisk, allowed bool
	}{
		{"explicit-plugin-oauth", "oauth2", "api-key", true, false, true},
		{"unmodified-api-key", "", "api-key", true, false, false},
		{"late-api-key-switch", "oauth", "oauth", true, false, false},
		{"not-plugin-owned", "oauth", "api-key", false, false, false},
		{"concurrent-rotation", "oauth", "api-key", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "codex.json")
			diskAccess := "old"
			if tc.rotateDisk {
				diskAccess = "newer"
			}
			raw := []byte(`{"type":"codex","auth_kind":"api-key","access_token":"` + diskAccess + `","refresh_token":"original","proxy_url":"direct"}`)
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			initial := &Auth{
				ID: "codex.json", FileName: "codex.json", Provider: "codex", Status: StatusActive, ProxyURL: "direct",
				Attributes: map[string]string{AttributePath: path, AttributeAuthKind: tc.pluginKind},
				Metadata:   map[string]any{"type": "codex", "access_token": "old", "refresh_token": "original", "proxy_url": "direct"},
			}
			if tc.owned {
				initial.Attributes[AttributePluginOwned] = "true"
			}
			InheritFileAuthKind(initial, map[string]any{"auth_kind": tc.fileKind})
			initial.Attributes[AttributeAuthKind] = ResolveFileAuthKind(initial)
			manager := NewManager(&bindingFileStore{path: path}, nil, nil)
			base, errRegister := manager.Register(WithSkipPersist(t.Context()), initial)
			if errRegister != nil {
				t.Fatal(errRegister)
			}
			updated := base.Clone()
			updated.Metadata["access_token"] = "rotated"
			updated.Attributes[AttributeAuthKind] = AuthKindOAuth
			updated.Attributes[AttributePluginOwned] = "true"
			updated.Attributes["plugin_oauth_override"] = "true"
			result, errRefresh := manager.UpdateRefreshedAuth(t.Context(), base, updated)
			if errRefresh != nil || result == nil {
				t.Fatalf("refresh returned no credential: %v", errRefresh)
			}
			for _, key := range []string{AttributePluginOwned, "plugin_oauth_override"} {
				if result.Attributes[key] != base.Attributes[key] {
					t.Fatalf("refresh changed the original %s marker", key)
				}
			}
			saved := decodePrecisionCredential(t, path)
			if tc.allowed {
				diskAccess = "rotated"
			}
			if saved["access_token"] != diskAccess || saved["auth_kind"] != "api-key" || saved["proxy_url"] != "direct" {
				t.Fatal("refresh ignored the original file kind, version, or plugin override")
			}
		})
	}
}
