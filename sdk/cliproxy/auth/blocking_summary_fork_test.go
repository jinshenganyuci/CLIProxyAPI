package auth

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMixedBlockingSummaryRespectsCodexSIWCPartition(t *testing.T) {
	const model = "gpt-6.2-sol"
	now := time.Now()
	nested := &Auth{
		ID: "siwc-only-private", Provider: "codex", Status: StatusActive,
		Metadata: map[string]any{
			"use_siwc": true,
			"siwc":     map[string]any{"access_token": "private-nested-token"},
		},
	}
	quota := newIssue9069QuotaAuth("quota-private", "codex", model, now, now.Add(time.Minute))
	pool := []*Auth{nested, quota}
	headers := http.Header{"User-Agent": []string{"codex_cli_rs/0.177.1"}}
	_, err := getAvailableAuthsWithPriorityModeForRequest(t.Context(), pool, "codex", model, now, false, headers)
	var authErr *Error
	if !errors.As(err, &authErr) || authErr.HTTPStatus != http.StatusServiceUnavailable || authErr.Code != "auth_unavailable" {
		t.Fatalf("native request error = %v, want 503 auth_unavailable", err)
	}
	if got := AuthUnavailableBlockingSummary(err); got != "quota cooldown (1), other (1)" {
		t.Fatalf("mixed SIWC summary = %q", got)
	}
	if got := SafeResponseHeaders(err).Get("Retry-After"); got != "60" {
		t.Fatalf("Retry-After = %q, want 60", got)
	}
	for _, private := range []string{nested.ID, quota.ID, "private-nested-token"} {
		if strings.Contains(err.Error(), private) {
			t.Fatal("blocking summary exposed a credential identifier or token")
		}
	}
	available, err := getAvailableAuthsWithPriorityModeForRequest(t.Context(), pool, "codex", model, now, false)
	if err != nil || len(available) != 1 || available[0] != nested {
		t.Fatalf("SIWC request lost its eligible credential: count=%d, error=%v", len(available), err)
	}
}
