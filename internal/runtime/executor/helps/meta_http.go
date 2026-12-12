package helps

import (
	"fmt"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/proxyutil"
)

// MetaProxyURL resolves the credential or global route for token acquisition.
// A per-request inference override must never redirect a token mint.
func MetaProxyURL(cfg *config.Config, auth *cliproxyauth.Auth) (string, error) {
	proxyURL := ""
	if auth != nil {
		proxyURL = strings.TrimSpace(auth.ProxyURL)
	}
	if proxyURL == "" && cfg != nil {
		proxyURL = strings.TrimSpace(cfg.ProxyURL)
	}
	if _, errParse := proxyutil.Parse(proxyURL); errParse != nil {
		return "", fmt.Errorf("meta proxy transport: %w", errParse)
	}
	return proxyURL, nil
}
