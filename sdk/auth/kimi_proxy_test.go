package auth

import (
	"context"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestKimiAuthenticatorsRejectInvalidSelectedProxyBeforeLogin(t *testing.T) {
	for _, authenticator := range []Authenticator{NewKimiAuthenticator(), NewKimiAIAuthenticator(), NewKimiAIDotAuthenticator()} {
		for _, proxy := range []string{" ", "invalid://user:secret@proxy.invalid"} {
			record, errLogin := authenticator.Login(context.Background(), &config.Config{}, &LoginOptions{NoBrowser: true, Metadata: map[string]string{"proxy_url": proxy}})
			if record != nil || errLogin == nil || strings.Contains(errLogin.Error(), "secret") {
				t.Fatalf("%s accepted or exposed invalid proxy: %v", authenticator.Provider(), errLogin)
			}
		}
	}
}

func TestKimiDeviceLoginRetainsInitialProxy(t *testing.T) {
	for _, domain := range []string{"kimi.com", "kimi.ai"} {
		for _, route := range []string{"direct", "socks5h://127.0.0.1:19001"} {
			cfg := &config.Config{}
			cfg.ProxyURL = route
			svc := NewKimiLogin(cfg, domain)
			cfg.ProxyURL = "http://127.0.0.1:19002"
			if svc.DeviceFlowProxyURL() != route {
				t.Fatalf("%s device login lost its initial route", domain)
			}
		}
	}
}
