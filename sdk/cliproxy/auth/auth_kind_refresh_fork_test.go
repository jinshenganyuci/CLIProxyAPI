package auth

import (
	"testing"
	"time"
)

func TestAuthKindSwitchFencesQueuedRefreshAndPreservesControls(t *testing.T) {
	for _, mode := range []string{"metadata", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			m, _, initial := newMetadataControlsFixture(t, nil)
			initial.Metadata["refresh_token"] = "synthetic-refresh"
			initial.Metadata["codex_identity_namespace"] = "stable-namespace"
			initial.ProxyURL = "direct"
			initial.Metadata["proxy_url"] = initial.ProxyURL
			if mode == "disabled" {
				initial.Disabled, initial.Status = true, StatusDisabled
			}
			base, err := m.Update(t.Context(), initial)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			job := m.markRefreshPending(nil, base.ID, base.RegistrationEpoch, now)
			if job == nil {
				t.Fatal("OAuth refresh was not queued")
			}
			switchKind := func(a *Auth) error {
				a.Metadata[AttributeAuthKind] = AuthKindAPIKey
				a.RefreshFailures = 3
				a.Metadata["concurrency_limit"] = 3
				return nil
			}
			var updated *Auth
			if mode == "metadata" {
				updated, err = m.UpdateAndPersistMetadata(t.Context(), base.ID, switchKind)
			} else {
				current, _ := m.GetByID(base.ID)
				_ = switchKind(current)
				updated, err = m.Update(t.Context(), current)
			}
			if err != nil {
				t.Fatal(err)
			}
			if updated.CredentialVersion != base.CredentialVersion+1 || updated.RegistrationEpoch != base.RegistrationEpoch ||
				updated.Disabled != base.Disabled || updated.ProxyURL != "direct" || EffectiveConcurrencyLimit(updated) != 3 ||
				updated.Metadata["codex_identity_namespace"] != "stable-namespace" {
				t.Fatal("classification change lost version fencing or operator controls")
			}
			if release, ok := m.beginAutoRefreshJob(t.Context(), job); ok {
				release()
				t.Fatal("queued OAuth refresh started after API key switch")
			}
			m.finishRefreshJob(job, now.Add(time.Minute), false)
			current, _ := m.GetByID(base.ID)
			if !current.NextRefreshAfter.IsZero() || current.RefreshFailures != 0 || m.markRefreshPending(nil, base.ID, base.RegistrationEpoch, now) != nil {
				t.Fatal("API key retained an OAuth retry or accepted another refresh")
			}
		})
	}
}

func TestCodexSIWCAttributeSwitchFencesEqualTokens(t *testing.T) {
	a := &Auth{Provider: "codex", Metadata: map[string]any{
		"access_token": "same", "use_siwc": true, "siwc": map[string]any{"access_token": "same"},
	}}
	b := a.Clone()
	b.Attributes = map[string]string{"use_siwc": "false"}
	if !CredentialsChanged(a, b) || secretGrantChanged(a, b) {
		t.Fatal("partition switch must fence old results without treating it as a new login")
	}
}

func TestDevinStaticKeyCannotRefreshOrScheduleQuotaProbe(t *testing.T) {
	for _, kind := range []string{"inferred", "explicit"} {
		t.Run(kind, func(t *testing.T) {
			m := NewManager(nil, nil, nil)
			exec := &apiKeyGuardRefreshExecutor{id: "devin"}
			m.RegisterExecutor(exec)
			now := time.Now()
			const token = "devin-session-token$synthetic-static"
			a := &Auth{
				ID: "devin-static.json", FileName: "devin-static.json", Provider: "devin", Status: StatusActive,
				Attributes: map[string]string{AttributeAPIKey: token},
				Metadata:   map[string]any{"type": "devin", "api_key": token, "refresh_token": "stray"},
				Quota:      QuotaState{Exceeded: true, Reason: "credential_quota", NextRecoverAt: now.Add(time.Hour)},
			}
			if kind == "explicit" {
				a.Metadata[AttributeAuthKind] = AuthKindAPIKey
				a.Metadata["session_token"] = token
			}
			registered, err := m.Register(t.Context(), a)
			if err != nil {
				t.Fatal(err)
			}
			if _, errForce := m.ForceRefreshAuth(t.Context(), a.ID); errForce == nil {
				t.Fatal("static key accepted a manual refresh")
			}
			if len(m.ForceRefreshAll(t.Context())) != 0 || exec.calls.Load() != 0 {
				t.Fatal("manual or bulk refresh reached the static key executor")
			}
			if _, due := m.nextRefreshCheckAt(now, registered, time.Minute); due || m.markRefreshPending(nil, a.ID, registered.RegistrationEpoch, now) != nil {
				t.Fatal("quota exhaustion queued a static key for refresh")
			}
		})
	}
}
