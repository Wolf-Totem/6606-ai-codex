package installer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanUserCodexDataPreservesManagedSecretsAndRemovesOthers(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("CODEX_HOME", tmpHome)

	// Create managed secret directories that MUST be preserved
	managedMain := filepath.Join(tmpHome, "6606codex", "secrets.dat")
	managedAgent := filepath.Join(tmpHome, "agent-demo", "config.json")
	staleSQLite := filepath.Join(tmpHome, "sqlite", "codex.db")
	staleCfg := filepath.Join(tmpHome, "config.toml")

	for _, p := range []string{managedMain, managedAgent, staleSQLite, staleCfg} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("test-data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	removed, warnings := CleanUserCodexData(true)
	if len(warnings) > 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if len(removed) == 0 {
		t.Fatalf("expected removed items to be non-empty")
	}
	if _, err := os.Stat(managedMain); err != nil {
		t.Fatalf("expected 6606codex dir to be preserved: %v", err)
	}
	if _, err := os.Stat(managedAgent); err != nil {
		t.Fatalf("expected agent-demo dir to be preserved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpHome, "sqlite")); !os.IsNotExist(err) {
		t.Fatalf("expected sqlite dir to be removed, stat err=%v", err)
	}
	if _, err := os.Stat(staleCfg); !os.IsNotExist(err) {
		t.Fatalf("expected config.toml to be removed, stat err=%v", err)
	}
}

func TestRemoveAllWithRetryHandlesMissingAndExistingDir(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sub")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "a.db"), []byte("123"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeAllWithRetry(tmp, 3, 10*time.Millisecond); err != nil {
		t.Fatalf("removeAllWithRetry failed: %v", err)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("expected dir removed, stat err=%v", err)
	}
	// Missing path should succeed cleanly
	if err := removeAllWithRetry(tmp, 2, 10*time.Millisecond); err != nil {
		t.Fatalf("removeAllWithRetry on missing path failed: %v", err)
	}
}
