package auth

import (
	"io"
	"net/http"
	"strings"
	"testing"

	codexauth "github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestUpgrade8124RefreshCodexOuterKeepsOmittedIdentity(t *testing.T) {
	storage := &codexauth.CodexTokenStorage{
		AccessToken: "old-access", RefreshToken: "old-refresh",
		PlanType: "pro", IDToken: "old-id", Email: "test@example.invalid", AccountID: "account",
		IdentityVersion: codexauth.CredentialIdentityCurrentVersion, IdentityNamespace: codexauth.NewCredentialIdentityNamespace(),
	}
	grant := &coreauth.Auth{Provider: "codex", Storage: storage, Metadata: map[string]any{
		"access_token": storage.AccessToken, "refresh_token": storage.RefreshToken, "plan_type": storage.PlanType,
		"id_token": storage.IDToken, "email": storage.Email, "account_id": storage.AccountID,
		codexauth.CredentialIdentityNamespaceMetadataKey: storage.IdentityNamespace,
	}}
	svc := NewCodexGrantClient(nil, "direct", &http.Client{Transport: stubRoundTripper(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Request: req,
			Body: io.NopCloser(strings.NewReader(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))}, nil
	})})
	svc.SetRefreshJournal(&codexauth.FileRefreshJournal{Dir: t.TempDir()})
	if refreshed, err := RefreshCodexOuter(t.Context(), svc, grant, storage.RefreshToken); err != nil || !refreshed {
		t.Fatalf("refresh: refreshed=%t err=%v", refreshed, err)
	}
	if grant.Metadata["access_token"] != "new-access" || grant.Metadata["refresh_token"] != "new-refresh" ||
		grant.Metadata["plan_type"] != "pro" || grant.Attributes["plan_type"] != "pro" ||
		grant.Metadata["id_token"] != storage.IDToken || grant.Metadata["email"] != storage.Email ||
		grant.Metadata["account_id"] != storage.AccountID || grant.Metadata[codexauth.CredentialIdentityNamespaceMetadataKey] != storage.IdentityNamespace {
		t.Fatal("shared grant refresh lost the rotation or overwrote identity metadata")
	}
	updated, _ := grant.Storage.(*codexauth.CodexTokenStorage)
	if updated == nil || updated == storage || updated.RefreshToken != "new-refresh" ||
		updated.PlanType != "pro" || updated.Email != storage.Email || updated.IDToken != storage.IDToken || updated.IdentityNamespace != storage.IdentityNamespace {
		t.Fatal("refreshed storage did not retain the credential identity")
	}
}
