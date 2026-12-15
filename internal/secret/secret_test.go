package secret

import (
	"os"
	"testing"

	"github.com/6606ai/6606codex/internal/config"
)

func TestEncryptDecryptRoundTripInIsolatedHome(t *testing.T) {
	tmp := t.TempDir()
	orig := os.Getenv("CODEX_HOME")
	t.Cleanup(func() { _ = os.Setenv("CODEX_HOME", orig) })
	if err := os.Setenv("CODEX_HOME", tmp); err != nil {
		t.Fatal(err)
	}

	const sample = "sk-test-6606-secret-key-9876543210"
	if err := Save(config.RoleChat, sample); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	got, err := Load(config.RoleChat)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got != sample {
		t.Fatalf("round-trip mismatch: want %q, got %q", sample, got)
	}
	if err := Delete(config.RoleChat); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := Load(config.RoleChat); err == nil {
		t.Fatalf("expected ErrNotFound after Delete")
	}

	cred := AccountCredential{
		SiteURL:     "https://www.6606.ai",
		Username:    "hyc0122",
		Password:    "demo-password-123!",
		AccessToken: "at-test-access-token-999",
		UserID:      7,
		Cookies: []SavedCookie{
			{Name: "session", Value: "abc-session-cookie", Path: "/"},
		},
	}
	if err := SaveAccount(cred); err != nil {
		t.Fatalf("SaveAccount failed: %v", err)
	}
	if !HasSavedAccount() {
		t.Fatalf("expected HasSavedAccount true")
	}
	gotCred, err := LoadAccount()
	if err != nil {
		t.Fatalf("LoadAccount failed: %v", err)
	}
	if gotCred.Username != cred.Username || gotCred.Password != cred.Password || gotCred.AccessToken != cred.AccessToken || len(gotCred.Cookies) != 1 || gotCred.Cookies[0].Value != "abc-session-cookie" {
		t.Fatalf("account credential mismatch: %+v", gotCred)
	}
	if err := DeleteAccount(); err != nil {
		t.Fatalf("DeleteAccount failed: %v", err)
	}
	if HasSavedAccount() {
		t.Fatalf("expected HasSavedAccount false after DeleteAccount")
	}
}
