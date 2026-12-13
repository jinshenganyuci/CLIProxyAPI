package codex

import "testing"

func TestUpgrade8124StorageRotationKeepsPendingSIWCAndSeparateAcknowledgement(t *testing.T) {
	storage := &CodexTokenStorage{AccessToken: "outer-a", RefreshToken: "refresh-a", IDToken: "id", AccountID: "account"}
	before := tokenStorageCredentialFields(storage)
	before["siwc"] = map[string]any{"access_token": "siwc-a", "refresh_token": "siwc-refresh-a"}
	first := cloneStringAnyMap(before)
	first["siwc"] = map[string]any{"access_token": "siwc-b", "refresh_token": "siwc-refresh-b"}
	previous := NewCredentialRefreshPatch(before, first, false, true)
	storage.RefreshPatch = previous

	svc := NewCodexAuth(nil)
	svc.UpdateTokenStorage(storage, &CodexTokenData{AccessToken: "outer-b", RefreshToken: "refresh-b"})
	combined := storage.RefreshPatch
	svc.UpdateTokenStorage(storage, &CodexTokenData{AccessToken: "outer-c", RefreshToken: "refresh-c"})
	latest := storage.RefreshPatch
	merged := latest.Apply(before)
	nested, _ := merged["siwc"].(map[string]any)
	if merged["access_token"] != "outer-c" || merged["refresh_token"] != "refresh-c" || nested["refresh_token"] != "siwc-refresh-b" {
		t.Fatal("coalescing rotations lost the original baseline or the pending SIWC result")
	}
	previous.RecordPersistence(first)
	if previous.Pending() || !combined.Pending() || !latest.Pending() {
		t.Fatal("acknowledging the SIWC result also acknowledged a later rotation")
	}
	latest.RecordPersistence(merged)
	if latest.Pending() || !combined.Pending() || combined.Apply(before)["access_token"] != "outer-b" {
		t.Fatal("applying a new rotation mutated an earlier snapshot")
	}
}
