package auth

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/codexvideo"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/logging"
	core "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestV8129VideoAndCountRespectClientSessionAndCredentialLease(t *testing.T) {
	m := NewManager(nil, &FillFirstSelector{}, nil)
	cfg := &config.Config{}
	cfg.Client.Codex.ExtraUserAgents = []string{"fixture_desktop"}
	m.SetConfig(cfg)
	outer := newV856ImageAuth(t, t.Name()+"-outer", true)
	nested := newV856ImageAuth(t, t.Name()+"-nested", false)
	for _, a := range []*Auth{outer, nested} {
		a.Metadata["account_id"] = a.ID
		if _, err := m.Register(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	opts := credentialConcurrencyOptions("caller")
	opts.Headers = http.Header{"User-Agent": {"fixture_desktop/1.0"}}
	opts.SourceFormat = translator.FormatOpenAIResponse
	opts.Metadata[core.CanonicalSessionIDMetadataKey] = "fixture-session"
	req := core.Request{Model: "gpt-5.4"}
	ctx := m.withCodexClientRequest(t.Context(), false, true, opts.Headers)
	if SupportsCodexVideo(ctx, nested, opts.Headers) || SupportsCodexVideo(t.Context(), outer, nil) {
		t.Fatal("video routing allowed a nested credential")
	}
	plugin := &credentialConcurrencyPlugin{
		allowed: map[string]map[string]bool{"caller": {outer.ID: true}},
		beforePick: func(r pluginapi.SchedulerPickRequest) {
			if len(r.Candidates) != 1 || r.Candidates[0].ID != outer.ID || r.Options.Metadata[core.CanonicalSessionIDMetadataKey] != "fixture-session" {
				t.Error("plugin lost the request session or native credential partition")
			}
		},
	}
	m.SetPluginScheduler(plugin)
	video := &videoTestExecutor{failure: videoTestFailure{code: 429, uploaded: true}}
	executor := &credentialConcurrencyExecutor{schedulerTestExecutor: schedulerTestExecutor{provider: "codex"}}
	executor.execute = func(ctx context.Context, a *Auth, r core.Request, o core.Options) (core.Response, error) {
		requireCredentialConcurrencySnapshot(t, m, a.ID, 1, 1)
		if a.ID != outer.ID || a.RegistrationEpoch == 0 || a.Metadata["codex_identity_namespace"] != "fixture-namespace" ||
			authAccessTokenForRequest(ctx, a, o.Headers) != "synthetic-outer" || logging.GetClientRequestMetadata(ctx).SessionID != "fixture-session" {
			t.Error("executor lost the selected credential or session identity")
		}
		if codexvideo.File(ctx) != nil {
			return video.Execute(ctx, a, r, o)
		}
		return core.Response{}, nil
	}
	m.RegisterExecutor(executor)
	if _, err := m.ExecuteCount(t.Context(), []string{"codex"}, req, opts); err != nil {
		t.Fatal(err)
	}
	requireCredentialConcurrencySnapshot(t, m, outer.ID, 0, 1)
	_, err := m.Execute(codexvideo.WithFile(t.Context(), "file-test", []byte("fixture")), []string{"codex"}, req, opts)
	if err == nil || len(video.calls) != 1 || plugin.callCount() != 2 {
		t.Fatalf("unexpected video retry or plugin selection: calls=%d picks=%d err=%v", len(video.calls), plugin.callCount(), err)
	}
	requireCredentialConcurrencySnapshot(t, m, outer.ID, 0, 1)
	requireCredentialConcurrencySnapshot(t, m, nested.ID, 0, 1)
}

func TestV8129VideoRejectsHomeBeforeDispatch(t *testing.T) {
	m := NewManager(nil, nil, nil)
	m.SetConfig(&config.Config{Home: config.HomeConfig{Enabled: true}})
	ctx := codexvideo.WithFile(t.Context(), "file-test", []byte("fixture"))
	if _, err := m.Execute(ctx, []string{"codex"}, core.Request{Model: "gpt-5.4"}, core.Options{}); !errors.Is(err, codexvideo.ErrUnsupported) {
		t.Fatalf("expected video rejection before Home dispatch, got %v", err)
	}
}

func TestV8129VideoRequiresUsableOAuthBeforeSelection(t *testing.T) {
	a := &Auth{ID: "fixture", Provider: "codex", Attributes: map[string]string{"auth_kind": "oauth"}, Metadata: map[string]any{"account_id": "fixture"}}
	for _, token := range []any{nil, "", " ", 1} {
		a.Metadata["access_token"] = token
		if SupportsCodexVideo(t.Context(), a, nil) {
			t.Fatal("an account without an executor-readable token was eligible for video")
		}
	}
	a.Metadata["access_token"] = "synthetic"
	if !SupportsCodexVideo(t.Context(), a, nil) {
		t.Fatal("ordinary OAuth credential unavailable for video")
	}
}

func TestV8129AlternativeProbeRespectsExtraClient(t *testing.T) {
	m := NewManager(nil, nil, nil)
	cfg := &config.Config{}
	cfg.Client.Codex.ExtraUserAgents = []string{"fixture_desktop"}
	m.SetConfig(cfg)
	m.RegisterExecutor(&recordingSIWCExecutor{id: "codex"})
	if _, err := m.Register(t.Context(), newV856ImageAuth(t, t.Name(), false)); err != nil {
		t.Fatal(err)
	}
	opts := core.Options{SourceFormat: translator.FormatOpenAIResponse}
	if !m.HasAlternativeTargetForModel(t.Context(), []string{"codex"}, "gpt-5.4", opts, "failed") {
		t.Fatal("business request lost SIWC alternative")
	}
	opts.Headers = http.Header{"User-Agent": {"fixture_desktop/1.0"}}
	if m.HasAlternativeTargetForModel(t.Context(), []string{"codex"}, "gpt-5.4", opts, "failed") {
		t.Fatal("custom client was offered a SIWC-only alternative")
	}
}
