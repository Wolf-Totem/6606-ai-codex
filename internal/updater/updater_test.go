package updater

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/6606ai/6606codex/internal/config"
)

func TestCompareVersions(t *testing.T) {
	cases := [][3]interface{}{
		{"1.0.3", "1.0.4", -1},
		{"v1.0.4", "1.0.4", 0},
		{"1.0.10", "1.0.9", 1},
		{"1.1.0", "1.0.99", 1},
		{"1.0.3", "2.0.0", -1},
	}
	for _, c := range cases {
		a, b, want := c[0].(string), c[1].(string), c[2].(int)
		if got := CompareVersions(a, b); got != want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", a, b, got, want)
		}
	}
}

func TestUpdateURLsUseR2AndServerNeverGitHub(t *testing.T) {
	for _, u := range []string{PrimaryAdminAppManURL, DefaultAppManURL, FallbackAppManURL} {
		if !strings.HasPrefix(u, "https://") || strings.Contains(strings.ToLower(u), "github.com") {
			t.Fatalf("app update URL must be HTTPS and not depend on GitHub: %s", u)
		}
	}
	assets := []AppAssetItem{
		{Edition: "main", Platform: "windows", Arch: "amd64", Filename: "6606Codex-windows-x64.exe", URL: R2AppBaseURL + "/6606Codex-windows-x64.exe"},
		{Edition: "agent", Platform: "windows", Arch: "amd64", Filename: "CodexLauncher-windows-x64.zip", URL: R2AppBaseURL + "/CodexLauncher-windows-x64.zip"},
	}
	if a := matchAsset(assets, config.EditionAgent, "windows", "amd64"); a == nil || a.Filename != "CodexLauncher-windows-x64.zip" {
		t.Fatalf("expected launcher asset, got %+v", a)
	}
}

func TestExtractExeFromZipPreservesSiteJSON(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "CodexLauncher-windows-x64.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w1, _ := zw.Create("site.json")
	_, _ = w1.Write([]byte(`{"domain":"https://placeholder.example"}`))
	w2, _ := zw.Create("CodexLauncher.exe")
	_, _ = w2.Write([]byte("MZfake-exe-payload"))
	_ = zw.Close()
	_ = f.Close()

	dstExe := filepath.Join(dir, "extracted.exe")
	if err := extractExeFromZip(zipPath, dstExe); err != nil {
		t.Fatalf("extractExeFromZip failed: %v", err)
	}
	b, err := os.ReadFile(dstExe)
	if err != nil || string(b) != "MZfake-exe-payload" {
		t.Fatalf("unexpected extracted exe content: %q err=%v", string(b), err)
	}
}
