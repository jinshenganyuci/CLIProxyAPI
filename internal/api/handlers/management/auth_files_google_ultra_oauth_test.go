package management

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/googleultra"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestRequestGoogleUltraToken_DisabledUntilConfigured(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("disabled_when_unconfigured", func(t *testing.T) {
		h := NewHandler(&config.Config{AuthDir: t.TempDir()}, "", nil)
		router := gin.New()
		router.POST("/v8/management/oauth/auth-url", h.StartOAuthV8)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/auth-url", strings.NewReader(`{"provider":"google-ultra"}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, key := range []string{googleultra.ConfigKeyClientID, googleultra.ConfigKeyClientSecret, googleultra.ConfigKeyClientVersion} {
			if !strings.Contains(body, key) {
				t.Fatalf("error body %q missing config key %q", body, key)
			}
		}
	})

	t.Run("enabled_when_configured", func(t *testing.T) {
		cfg := &config.Config{
			AuthDir: t.TempDir(),
			GoogleUltra: config.GoogleUltraConfig{
				ClientID:      "configured-client-id",
				ClientSecret:  "configured-client-secret",
				ClientVersion: "configured-client/1.0.0",
			},
		}
		h := NewHandler(cfg, "", nil)
		router := gin.New()
		router.POST("/v8/management/oauth/auth-url", h.StartOAuthV8)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/auth-url", strings.NewReader(`{"provider":"google-ultra"}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			Status    string `json:"status"`
			URL       string `json:"url"`
			State     string `json:"state"`
			ExpiresIn int    `json:"expires_in"`
		}
		if errUnmarshal := json.Unmarshal(rec.Body.Bytes(), &resp); errUnmarshal != nil {
			t.Fatalf("unmarshal response: %v", errUnmarshal)
		}
		t.Cleanup(func() { CancelOAuthSession(resp.State) })
		if resp.Status != "ok" || resp.State == "" || resp.ExpiresIn != int(googleultra.SignInTimeout.Seconds()) {
			t.Fatalf("unexpected response: %+v", resp)
		}
		parsed, errParse := url.Parse(resp.URL)
		if errParse != nil {
			t.Fatalf("parse auth url: %v", errParse)
		}
		if gotClientID := parsed.Query().Get("client_id"); gotClientID != "configured-client-id" {
			t.Fatalf("auth URL client_id = %q, want configured-client-id", gotClientID)
		}
	})
}

func TestGoogleUltraLoginBindsCallbackDirectoryAndProxy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{
		AuthDir: t.TempDir(),
		GoogleUltra: config.GoogleUltraConfig{
			ClientID:      "configured-client-id",
			ClientSecret:  "configured-client-secret",
			ClientVersion: "configured-client/1.0.0",
		},
	}
	cfg.ProxyURL = "invalid://user:proxy-password@localhost"
	h := NewHandler(cfg, "", nil)
	router := gin.New()
	router.POST("/v8/management/oauth/auth-url", h.StartOAuthV8)
	start := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v8/management/oauth/auth-url", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}

	rejected := start(`{"provider":"google-ultra"}`)
	if rejected.Code != http.StatusBadRequest || strings.Contains(rejected.Body.String(), "proxy-password") {
		t.Fatalf("expected a redacted invalid proxy rejection, got status %d", rejected.Code)
	}
	for _, route := range []string{"direct", "http://127.0.0.1:3128"} {
		rec := start(`{"provider":"google-ultra","proxy_url":"` + route + `"}`)
		var resp struct {
			State string `json:"state"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &resp) != nil || resp.State == "" {
			t.Fatalf("expected a pending login, got status %d", rec.Code)
		}
		t.Cleanup(func() { CancelOAuthSession(resp.State) })
		session, ok := oauthSessions.Get(resp.State)
		if !ok || session.CallbackAuthDir != cfg.AuthDir || session.ProxyURL != route {
			t.Fatal("pending login did not retain its callback directory and selected route")
		}
	}

	cfg.ProxyURL = "http://127.0.0.1:8899"
	h.SetConfig(cfg)
	rec := start(`{"provider":"google-ultra"}`)
	var resp struct {
		State string `json:"state"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &resp) != nil || resp.State == "" {
		t.Fatalf("expected a pending login using the global proxy, got status %d", rec.Code)
	}
	t.Cleanup(func() { CancelOAuthSession(resp.State) })
	h.SetConfig(&config.Config{AuthDir: t.TempDir()})
	session, ok := oauthSessions.Get(resp.State)
	if !ok || session.CallbackAuthDir != cfg.AuthDir || session.ProxyURL != cfg.ProxyURL {
		t.Fatal("pending login lost its callback directory or inherited route after reload")
	}
}
