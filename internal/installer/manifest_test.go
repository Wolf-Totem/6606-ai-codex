package installer

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/6606ai/6606codex/internal/config"
)

func TestDefaultDownloadURLsUseR2AndServerNeverGitHub(t *testing.T) {
	urls := []string{
		config.DefaultManifestURL,
		config.FallbackManifestURL,
		config.DefaultWinCodexURL,
		config.FallbackWinCodexURL,
		config.DefaultMacArm64URL,
		config.FallbackMacArm64URL,
		config.DefaultMacAmd64URL,
		config.FallbackMacAmd64URL,
		DefaultDownloadURL(""),
		FallbackDownloadURL(),
	}
	for _, u := range urls {
		if strings.Contains(strings.ToLower(u), "github.com") {
			t.Fatalf("download URL must not depend on GitHub: %s", u)
		}
		if !strings.HasPrefix(u, "https://") {
			t.Fatalf("download URL must be HTTPS: %s", u)
		}
	}
	if !strings.HasPrefix(DefaultDownloadURL(""), "https://dl.6606.ai/codex/") {
		t.Fatalf("expected primary download URL to use R2 dl.6606.ai, got %s", DefaultDownloadURL(""))
	}
	if !strings.HasPrefix(FallbackDownloadURL(), "https://www.6606.ai/downloads/codex/") {
		t.Fatalf("expected fallback download URL to use 6606 server, got %s", FallbackDownloadURL())
	}
}

func TestScanAllCodexInstallationsReadOnly(t *testing.T) {
	items := ScanAllCodexInstallations(context.Background())
	t.Logf("Scanned %d Codex installation(s) on this machine", len(items))
	for _, it := range items {
		if !utf8.ValidString(it.Kind) || strings.ContainsRune(it.Kind, '\uFFFD') {
			t.Fatalf("garbled Kind string detected: %q", it.Kind)
		}
		if !utf8.ValidString(it.Name) || strings.ContainsRune(it.Name, '\uFFFD') {
			t.Fatalf("garbled Name string detected: %q", it.Name)
		}
		t.Logf("  - %s v%s [%s] official=%v", it.Name, it.Version, it.Kind, it.IsOfficial)
	}
}
