package notice

import (
	"strings"
	"testing"

	"github.com/6606ai/6606codex/internal/config"
)

func TestDefaultNoticeSeparationAndWhiteLabel(t *testing.T) {
	mainNotice := defaultAnnouncement(config.EditionMain)
	launcherNotice := defaultAnnouncement(config.EditionAgent)

	if !mainNotice.Enabled || !strings.Contains(mainNotice.Text, "6606.ai") {
		t.Fatalf("expected main notice to reference 6606.ai, got: %+v", mainNotice)
	}
	if !launcherNotice.Enabled {
		t.Fatalf("expected launcher notice enabled by default")
	}
	if strings.Contains(strings.ToLower(launcherNotice.Text+launcherNotice.Badge+launcherNotice.LinkURL), "6606") {
		t.Fatalf("launcher notice must stay white-label without 6606: %+v", launcherNotice)
	}
	for _, u := range []string{PrimaryAdminNoticeURL, DefaultNoticeURL, FallbackNoticeURL} {
		if !strings.HasPrefix(u, "https://") || strings.Contains(u, "github.com") {
			t.Fatalf("notice URL must be HTTPS and not depend on GitHub: %s", u)
		}
	}
}
