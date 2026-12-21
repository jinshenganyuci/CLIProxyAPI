package auth

import (
	"testing"

	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

func TestSelectionKeepaliveProviderGuards(t *testing.T) {
	opts := cliproxyexecutor.Options{
		OriginalRequest: []byte(`{"labels":{"prompt_cache_keep_alive":"true"}}`),
		Metadata:        map[string]any{},
	}
	if isAntigravitySelectionKeepalive([]string{"codex"}, opts) ||
		isAntigravityPromptCacheKeepalive("codex", nil, opts) ||
		isAntigravityKeepaliveResult(Result{Provider: "codex", Options: opts}) {
		t.Fatal("a keepalive-shaped body must not change a Codex-only route")
	}
	mixed := []string{"codex", " Antigravity "}
	if !isAntigravitySelectionKeepalive(mixed, opts) ||
		!isAntigravityPromptCacheKeepalive("mixed", []*Auth{{Provider: "antigravity"}}, opts) ||
		isAntigravityPromptCacheKeepalive("mixed", []*Auth{{Provider: "codex"}}, opts) {
		t.Fatal("mixed routes must inspect Antigravity eligibility")
	}
	setCountTokensOperationMetadata(&opts, true)
	if isAntigravitySelectionKeepalive(mixed, opts) {
		t.Fatal("counting tokens cannot refresh a keepalive")
	}
	setCountTokensOperationMetadata(&opts, false)
	opts.Metadata[cliproxyexecutor.SessionAffinityProviderMetadataKey] = "antigravity"
	if !isAntigravityKeepaliveResult(Result{Provider: "mixed", Options: opts}) ||
		isAntigravityKeepaliveResult(Result{Provider: "codex", Options: opts}) {
		t.Fatal("provider metadata is a fallback only for empty or mixed results")
	}
	setAntigravityKeepaliveMetadata(&opts, true)
	if !isAntigravityPromptCacheKeepalive("mixed", nil, opts) {
		t.Fatal("preserve explicit keepalive metadata with a matching request")
	}
	opts.OriginalRequest = nil
	if isAntigravityPromptCacheKeepalive("mixed", nil, opts) ||
		!isAntigravityKeepaliveResult(Result{Provider: "mixed", Options: opts}) {
		t.Fatal("only result processing may rely solely on a retained marker")
	}
}
