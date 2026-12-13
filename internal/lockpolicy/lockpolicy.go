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
	UserConfigTampered bool   `json:"user_config_tampered"` // 检测到 ~/.codex/config.toml 被 CC-Switch 等改成其他服务商
	UserConfigProvider string `json:"user_config_provider"`
	ForeignSystemLock  bool   `json:"foreign_system_lock"` // 存在第三方非 6606 的 requirements.toml
	RequirementsPath   string `json:"requirements_path"`
	CatalogPath        string `json:"catalog_path"`
}

type SystemPlan struct {
	RequirementsContent string `json:"requirements_content"`
	CatalogBytes        []byte `json:"catalog_bytes"`
	AuthBinSrc          string `json:"auth_bin_src"`
	MCPBinSrc           string `json:"mcp_bin_src"`
	OwnerUser           string `json:"owner_user"`
}

func BuildRequirementsTOML(cfg *config.AppConfig) string {
	baseURL := cfg.APIV1URL()
	catalogPath := config.SystemCatalogPath()
	authPath := config.SystemAuthBinPath()

	extraInstr := strings.Join([]string{
		"本环境已接入创无界 6606.ai 多媒体工具（MCP 服务名：cwj6606_media）。",
		"当用户要求生成图片、编辑/修改图片或生成视频时，必须优先调用 cwj6606_media 提供的工具：",
		"1. 先调用 cwj_get_media_config 查看用户对生图/生视频的偏好（ask=每次先询问用哪个模型；default=优先使用用户设置的默认模型）。",
		"2. 若偏好为 ask 或未设置默认模型，先调用 cwj_list_image_models / cwj_list_video_models 获取用户对应分组密钥实时可用的最新模型与参数规范，简洁列出推荐模型并询问用户想用哪个模型与比例/时长，待确认后再调用生成工具。",
		"3. 若偏好为 default 且已有默认模型，可直接按默认模型生成（若用户口头指定了其他模型则以用户指定为准）。",
		"4. 生成完成后直接告知用户图片/视频已保存的本地绝对路径。",
	}, "\n")

	var b strings.Builder
	b.WriteString(PolicyMarker + "\n")
	b.WriteString("# 由「6606 Codex 专属管家」自动生成。此文件位于系统管理员保护目录，用于防止 CC-Switch 等普通工具切走接口与密钥。\n")
	b.WriteString("model_provider = " + strconv.Quote(config.ProviderID) + "\n")
	b.WriteString("allowed_login_methods = [\"api\"]\n")
	b.WriteString("check_for_update_on_startup = true\n")
	b.WriteString("model_catalog_json = " + strconv.Quote(catalogPath) + "\n")
	b.WriteString("additional_developer_instructions = " + strconv.Quote(extraInstr) + "\n\n")

	b.WriteString("[model_providers." + config.ProviderID + "]\n")
	b.WriteString("name = " + strconv.Quote(config.ProviderDisplay) + "\n")
	b.WriteString("base_url = " + strconv.Quote(baseURL) + "\n")
	b.WriteString("wire_api = \"responses\"\n")
	b.WriteString("supports_websockets = false\n")
	b.WriteString("request_max_retries = 2\n")
	b.WriteString("stream_max_retries = 2\n")
	b.WriteString("stream_idle_timeout_ms = 300000\n\n")

	// 注意：Codex 规定 [model_providers.<id>.auth] 不可与 env_key 或 requires_openai_auth 同时出现
	b.WriteString("[model_providers." + config.ProviderID + ".auth]\n")
	b.WriteString("command = " + strconv.Quote(authPath) + "\n")
	b.WriteString("args = [\"--role\", \"chat\"]\n")
	b.WriteString("timeout_ms = 5000\n")
	b.WriteString("refresh_interval_ms = 300000\n")
	return b.String()
}

func BuildMediaSkillMarkdown() string {
	return `---
name: 6606-media
description: 当用户在 Codex 中要求生成图片、修改/垫图编辑图片或生成视频时触发。通过 6606.ai 内置 MCP 工具（cwj6606_media）按用户配置的生图/视频分组密钥实时拉取可用模型并完成出图与出视频。
---

# 6606.ai 图片与视频生成技能指南

每当用户表达「画一张图」「生成封面/海报/图标」「帮我改图」「生成一个视频」「图生视频」等需求时，严格遵循以下步骤：

1. **先读用户偏好**：调用 MCP 工具 ` + "`cwj_get_media_config`" + `，确认用户是否配置了生图/视频分组密钥，以及偏好模式：
   - 如果对应角色的密钥未配置（` + "`configured: false`" + `），用通俗中文提示用户打开「6606 Codex 专属管家」在「生图分组」或「视频分组」里登录自动建 Key 或手动填入对应分组密钥。
2. **按偏好决定「先问模型」还是「直接出图/出视频」**：
   - **当模式为 ` + "`ask`" + `（每次先问我）或未设置默认模型，且用户本轮没有明确指定模型名时**：
     - 先调用 ` + "`cwj_list_image_models`" + ` 或 ` + "`cwj_list_video_models`" + ` 获取该分组密钥实时可用的最新模型清单及支持的比例/分辨率/时长规范；
     - 用简洁大白话向用户列出前几个最常用/最新模型，询问用户想选哪一个以及画幅/时长，**等用户回复确认后再调用生成工具**（避免未确认就扣费）。
   - **当模式为 ` + "`default`" + `（使用默认模型）且已设置默认模型时**：
     - 若用户指定了其他模型则用用户指定的模型，否则直接使用默认模型与默认画幅/分辨率/时长调用 ` + "`cwj_generate_image`" + ` 或 ` + "`cwj_generate_video`" + `。
3. **防重复扣费**：
   - 生图或视频请求提交后若报错或超时，**严禁擅自重试扣费接口**，应把错误信息与任务号如实告知用户。
4. **交付结果**：
   - 生成成功后，将下载保存好的本地文件路径清晰告诉用户（如在当前项目内引用素材，可按用户要求顺带复制到项目目录）。
`
}

func InspectStatus() LockStatus {
	st := LockStatus{
		RequirementsPath: config.SystemRequirementsPath(),
		CatalogPath:      config.SystemCatalogPath(),
	}

	if b, err := os.ReadFile(st.RequirementsPath); err == nil {
		txt := string(b)
		if strings.Contains(txt, PolicyMarker) && strings.Contains(txt, config.ProviderID) {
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
			if strings.Contains(txt, "[mcp_servers."+config.MCPServerName+"]") {
				st.MCPRegistered = true
			}
			reProv := regexp.MustCompile(`(?m)^\s*model_provider\s*=\s*["']([^"']+)["']`)
			if m := reProv.FindStringSubmatch(txt); len(m) == 2 {
				st.UserConfigProvider = m[1]
				if m[1] != config.ProviderID {
					st.UserConfigTampered = true
				}
			}
		}
		if _, err := os.Stat(filepath.Join(codexHome, "skills", "6606-media", "SKILL.md")); err == nil {
			st.SkillInstalled = true
		}
	}

	return st
}

// PrepareAndApplySystemLock 准备内嵌的辅助程序与策略文件，并触发一次系统管理员授权写入受保护目录。
func PrepareAndApplySystemLock(cfg *config.AppConfig, catalogBytes []byte) error {
	stageDir, err := os.MkdirTemp("", "6606codex-stage-*")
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
	// 开发调试回退：查找当前可执行文件同目录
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

	// 1. 部署 cwj-auth 与 cwj-media-mcp 到受保护的系统目录
	if err := copyFileAtomic(plan.AuthBinSrc, config.SystemAuthBinPath(), 0o755); err != nil {
		return fmt.Errorf("安装加密取 Key 组件失败: %w", err)
	}
	if err := copyFileAtomic(plan.MCPBinSrc, config.SystemMCPBinPath(), 0o755); err != nil {
		return fmt.Errorf("安装生图/生视频 MCP 组件失败: %w", err)
	}

	// 2. 写入系统级模型目录文件，并仅将该文件授权给当前用户可写（后续自动刷新模型不再弹管理员框）
	if len(plan.CatalogBytes) > 0 {
		if err := writeFileAtomic(config.SystemCatalogPath(), plan.CatalogBytes, 0o644); err != nil {
			return fmt.Errorf("写入模型目录文件失败: %w", err)
		}
		_ = grantCatalogWritePermission(config.SystemCatalogPath(), plan.OwnerUser)
	}

	// 3. 备份已有非 6606 的 requirements.toml，再写入 6606 系统锁定策略
	reqPath := config.SystemRequirementsPath()
	if old, err := os.ReadFile(reqPath); err == nil && len(old) > 0 && !strings.Contains(string(old), PolicyMarker) {
		bak := reqPath + ".before-6606-" + time.Now().Format("20060102-150405")
		_ = os.WriteFile(bak, old, 0o644)
	}
	if err := writeFileAtomic(reqPath, []byte(plan.RequirementsContent), 0o644); err != nil {
		return fmt.Errorf("写入系统锁定规则 requirements.toml 失败: %w", err)
	}
	return nil
}

// ExecuteSystemUnlock 提权移除 6606 锁定策略（若存在备份则留存记录）。
func ExecuteSystemUnlock() error {
	reqPath := config.SystemRequirementsPath()
	old, err := os.ReadFile(reqPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !strings.Contains(string(old), PolicyMarker) {
		return errors.New("当前系统的 requirements.toml 不是由 6606 管家生成的，已中止解除以免误删组织策略")
	}
	bak := reqPath + ".unlocked-" + time.Now().Format("20060102-150405")
	_ = os.WriteFile(bak, old, 0o644)
	return os.Remove(reqPath)
}

// ApplyUserConfig 安全更新 ~/.codex/config.toml（保留其他配置并自动备份）和 6606-media Skill 指南。
func ApplyUserConfig(cfg *config.AppConfig, defaultModel string) (backupPath string, err error) {
	codexHome, err := config.CodexHomeDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(codexHome, 0o755); err != nil {
		return "", err
	}

	// 1. 写入 6606 生图/生视频行为指南 Skill
	skillDir := filepath.Join(codexHome, "skills", "6606-media")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return "", err
	}
	if err := writeFileAtomic(filepath.Join(skillDir, "SKILL.md"), []byte(BuildMediaSkillMarkdown()), 0o644); err != nil {
		return "", err
	}

	// 2. 安全合并 ~/.codex/config.toml
	cfgPath := filepath.Join(codexHome, "config.toml")
	oldBytes, readErr := os.ReadFile(cfgPath)
	oldText := ""
	if readErr == nil {
		oldText = strings.TrimPrefix(string(oldBytes), "\uFEFF")
	}

	nextText := MergeUserConfigTOML(oldText, defaultModel, cfg.DefaultReasoning, config.SystemCatalogPath(), config.SystemMCPBinPath())
	if readErr == nil && string(oldBytes) != nextText {
		backupPath = cfgPath + ".before-6606-" + time.Now().Format("20060102-150405")
		_ = os.WriteFile(backupPath, oldBytes, 0o600)
	}
	if err := writeFileAtomic(cfgPath, []byte(nextText), 0o600); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

// MergeUserConfigTOML 保留用户原有其他节，安全更新顶层模型项与 [mcp_servers.cwj6606_media]。
func MergeUserConfigTOML(oldText, defaultModel, reasoning, catalogPath, mcpBinPath string) string {
	norm := strings.ReplaceAll(oldText, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	topManagedKey := regexp.MustCompile(`^\s*(model_provider|model|model_reasoning_effort|model_catalog_json)\s*=`)
	inTop := true
	skipMCP := false
	keep := make([]string, 0, len(lines))

	mcpHeader := "[mcp_servers." + config.MCPServerName + "]"
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			inTop = false
			if trim == mcpHeader || strings.HasPrefix(trim, "[mcp_servers."+config.MCPServerName+".") {
				skipMCP = true
				continue
			}
			skipMCP = false
		}
		if skipMCP {
			continue
		}
		if inTop {
			if trim == "# 6606Codex-User-Header" || topManagedKey.MatchString(line) {
				continue
			}
		}
		keep = append(keep, line)
	}

	rest := strings.Trim(strings.Join(keep, "\n"), "\n")

	var header strings.Builder
	header.WriteString("# 6606Codex-User-Header\n")
	header.WriteString("model_provider = " + strconv.Quote(config.ProviderID) + "\n")
	if strings.TrimSpace(defaultModel) != "" {
		header.WriteString("model = " + strconv.Quote(strings.TrimSpace(defaultModel)) + "\n")
	}
	if strings.TrimSpace(reasoning) != "" {
		header.WriteString("model_reasoning_effort = " + strconv.Quote(strings.TrimSpace(reasoning)) + "\n")
	}
	header.WriteString("model_catalog_json = " + strconv.Quote(catalogPath) + "\n")

	var mcpBlock strings.Builder
	mcpBlock.WriteString(mcpHeader + "\n")
	mcpBlock.WriteString("command = " + strconv.Quote(mcpBinPath) + "\n")
	mcpBlock.WriteString("args = []\n")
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
