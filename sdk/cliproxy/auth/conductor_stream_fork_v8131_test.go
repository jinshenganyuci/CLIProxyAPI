package auth

import (
	"context"
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/pluginwire"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

func TestV8131StreamAttemptsIsolatePluginSnapshotsAndDrainCancellation(t *testing.T) {
	m := NewManager(nil, nil, nil)
	a := &Auth{ID: t.Name(), Provider: "test", Status: StatusActive}
	exec := &credentialConcurrencyExecutor{schedulerTestExecutor: schedulerTestExecutor{provider: a.Provider}}
	src := []byte("fixture")
	var previous []byte
	var attempts []context.Context
	exec.stream = func(ctx context.Context, _ *Auth, _ cliproxyexecutor.Request, _ cliproxyexecutor.Options) (*cliproxyexecutor.StreamResult, error) {
		cliproxyexecutor.MarkUpstreamAttempt(ctx)
		if !CanceledStreamErrorsDrained(ctx) || ctx.Err() != nil {
			t.Fatal("stream lost its cancellation drain context")
		}
		first, _ := pluginwire.RequestPair(ctx, src, src)
		next, _ := pluginwire.RequestPair(ctx, src, src)
		if &first[0] == &src[0] || &first[0] != &next[0] {
			t.Fatal("plugin snapshot was not reused within the attempt")
		}
		if previous != nil && (&first[0] == &previous[0] || attempts[0].Err() != context.Canceled) {
			t.Fatal("retry shared a snapshot or kept the previous attempt open")
		}
		previous = first
		attempts = append(attempts, ctx)
		return nil, customStatusError{code: http.StatusServiceUnavailable, msg: "temporary"}
	}
	_, err := m.executeStreamWithModelPool(t.Context(), exec, a, a.Provider,
		cliproxyexecutor.Request{Model: "model-a"}, cliproxyexecutor.Options{Stream: true},
		"route", "", []string{"model-a", "model-b"}, true, OAuthModelAliasResult{}, nil, false, false)
	if err == nil || len(attempts) != 2 || attempts[1].Err() != context.Canceled || t.Context().Err() != nil {
		t.Fatalf("attempt cleanup failed: calls=%d err=%v", len(attempts), err)
	}
}
