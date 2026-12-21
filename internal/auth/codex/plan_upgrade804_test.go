package codex

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestPlanRefreshPartialStoragePreservesCredentialFieldsUpgrade804(t *testing.T) {
	storage := &CodexTokenStorage{
		IDToken: "old-id", AccessToken: "old-access", RefreshToken: "old-refresh", AccountID: "old-account", Email: "old@example.test",
		IdentityVersion: CredentialIdentityCurrentVersion, IdentityNamespace: "ac411233-8de5-44c6-ac02-7ccefb2a16dc", PlanType: "pro",
	}
	service := &CodexAuth{}
	service.UpdateTokenStorage(storage, &CodexTokenData{AccessToken: "new-access", Expire: "2099-01-01T00:00:00Z", PlanType: " team "})
	if storage.RefreshToken != "old-refresh" || storage.AccountID != "old-account" || storage.IDToken != "old-id" || storage.Email != "old@example.test" {
		t.Fatal("partial plan refresh erased an omitted credential field")
	}
	if storage.AccessToken != "new-access" || storage.PlanType != "team" || storage.IdentityNamespace != "ac411233-8de5-44c6-ac02-7ccefb2a16dc" || storage.IdentityVersion != CredentialIdentityCurrentVersion {
		t.Fatal("partial plan refresh lost access token, plan or credential identity")
	}
	service.UpdateTokenStorage(storage, &CodexTokenData{AccessToken: "next-access", RefreshToken: "rotated-refresh", AccountID: "updated-account", IDToken: "updated-id", Email: "updated@example.test"})
	if storage.RefreshToken != "rotated-refresh" || storage.AccountID != "updated-account" || storage.IDToken != "updated-id" || storage.Email != "updated@example.test" || storage.PlanType != DefaultPlanType {
		t.Fatal("present rotated fields or native free fallback were not applied")
	}
}

func TestRefreshReceiptRetainsStoredPlanWithoutReplacementID(t *testing.T) {
	// Both current receipts and receipts created before the plan fix must
	// leave the bound plan unchanged when no ID token was returned.
	for _, raw := range []string{
		`{"access_token":"rotated","refresh_token":"rotated-grant","expired":"2099-01-01T00:00:00Z"}`,
		`{"access_token":"rotated","refresh_token":"rotated-grant","expired":"2099-01-01T00:00:00Z","plan_type":"free"}`,
	} {
		data, errDecode := decodeRefreshReceipt(ojson.ParseBytes([]byte(raw)))
		if errDecode != nil {
			t.Fatal(errDecode)
		}
		storage := &CodexTokenStorage{AccessToken: "old", RefreshToken: "old-grant", PlanType: "team"}
		(&CodexAuth{}).UpdateTokenStorage(storage, data)
		if storage.PlanType != "team" || storage.AccessToken != "rotated" || storage.RefreshToken != "rotated-grant" {
			t.Fatal("receipt without ID failed rotation or replaced the stored plan")
		}
	}
}
