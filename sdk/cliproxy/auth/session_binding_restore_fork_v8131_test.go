package auth

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestV8131SessionRestoreRechecksCredentialCapacity(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		for _, allBusy := range []bool{false, true} {
			t.Run(fmt.Sprintf("mixed=%t/allBusy=%t", mixed, allBusy), func(t *testing.T) {
				clock := newRestoreTestClock(time.Now().UTC())
				plugin := &fakeAdvisorAndRestorerPlugin{store: newFakePersistedBindingStore(), restorerEnabled: true}
				m, _ := newRestoreTestManager(t, time.Hour, SessionAffinityRebindOnAny, clock.Now, clock.Now(), plugin, "auth-a", "auth-b")
				plugin.lookupHook = func(ctx context.Context, req pluginapi.SessionBindingRestoreLookupRequest) (pluginapi.SessionBindingRestoreLookupResponse, bool, error) {
					if len(req.Candidates) != 2 {
						t.Fatalf("expected two initially available credentials, got %d", len(req.Candidates))
					}
					// Fill slots while the restoration lookup is in flight.
					for _, id := range []string{"auth-a", "auth-b"} {
						if id == "auth-b" && !allBusy {
							continue
						}
						a, ok := m.GetByID(id)
						if !ok {
							t.Fatalf("missing credential %q", id)
						}
						for range EffectiveConcurrencyLimit(a) {
							release, errAcquire := m.AcquireCredentialConcurrency(ctx, a)
							if errAcquire != nil {
								t.Fatal(errAcquire)
							}
							t.Cleanup(release)
						}
					}
					return pluginapi.SessionBindingRestoreLookupResponse{
						Handled:      true,
						AuthID:       "auth-a",
						LastActiveAt: req.HostStartedAt.Add(-time.Minute),
					}, true, nil
				}
				ctx := withCredentialConcurrencyAdmission(t.Context())
				opts := newExplicitSessionOpts("restore-capacity")
				const model = "claude-sonnet-4-5"
				var picked *Auth
				var errPick error
				if mixed {
					picked, _, _, errPick = m.pickNextMixedLegacy(ctx, []string{"claude"}, model, opts, nil)
				} else {
					picked, _, errPick = m.pickNextLegacy(ctx, "claude", model, opts, nil)
				}
				if _, _, lookups, _, restored, _ := plugin.stats(); lookups != 1 || restored != 0 {
					t.Fatalf("unexpected lookups=%d restored=%d", lookups, restored)
				}
				if allBusy {
					if picked != nil || !IsCredentialConcurrencyError(errPick) {
						t.Fatalf("expected local capacity rejection, got (%v, %v)", picked, errPick)
					}
				} else if errPick != nil || picked == nil || picked.ID != "auth-b" {
					t.Fatalf("expected available alternative, got (%v, %v)", picked, errPick)
				}
			})
		}
	}
}
