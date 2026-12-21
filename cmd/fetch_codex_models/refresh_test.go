package main

import (
	"io"
	"net/http"
	"strings"
	"testing"

	sdkauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/auth"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

type catalogRefreshTransport func(*http.Request) (*http.Response, error)

func (f catalogRefreshTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRefreshCatalogAccessTokenPersistsRotation(t *testing.T) {
	ctx := t.Context()
	store := sdkauth.NewFileTokenStore()
	store.SetBaseDir(t.TempDir())
	initial := &coreauth.Auth{ID: "codex.json", FileName: "codex.json", Provider: "codex", Metadata: map[string]any{
		"type": "codex", "id_token": "existing-id", "plan_type": "pro",
		"access_token": "old-access", "refresh_token": "old-refresh", "expired": "2000-01-01T00:00:00Z",
	}}
	if _, errSave := store.Save(ctx, initial); errSave != nil {
		t.Fatal(errSave)
	}
	records, errList := store.List(ctx)
	if errList != nil || len(records) != 1 {
		t.Fatalf("read initial record: %v", errList)
	}
	auth := records[0]
	journal, errJournal := store.RefreshJournalFor(auth)
	if errJournal != nil {
		t.Fatal(errJournal)
	}
	svc := sdkauth.NewCodexGrantClient(nil, "direct", &http.Client{Transport: catalogRefreshTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Request: r, Body: io.NopCloser(strings.NewReader(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))}, nil
	})})
	svc.SetRefreshJournal(journal)
	accessToken, refreshed, errRefresh := refreshCatalogAccessToken(ctx, store, auth, svc, "old-refresh")
	if errRefresh != nil || !refreshed || accessToken != "new-access" || auth.CodexRefreshPatch != nil {
		t.Fatalf("catalog refresh was not committed: refreshed=%t error=%v", refreshed, errRefresh)
	}
	records, errList = store.List(ctx)
	if errList != nil || len(records) != 1 {
		t.Fatalf("read refreshed record: %v", errList)
	}
	if fields := records[0].Metadata; fields["access_token"] != "new-access" || fields["refresh_token"] != "new-refresh" || fields["id_token"] != "existing-id" || fields["plan_type"] != "pro" {
		t.Fatal("stored credential lost its rotation or prior plan and identity")
	}
}
