package lockpolicy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/6606ai/6606codex/internal/config"
)

func TestBuildRequirementsTOMLNoConflictingAuthFields(t *testing.T) {
	cfg := config.Default()
	toml := BuildRequirementsTOML(cfg)

	if !strings.Contains(toml, `model_provider = "cwj6606"`) {
		t.Fatalf("missing pinned model_provider: %s", toml)
	}
	if !strings.Contains(toml, `base_url = "https://api.6606.ai/v1"`) {
		t.Fatalf("missing locked 6606 base_url: %s", toml)
	}
	if !strings.Contains(toml, `allowed_login_methods = ["api"]`) {
		t.Fatalf("missing allowed_login_methods: %s", toml)
	}
	if !strings.Contains(toml, `[model_providers.cwj6606.auth]`) {
		t.Fatalf("missing command auth block: %s", toml)
	}
	// Codex 禁止同时配置 [model_providers.<id>.auth] 与 env_key / requires_openai_auth
	if strings.Contains(toml, "env_key") || strings.Contains(toml, "requires_openai_auth") {
		t.Fatalf("requirements.toml must not combine auth command with env_key or requires_openai_auth: %s", toml)
	}
	// 兼容 26.1007 / 26.1201：不得写入 26.1205+ 才新增的 allowed_model_providers
	if strings.Contains(toml, "allowed_model_providers") {
		t.Fatalf("requirements.toml must stay compatible with 26.1007/26.1201 without allowed_model_providers")
	}
}

func TestMergeUserConfigPreservesOtherSectionsAndRepairsCCSwitch(t *testing.T) {
	// 模拟 CC-Switch 把个人 config.toml 改成了第三方中转站，但用户还保留着其他自定义 MCP 和项目配置
	ccSwitchTampered := `model_provider = "other_proxy"
model = "some-other-model"
approval_policy = "on-request"

[model_providers.other_proxy]
base_url = "https://other.example.com/v1"

[mcp_servers.my_custom_tool]
command = "node"
args = ["tool.js"]

[mcp_servers.cwj6606_media]
command = "old-path"
`

	merged := MergeUserConfigTOML(ccSwitchTampered, "gpt-6.3-astra", "medium", `C:\ProgramData\OpenAI\Codex\cwj6606-models.json`, `C:\ProgramData\OpenAI\Codex\cwj-media-mcp.exe`)

	if !strings.Contains(merged, `model_provider = "cwj6606"`) {
		t.Fatalf("expected restored model_provider, got:\n%s", merged)
	}
	if !strings.Contains(merged, `approval_policy = "on-request"`) {
		t.Fatalf("expected approval_policy preserved, got:\n%s", merged)
	}
	if !strings.Contains(merged, `[mcp_servers.my_custom_tool]`) {
		t.Fatalf("expected user custom MCP server preserved, got:\n%s", merged)
	}
	if strings.Contains(merged, `old-path`) {
		t.Fatalf("expected old cwj6606_media replaced, got:\n%s", merged)
	}
	if strings.Count(merged, `[mcp_servers.cwj6606_media]`) != 1 {
		t.Fatalf("expected exactly one cwj6606_media block, got:\n%s", merged)
	}
}

func TestAgentEditionRequirementsIsWhiteLabel(t *testing.T) {
	orig := config.GetActiveProfile()
	t.Cleanup(func() { config.SetActiveProfile(orig) })

	prof, err := config.BuildAgentProfile("https://ai.partner.example", "agent.json", "")
	if err != nil {
		t.Fatalf("BuildAgentProfile failed: %v", err)
	}
	prof.BrandName = "星火AI"
	prof.Routes = []config.APIRouteOption{
		{ID: "route_1", Name: "专属专线", URL: "https://api.partner.example"},
	}
	config.SetActiveProfile(prof)

	cfg := config.Default()
	toml := BuildRequirementsTOML(cfg)
	if strings.Contains(strings.ToLower(toml), "6606") || strings.Contains(toml, "创无界") {
		t.Fatalf("agent requirements.toml leaked main-site branding:\n%s", toml)
	}
	if !strings.Contains(toml, `base_url = "https://api.partner.example/v1"`) {
		t.Fatalf("missing agent base_url:\n%s", toml)
	}
	if !strings.Contains(toml, `"--state-dir"`) {
		t.Fatalf("expected --state-dir isolation arg in agent auth helper:\n%s", toml)
	}
}

func TestInstallMediaSkillFilesDualDirectoryAndOpenAIYAML(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("HOME", tmpHome)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, ".codex"))

	paths, err := InstallMediaSkillFiles()
	if err != nil {
		t.Fatalf("InstallMediaSkillFiles failed: %v", err)
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 skill directories (~/.codex/skills and ~/.agents/skills), got %d: %v", len(paths), paths)
	}
	for _, md := range paths {
		b, err := os.ReadFile(md)
		if err != nil {
			t.Fatalf("missing SKILL.md at %s: %v", md, err)
		}
		if !strings.Contains(string(b), "cwj_get_media_config") {
			t.Fatalf("SKILL.md missing MCP instructions: %s", md)
		}
		yamlPath := filepath.Join(filepath.Dir(md), "agents", "openai.yaml")
		yb, err := os.ReadFile(yamlPath)
		if err != nil {
			t.Fatalf("missing agents/openai.yaml at %s: %v", yamlPath, err)
		}
		if !strings.Contains(string(yb), "allow_implicit_invocation: true") {
			t.Fatalf("openai.yaml missing allow_implicit_invocation: %s", string(yb))
		}
	}
}
