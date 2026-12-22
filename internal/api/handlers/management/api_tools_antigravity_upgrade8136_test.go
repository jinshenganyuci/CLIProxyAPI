package management

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/antigravity"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestAPICallAntigravityUnifiedPreservesProxyRoute(t *testing.T) {
	manager := coreauth.NewManager(nil, nil, nil)
	cfg := &config.Config{}
	h := &Handler{cfg: cfg, authManager: manager}
	var refreshes, probes, bypasses atomic.Int32
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		bypasses.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer fallback.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(antigravity.AccountTrackHeader) != "" {
			t.Error("untrusted endpoints must not receive an account track")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/refresh":
			refreshes.Add(1)
			if r.Method != http.MethodPost || r.PostFormValue("client_id") != antigravity.UnifiedClientID {
				t.Error("expected the v8 unified refresh client")
			}
			// A concurrent configuration edit must not change the in-flight route.
			h.mu.Lock()
			cfg.ProxyURL = fallback.URL
			h.mu.Unlock()
			_, _ = w.Write([]byte(`{"access_token":"synthetic-new","expires_in":3600}`))
		case "/v1internal:fetchAvailableModels":
			probes.Add(1)
			if r.Header.Get("Authorization") != "Bearer synthetic-new" {
				t.Error("API call did not receive the refreshed access token")
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			t.Error("unexpected proxy request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer proxy.Close()
	cfg.ProxyURL = proxy.URL
	previousURL := antigravityOAuthTokenURL
	antigravityOAuthTokenURL = fallback.URL + "/refresh"
	defer func() { antigravityOAuthTokenURL = previousURL }()
	auth, errRegister := manager.Register(coreauth.WithSkipPersist(context.Background()), &coreauth.Auth{
		ID: "ag-unified-route.json", Provider: "antigravity",
		Metadata: map[string]any{
			"type": "antigravity", "auth_kind": "oauth", "refresh_token": "synthetic-refresh",
			antigravity.OAuthClientMetadataKey: antigravity.OAuthClientUnified,
		},
	})
	if errRegister != nil {
		t.Fatal(errRegister)
	}
	body, errMarshal := json.Marshal(map[string]any{
		"auth_index": auth.EnsureIndex(), "method": http.MethodPost,
		"url":    fallback.URL + "/v1internal:fetchAvailableModels",
		"header": map[string]string{"Authorization": "Bearer $TOKEN$"},
	})
	if errMarshal != nil {
		t.Fatal(errMarshal)
	}
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set(ConfigV8ContextKey, true)
	c.Request = httptest.NewRequest(http.MethodPost, "/v8/management/requests/api-call", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h.APICall(c)
	if response.Code != http.StatusOK || refreshes.Load() != 1 || probes.Load() != 1 || bypasses.Load() != 0 {
		t.Fatalf("status=%d refresh=%d probe=%d bypass=%d", response.Code, refreshes.Load(), probes.Load(), bypasses.Load())
	}
	stored, ok := manager.GetByID(auth.ID)
	if !ok || stored.ProxyURL != "" || stored.Metadata[antigravity.OAuthClientMetadataKey] != antigravity.OAuthClientUnified {
		t.Error("refresh modified the credential route or dropped unified metadata")
	}
}
