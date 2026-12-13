package lockpolicy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/assets"
	"github.com/6606ai/6606codex/internal/config"
)

const PolicyMarker = "# 6606Codex-Managed-Policy"

type LockStatus struct {
	SystemLocked       bool   `json:"system_locked"`
	LockedBaseURL      string `json:"locked_base_url"`
	AuthHelperReady    bool   `json:"auth_helper_ready"`
	MCPBinaryReady     bool   `json:"mcp_binary_ready"`
	MCPRegistered      bool   `json:"mcp_registered"`
	SkillInstalled     bool   `json:"skill_installed"`
	CatalogExists      bool   `json:"catalog_exists"`
	CatalogWritable    bool   `json:"catalog_writable"`
	UserConfigTampered bool   `json:"user_config_tampered"`
	UserConfigProvider string `json:"user_config_provider"`
	ForeignSystemLock  bool   `json:"foreign_system_lock"`
	RequirementsPath   string `json:"requirements_path"`
	CatalogPath        string `json:"catalog_path"`
}

type SystemPlan struct {
	RequirementsContent string `json:"requirements_content"`
	CatalogBytes        []byte `json:"catalog_bytes"`
	AuthBinSrc          string `json:"auth_bin_src"`
	MCPBinSrc           string `json:"mcp_bin_src"`
	OwnerUser           string `json:"owner_user"`
	CatalogDst          string `json:"catalog_dst"`
	PolicyMarker        string `json:"policy_marker"`
}

func activeMarker() string {
	m := config.GetActiveProfile().PolicyMarker
	if m == "" {
		return PolicyMarker
	}
	return m
}

func isManagedPolicyText(txt string) bool {
	return strings.Contains(txt, PolicyMarker) ||
		strings.Contains(txt, "# CodexLauncher-Managed-Policy") ||
		strings.Contains(txt, "# CodexAgent-Managed-Policy")
}

func BuildRequirementsTOML(cfg *config.AppConfig) string {
	prof := config.GetActiveProfile()
	baseURL := cfg.APIV1URL()
	catalogPath := config.SystemCatalogPath()
	authPath := config.SystemAuthBinPath()
	brand := prof.BrandName
	if brand == "" {
		brand = config.ProviderDisplay
	}
	providerID := prof.ProviderID
	if providerID == "" {
		providerID = config.ProviderID
	}
	mcpName := prof.MCPServerName
	if mcpName == "" {
		mcpName = config.MCPServerName
	}

	extraInstr := strings.Join([]string{
		fmt.Sprintf("本环境已接入 %s 多媒体工具（MCP 服务名：%s）。", brand, mcpName),
		fmt.Sprintf("当用户要求生成图片、编辑/修改图片或生成视频时，必须优先调用 %s 提供的工具：", mcpName),
		"1. 先调用 cwj_get_media_config 查看用户对生图/生视频的偏好（ask=每次先询问用哪个模型；default=优先使用用户设置的默认模型）。",
		"2. 若偏好为 ask 或未设置默认模型，先调用 cwj_list_image_models / cwj_list_video_models 获取用户对应分组密钥实时可用的最新模型与参数规范，简洁列出推荐模型并询问用户想用哪个模型与比例/时长，待确认后再调用生成工具。",
		"3. 若偏好为 default 且已有默认模型，可直接按默认模型生成（若用户口头指定了其他模型则以用户指定为准）。",
		"4. 生成完成后直接告知用户图片/视频已保存的本地绝对路径。",
	}, "\n")

	authArgs := `["--role", "chat"]`
	if prof.Edition == config.EditionAgent {
		if sd, err := config.StateDir(); err == nil && sd != "" {
			authArgs = fmt.Sprintf(`["--role", "chat", "--state-dir", %s]`, strconv.Quote(sd))
		}
	}

	var b strings.Builder
	b.WriteString(activeMarker() + "\n")
	b.WriteString(fmt.Sprintf("# 由「%s Codex 管家」自动生成。\n", brand))
	b.WriteString("model_provider = " + strconv.Quote(providerID) + "\n")
	b.WriteString("allowed_login_methods = [\"api\"]\n")
	b.WriteString("check_for_update_on_startup = true\n")
	b.WriteString("model_catalog_json = " + strconv.Quote(catalogPath) + "\n")
	b.WriteString("additional_developer_instructions = " + strconv.Quote(extraInstr) + "\n\n")

	b.WriteString("[model_providers." + providerID + "]\n")
	b.WriteString("name = " + strconv.Quote(brand) + "\n")
	b.WriteString("base_url = " + strconv.Quote(baseURL) + "\n")
	b.WriteString("wire_api = \"responses\"\n")
	b.WriteString("supports_websockets = false\n")
	b.WriteString("request_max_retries = 2\n")
	b.WriteString("stream_max_retries = 2\n")
	b.WriteString("stream_idle_timeout_ms = 300000\n\n")

	// 注意：Codex 规定 [model_providers.<id>.auth] 不可与 env_key 或 requires_openai_auth 同时出现
	b.WriteString("[model_providers." + providerID + ".auth]\n")
	b.WriteString("command = " + strconv.Quote(authPath) + "\n")
	b.WriteString("args = " + authArgs + "\n")
	b.WriteString("timeout_ms = 5000\n")
	b.WriteString("refresh_interval_ms = 300000\n")
	return b.String()
}

func BuildMediaSkillMarkdown() string {
	prof := config.GetActiveProfile()
	brand := prof.BrandName
	if brand == "" {
		brand = "AI 平台"
	}
	skillName := prof.SkillName
	if skillName == "" {
		skillName = "6606-media"
	}
	mcpName := prof.MCPServerName
	if mcpName == "" {
		mcpName = config.MCPServerName
	}

	return fmt.Sprintf(`---
name: %s
description: 当用户在 Codex 中要求生成图片、修改/垫图编辑图片或生成视频时触发。通过 %s 内置 MCP 工具（%s）按用户配置的生图/视频分组密钥实时拉取可用模型并完成出图与出视频。
---

# %s 图片与视频生成技能指南

每当用户表达「画一张图」「生成封面/海报/图标」「帮我改图」「生成一个视频」「图生视频」等需求时，严格遵循以下步骤：

1. **先读用户偏好**：调用 MCP 工具 `+"`cwj_get_media_config`"+`，确认用户是否配置了生图/视频分组密钥，以及偏好模式：
   - 如果对应角色的密钥未配置（`+"`configured: false`"+`），用通俗中文提示用户打开「%s Codex 管家」在「生图分组」或「视频分组」里登录自动建 Key 或手动填入对应分组密钥。
2. **按偏好决定「先问模型」还是「直接出图/出视频」**：
   - **当模式为 `+"`ask`"+`（每次先问我）或未设置默认模型，且用户本轮没有明确指定模型名时**：
     - 先调用 `+"`cwj_list_image_models`"+` 或 `+"`cwj_list_video_models`"+` 获取该分组密钥实时可用的最新模型清单及支持的比例/分辨率/时长规范；
     - 用简洁大白话向用户列出前几个最常用/最新模型，询问用户想选哪一个以及画幅/时长，**等用户回复确认后再调用生成工具**（避免未确认就扣费）。
   - **当模式为 `+"`default`"+`（使用默认模型）且已设置默认模型时**：
     - 若用户指定了其他模型则用用户指定的模型，否则直接使用默认模型与默认画幅/分辨率/时长调用 `+"`cwj_generate_image`"+` 或 `+"`cwj_generate_video`"+`。
3. **防重复扣费**：
   - 生图或视频请求提交后若报错或超时，**严禁擅自重试扣费接口**，应把错误信息与任务号如实告知用户。
4. **交付结果**：
   - 生成成功后，将下载保存好的本地文件路径清晰告诉用户（如在当前项目内引用素材，可按用户要求顺带复制到项目目录）。
`, skillName, brand, mcpName, brand, brand)
}

func InspectStatus() LockStatus {
	prof := config.GetActiveProfile()
	providerID := prof.ProviderID
	if providerID == "" {
		providerID = config.ProviderID
	}
	mcpName := prof.MCPServerName
	if mcpName == "" {
		mcpName = config.MCPServerName
	}
	skillName := prof.SkillName
	if skillName == "" {
		skillName = "6606-media"
	}

	st := LockStatus{
		RequirementsPath: config.SystemRequirementsPath(),
		CatalogPath:      config.SystemCatalogPath(),
	}

	if b, err := os.ReadFile(st.RequirementsPath); err == nil {
		txt := string(b)
		if isManagedPolicyText(txt) && strings.Contains(txt, `model_provider = "`+providerID+`"`) {
			st.SystemLocked = true
			re := regexp.MustCompile(`base_url\s*=\s*"([^"]+)"`)
			if m := re.FindStringSubmatch(txt); len(m) == 2 {
				st.LockedBaseURL = m[1]
			}
		} else if strings.TrimSpace(txt) != "" {
			st.ForeignSystemLock = true
		}
	}

	if fi, err := os.Stat(config.SystemAuthBinPath()); err == nil && !fi.IsDir() && fi.Size() > 1024 {
		st.AuthHelperReady = true
	}
	if fi, err := os.Stat(config.SystemMCPBinPath()); err == nil && !fi.IsDir() && fi.Size() > 1024 {
		st.MCPBinaryReady = true
	}
	if fi, err := os.Stat(st.CatalogPath); err == nil && !fi.IsDir() && fi.Size() > 10 {
		st.CatalogExists = true
		if f, err := os.OpenFile(st.CatalogPath, os.O_WRONLY|os.O_APPEND, 0); err == nil {
			st.CatalogWritable = true
			_ = f.Close()
		}
	}

	if codexHome, err := config.CodexHomeDir(); err == nil {
		if b, err := os.ReadFile(filepath.Join(codexHome, "config.toml")); err == nil {
			txt := string(b)
			if strings.Contains(txt, "[mcp_servers."+mcpName+"]") {
				st.MCPRegistered = true
			}
			reProv := regexp.MustCompile(`(?m)^\s*model_provider\s*=\s*["']([^"']+)["']`)
			if m := reProv.FindStringSubmatch(txt); len(m) == 2 {
				st.UserConfigProvider = m[1]
				if m[1] != providerID {
					st.UserConfigTampered = true
				}
			}
		}
		if _, err := os.Stat(filepath.Join(codexHome, "skills", skillName, "SKILL.md")); err == nil {
			st.SkillInstalled = true
		}
	}

	return st
}

// PrepareAndApplySystemLock 准备内嵌的辅助程序与策略文件，并触发一次系统管理员授权写入受保护目录。
func PrepareAndApplySystemLock(cfg *config.AppConfig, catalogBytes []byte) error {
	stageDir, err := os.MkdirTemp("", "codexmgr-stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	authBytes, err := resolveHelperBinary("auth")
	if err != nil {
		return err
	}
	mcpBytes, err := resolveHelperBinary("mcp")
	if err != nil {
		return err
	}

	authSrc := filepath.Join(stageDir, filepath.Base(config.SystemAuthBinPath()))
	mcpSrc := filepath.Join(stageDir, filepath.Base(config.SystemMCPBinPath()))
	if err := os.WriteFile(authSrc, authBytes, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(mcpSrc, mcpBytes, 0o755); err != nil {
		return err
	}

	owner := currentUserIdentifier()
	plan := SystemPlan{
		RequirementsContent: BuildRequirementsTOML(cfg),
		CatalogBytes:        catalogBytes,
		AuthBinSrc:          authSrc,
		MCPBinSrc:           mcpSrc,
		OwnerUser:           owner,
		CatalogDst:          config.SystemCatalogPath(),
		PolicyMarker:        activeMarker(),
	}
	planPath := filepath.Join(stageDir, "plan.json")
	rawPlan, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	if err := os.WriteFile(planPath, rawPlan, 0o600); err != nil {
		return err
	}

	return RunElevatedApply(planPath)
}

func resolveHelperBinary(kind string) ([]byte, error) {
	if kind == "auth" {
		if b, err := assets.EmbeddedAuthBinary(); err == nil {
			return b, nil
		}
	} else {
		if b, err := assets.EmbeddedMCPBinary(); err == nil {
			return b, nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		name := "cwj-auth"
		if kind == "mcp" {
			name = "cwj-media-mcp"
		}
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		for _, p := range []string{
			filepath.Join(filepath.Dir(exe), name),
			filepath.Join(filepath.Dir(exe), "..", "..", "internal", "assets", "bin", name),
		} {
			if b, err := os.ReadFile(p); err == nil && len(b) > 1024 {
				return b, nil
			}
		}
	}
	return nil, fmt.Errorf("未找到内置辅助组件 (%s)，请通过编译脚本构建完整发行版", kind)
}

// ExecuteSystemApplyPlan 由提权后的子进程执行：写入系统管理员目录，并仅对模型目录文件开放当前用户可写权限。
func ExecuteSystemApplyPlan(planPath string) error {
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return fmt.Errorf("读取部署计划失败: %w", err)
	}
	var plan SystemPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return fmt.Errorf("解析部署计划失败: %w", err)
	}

	if err := os.MkdirAll(config.SystemPolicyDir(), 0o755); err != nil {
		return fmt.Errorf("创建系统策略目录失败: %w", err)
	}
	if err := os.MkdirAll(config.SystemBinDir(), 0o755); err != nil {
		return fmt.Errorf("创建系统组件目录失败: %w", err)
	}

	if err := copyFileAtomic(plan.AuthBinSrc, config.SystemAuthBinPath(), 0o755); err != nil {
		return fmt.Errorf("安装加密取 Key 组件失败: %w", err)
	}
	if err := copyFileAtomic(plan.MCPBinSrc, config.SystemMCPBinPath(), 0o755); err != nil {
		return fmt.Errorf("安装生图/生视频 MCP 组件失败: %w", err)
	}

	catDst := strings.TrimSpace(plan.CatalogDst)
	if catDst == "" {
		catDst = config.SystemCatalogPath()
	}
	if len(plan.CatalogBytes) > 0 {
		if err := writeFileAtomic(catDst, plan.CatalogBytes, 0o644); err != nil {
			return fmt.Errorf("写入模型目录文件失败: %w", err)
		}
		_ = grantCatalogWritePermission(catDst, plan.OwnerUser)
	}

	reqPath := config.SystemRequirementsPath()
	if old, err := os.ReadFile(reqPath); err == nil && len(old) > 0 && !isManagedPolicyText(string(old)) {
		bak := reqPath + ".before-managed-" + time.Now().Format("20060102-150405")
		_ = os.WriteFile(bak, old, 0o644)
	}
	if err := writeFileAtomic(reqPath, []byte(plan.RequirementsContent), 0o644); err != nil {
		return fmt.Errorf("写入系统锁定规则 requirements.toml 失败: %w", err)
	}
	return nil
}

// ExecuteSystemUnlock 提权移除本管家生成的锁定策略（原文件留存备份）。
func ExecuteSystemUnlock() error {
	reqPath := config.SystemRequirementsPath()
	old, err := os.ReadFile(reqPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !isManagedPolicyText(string(old)) {
		return errors.New("当前系统的 requirements.toml 不是由本管家生成的，已中止解除以免误删组织策略")
	}
	bak := reqPath + ".unlocked-" + time.Now().Format("20060102-150405")
	_ = os.WriteFile(bak, old, 0o644)
	return os.Remove(reqPath)
}

// ApplyUserConfig 安全更新 ~/.codex/config.toml（保留其他配置并自动备份）和多媒体 Skill 指南。
func ApplyUserConfig(cfg *config.AppConfig, defaultModel string) (backupPath string, err error) {
	prof := config.GetActiveProfile()
	codexHome, err := config.CodexHomeDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(codexHome, 0o755); err != nil {
		return "", err
	}

	skillName := prof.SkillName
	if skillName == "" {
		skillName = "6606-media"
	}
	skillDir := filepath.Join(codexHome, "skills", skillName)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return "", err
	}
	if err := writeFileAtomic(filepath.Join(skillDir, "SKILL.md"), []byte(BuildMediaSkillMarkdown()), 0o644); err != nil {
		return "", err
	}

	cfgPath := filepath.Join(codexHome, "config.toml")
	oldBytes, readErr := os.ReadFile(cfgPath)
	oldText := ""
	if readErr == nil {
		oldText = strings.TrimPrefix(string(oldBytes), "\uFEFF")
	}

	var mcpArgs []string
	if prof.Edition == config.EditionAgent {
		if sd, serr := config.StateDir(); serr == nil && sd != "" {
			mcpArgs = []string{"--state-dir", sd}
		}
	}
	nextText := MergeUserConfigTOMLWithProfile(
		oldText,
		prof.ProviderID,
		prof.MCPServerName,
		defaultModel,
		cfg.DefaultReasoning,
		config.SystemCatalogPath(),
		config.SystemMCPBinPath(),
		mcpArgs,
	)
	if readErr == nil && string(oldBytes) != nextText {
		backupPath = cfgPath + ".before-managed-" + time.Now().Format("20060102-150405")
		_ = os.WriteFile(backupPath, oldBytes, 0o600)
	}
	if err := writeFileAtomic(cfgPath, []byte(nextText), 0o600); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

// MergeUserConfigTOML 保留向后兼容签名（用于单元测试与主站默认参数）。
func MergeUserConfigTOML(oldText, defaultModel, reasoning, catalogPath, mcpBinPath string) string {
	return MergeUserConfigTOMLWithProfile(oldText, config.ProviderID, config.MCPServerName, defaultModel, reasoning, catalogPath, mcpBinPath, nil)
}

func MergeUserConfigTOMLWithProfile(oldText, providerID, mcpServerName, defaultModel, reasoning, catalogPath, mcpBinPath string, mcpArgs []string) string {
	if providerID == "" {
		providerID = config.ProviderID
	}
	if mcpServerName == "" {
		mcpServerName = config.MCPServerName
	}
	norm := strings.ReplaceAll(oldText, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	topManagedKey := regexp.MustCompile(`^\s*(model_provider|model|model_reasoning_effort|model_catalog_json)\s*=`)
	inTop := true
	skipMCP := false
	keep := make([]string, 0, len(lines))

	mcpHeader := "[mcp_servers." + mcpServerName + "]"
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			inTop = false
			if trim == mcpHeader || strings.HasPrefix(trim, "[mcp_servers."+mcpServerName+".") {
				skipMCP = true
				continue
			}
			skipMCP = false
		}
		if skipMCP {
			continue
		}
		if inTop {
			if trim == "# 6606Codex-User-Header" || trim == "# CodexManager-User-Header" || topManagedKey.MatchString(line) {
				continue
			}
		}
		keep = append(keep, line)
	}

	rest := strings.Trim(strings.Join(keep, "\n"), "\n")

	var header strings.Builder
	header.WriteString("# CodexManager-User-Header\n")
	header.WriteString("model_provider = " + strconv.Quote(providerID) + "\n")
	if strings.TrimSpace(defaultModel) != "" {
		header.WriteString("model = " + strconv.Quote(strings.TrimSpace(defaultModel)) + "\n")
	}
	if strings.TrimSpace(reasoning) != "" {
		header.WriteString("model_reasoning_effort = " + strconv.Quote(strings.TrimSpace(reasoning)) + "\n")
	}
	header.WriteString("model_catalog_json = " + strconv.Quote(catalogPath) + "\n")

	argsTOML := "[]"
	if len(mcpArgs) > 0 {
		quoted := make([]string, 0, len(mcpArgs))
		for _, a := range mcpArgs {
			quoted = append(quoted, strconv.Quote(a))
		}
		argsTOML = "[" + strings.Join(quoted, ", ") + "]"
	}

	var mcpBlock strings.Builder
	mcpBlock.WriteString(mcpHeader + "\n")
	mcpBlock.WriteString("command = " + strconv.Quote(mcpBinPath) + "\n")
	mcpBlock.WriteString("args = " + argsTOML + "\n")
	mcpBlock.WriteString("enabled = true\n")
	mcpBlock.WriteString("startup_timeout_sec = 20\n")
	mcpBlock.WriteString("tool_timeout_sec = 660\n")

	var out strings.Builder
	out.WriteString(header.String())
	if rest != "" {
		out.WriteString("\n")
		out.WriteString(rest)
		out.WriteString("\n")
	}
	out.WriteString("\n")
	out.WriteString(mcpBlock.String())

	res := out.String()
	if runtime.GOOS == "windows" {
		res = strings.ReplaceAll(res, "\n", "\r\n")
	}
	return res
}

func currentUserIdentifier() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFileAtomic(dst, b, mode)
}

func writeFileAtomic(dst string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
