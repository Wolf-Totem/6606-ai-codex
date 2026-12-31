package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/6606ai/6606codex/internal/api6606"
	"github.com/6606ai/6606codex/internal/config"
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

func TestBuildCatalogFallsBackToSavedModelsOn429(t *testing.T) {
	origProf := config.GetActiveProfile()
	t.Cleanup(func() {
		config.SetActiveProfile(origProf)
		api6606.ResetModelsCacheForTest()
	})
	api6606.ResetModelsCacheForTest()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Retry-After", "210")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"每 5 分钟仅允许查询 1 次","retry_after_seconds":210}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
		}
	}))
	defer srv.Close()

	prof := origProf
	prof.Edition = config.EditionAgent
	prof.SiteURL = srv.URL
	prof.Routes = []config.APIRouteOption{{ID: "test", Name: "test", URL: srv.URL}}
	config.SetActiveProfile(prof)

	cfg := config.Default()
	cfg.Route = "test"
	cfg.ActiveAPIBaseURL = srv.URL
	cfg.AllowedAPIBaseURLs = []string{srv.URL}
	cfg.Chat.Models = []string{"gpt-6.3-astra", "gpt-5.4"}

	res, err := BuildCatalog(context.Background(), cfg, "sk-cached-fallback-429", "")
	if err != nil {
		t.Fatalf("expected BuildCatalog to reuse saved models on 429, got error: %v", err)
	}
	if !res.ReusedCache || res.RateLimitWaitSec != 210 || len(res.ModelSlugs) != 2 {
		t.Fatalf("unexpected fallback SyncResult: %+v", res)
	}
}
