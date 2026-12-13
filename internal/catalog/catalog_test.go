package catalog

import (
	"context"
	"testing"

	"github.com/6606ai/6606codex/internal/installer"
)

func TestFilterAndPrioritizeChatModels(t *testing.T) {
	raw := []string{
		"seedance-2.5-g7",
		"gpt-image-2.6-sunburst",
		"gemini-3.1-flash-image-preview",
		"text-embedding-3-large",
		"gpt-5.4",
		"gpt-6.3-astra",
		"gpt-6.2-sol",
		"llm-nf-chuang",
		"minimax-h3-g1",
	}
	mediaExclude := map[string]struct{}{
		"seedance-2.5-g7":                {},
		"gemini-3.1-flash-image-preview": {},
	}

	got := prioritizeChatModels(filterChatModels(raw, mediaExclude))
	want := []string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-5.4", "llm-nf-chuang"}
	if len(got) != len(want) {
		t.Fatalf("filtered chat models mismatch: got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order mismatch at %d: got %v, want %v", i, got, want)
		}
	}
}

func TestLoadOfficialBundledTemplatesIfCodexInstalled(t *testing.T) {
	st := installer.Detect(context.Background())
	if st.CodexCLIPath == "" {
		t.Skip("official Codex CLI not installed on this machine")
	}
	models, info := loadOfficialBundledTemplates(context.Background(), st.CodexCLIPath)
	if len(models) == 0 {
		t.Fatalf("expected official bundled templates from %s, got 0 (%s)", st.CodexCLIPath, info)
	}
	if _, ok := models[0]["slug"].(string); !ok {
		t.Fatalf("expected bundled model to contain slug field")
	}
}
