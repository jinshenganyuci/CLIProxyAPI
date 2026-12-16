package executor

import (
	"net/http"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestVideoRequiresCredentialProxyBeforeUploadUpgrade8129(t *testing.T) {
	cfg := &config.Config{Codex: config.CodexConfig{CredentialProxyPolicy: config.CodexCredentialProxyPolicyRequire}}
	v := new(videoTransport)
	_, err := executeVideoFixture(t, v, cfg, nil, "gpt-6.3-astra")
	if status, ok := err.(statusErr); !ok || status.StatusCode() != http.StatusServiceUnavailable || !strings.Contains(status.Error(), "credential proxy is required") {
		t.Fatalf("expected missing credential proxy error, got %v", err)
	}
	if v.requests != 0 {
		t.Fatalf("unexpected video requests without a credential proxy: %d", v.requests)
	}
}
