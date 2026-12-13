package auth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
)

func TestUpgrade8124StagedRotationKeepsIdentityUntilAuthoritativeCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codex.json")
	if err := os.WriteFile(path, []byte(precisionCredentialJSON), 0600); err != nil {
		t.Fatal(err)
	}
	before := decodePrecisionCredential(t, path)
	after := CloneMetadata(before)
	after["access_token"], after["refresh_token"] = "rotated-access", "rotated-refresh"
	after[codex.CredentialIdentityNamespaceMetadataKey] = codex.NewCredentialIdentityNamespace()
	patch := codex.NewCredentialRefreshPatch(before, after, true, false)
	auth := &Auth{Provider: "codex", Metadata: after, CodexRefreshPatch: patch, Storage: &codex.CodexTokenStorage{}}
	clone := auth.Clone()
	if handled, err := StageCodexAuthFile(t.Context(), path, auth); !handled || err != nil {
		t.Fatalf("stage returned handled=%t err=%v", handled, err)
	}
	if !clone.CodexRefreshPatch.Pending() || auth.CodexRefreshPatch != patch || auth.Storage == nil {
		t.Fatal("writing the local mirror acknowledged a remote rotation")
	}
	saved := decodePrecisionCredential(t, path)
	for _, data := range []map[string]any{auth.Metadata, saved} {
		if data["refresh_token"] != "rotated-refresh" || data["proxy_url"] != "direct" ||
			data[codex.CredentialIdentityNamespaceMetadataKey] != before[codex.CredentialIdentityNamespaceMetadataKey] {
			t.Fatal("staging lost the rotation, credential route, or durable identity")
		}
	}
	auth.CommitCodexRefresh()
	if clone.CodexRefreshPatch.Pending() || auth.CodexRefreshPatch != nil || auth.Storage != nil {
		t.Fatal("authoritative commit did not acknowledge the rotation and release the snapshot")
	}
}
