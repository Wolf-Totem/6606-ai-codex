package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/api6606"
	"github.com/6606ai/6606codex/internal/config"
)

type SyncResult struct {
	CatalogBytes     []byte   `json:"-"`
	ModelSlugs       []string `json:"model_slugs"`
	DefaultModel     string   `json:"default_model"`
	Source           string   `json:"source"`
	TemplateInfo     string   `json:"template_info"`
	ReusedCache      bool     `json:"reused_cache,omitempty"`
	RateLimitWaitSec int      `json:"rate_limit_wait_sec,omitempty"`
}

// BuildCatalog 按对话分组密钥实时拉取可用模型，并自动套用官方最新 Codex 模型能力模板生成完整 models.json。
// 若配置了远程后台接口（预留给 6606 后台自动更新开关页），会优先尝试拉取远程目录。
func BuildCatalog(ctx context.Context, cfg *config.AppConfig, chatKey string, codexBinaryPath string) (*SyncResult, error) {
	// 1. 预留：若未来配置了 6606 后台可视化开关下发的远程目录地址，优先读取
	if remote := strings.TrimSpace(cfg.RemoteCatalogURL); remote != "" && strings.HasPrefix(remote, "https://") {
		if res, err := tryFetchRemoteCatalog(ctx, remote, chatKey); err == nil {
			return res, nil
		}
	}

	// 2. 用对话分组密钥实时拉取该分组下所有可用模型（内置 5 分钟防重缓存；跨重启仍处于防刷冷却时无缝复用已落盘模型）
	allModels, fromCache, waitSec, err := api6606.ListModelsWithCacheInfo(ctx, cfg.APIBaseURL(), chatKey)
	if err != nil {
		var rlErr *api6606.RateLimitError
		if errors.As(err, &rlErr) && cfg != nil && len(cfg.Chat.Models) > 0 {
			allModels = append([]string(nil), cfg.Chat.Models...)
			fromCache = true
			waitSec = rlErr.RetryAfterSec
		} else {
			return nil, err
		}
	}

	// 3. 获取 6606 公开生图/视频模型集合，自动从对话下拉框里剔除纯媒体模型
	mediaExclude := make(map[string]struct{})
	if imgSpecs, ierr := api6606.FetchImageSpecs(ctx, cfg.APIBaseURL()); ierr == nil {
		for _, s := range imgSpecs {
			mediaExclude[strings.ToLower(strings.TrimSpace(s.Model))] = struct{}{}
		}
	}
	if vidSpecs, verr := api6606.FetchVideoSpecs(ctx, cfg.APIBaseURL()); verr == nil {
		for _, s := range vidSpecs {
			mediaExclude[strings.ToLower(strings.TrimSpace(s.Model))] = struct{}{}
		}
	}

	chatModels := filterChatModels(allModels, mediaExclude)
	if len(chatModels) == 0 {
		return nil, errors.New("当前对话分组密钥未查到可用的对话模型，请确认是否选对了对话分组")
	}

	// 4. 从已安装的官方原版 Codex 自动提取最新内置模型能力模板（codex debug models --bundled）
	bundledModels, templateInfo := loadOfficialBundledTemplates(ctx, codexBinaryPath)
	bundledBySlug := make(map[string]map[string]any, len(bundledModels))
	for _, m := range bundledModels {
		if slug, ok := m["slug"].(string); ok && slug != "" {
			bundledBySlug[strings.ToLower(slug)] = m
		}
	}

	var fallbackTemplate map[string]any
	if len(bundledModels) > 0 {
		fallbackTemplate = bundledModels[0]
	} else {
		fallbackTemplate = defaultMinimalTemplate()
	}

	brand := config.GetActiveProfile().BrandName
	if brand == "" {
		brand = "AI"
	}
	// 5. 合并生成 Codex 兼容的完整模型目录
	ordered := prioritizeChatModels(chatModels)
	finalModels := make([]map[string]any, 0, len(ordered))
	for idx, slug := range ordered {
		var entry map[string]any
		if exact, ok := bundledBySlug[strings.ToLower(slug)]; ok {
			entry = deepCloneMap(exact)
		} else {
			base := pickClosestTemplate(slug, bundledModels, fallbackTemplate)
			entry = deepCloneMap(base)
			entry["slug"] = slug
			entry["display_name"] = formatDisplayName(slug)
			entry["description"] = brand + " / " + formatDisplayName(slug)
		}
		entry["slug"] = slug
		entry["visibility"] = "list"
		entry["supported_in_api"] = true
		entry["priority"] = idx + 1
		finalModels = append(finalModels, entry)
	}

	doc := map[string]any{
		"_comment": fmt.Sprintf("%s 自动同步目录 | %d 个模型 | 同步时间 %s | 模板来源: %s", brand, len(finalModels), config.NowString(), templateInfo),
		"models":   finalModels,
	}
	rawBytes, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}

	defaultModel := ordered[0]
	if cfg.DefaultChatModel != "" {
		for _, s := range ordered {
			if s == cfg.DefaultChatModel {
				defaultModel = s
				break
			}
		}
	}

	sourceDesc := "分组密钥实时拉取 + 官方模板自动合成"
	if fromCache {
		sourceDesc = "复用本地最新缓存模型 + 官方模板自动合成"
	}

	return &SyncResult{
		CatalogBytes:     rawBytes,
		ModelSlugs:       ordered,
		DefaultModel:     defaultModel,
		Source:           sourceDesc,
		TemplateInfo:     templateInfo,
		ReusedCache:      fromCache,
		RateLimitWaitSec: waitSec,
	}, nil
}

func tryFetchRemoteCatalog(ctx context.Context, remoteURL, chatKey string) (*SyncResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, remoteURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(chatKey))
	req.Header.Set("User-Agent", "6606Codex/1.0")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Models) == 0 {
		return nil, errors.New("invalid remote catalog")
	}
	slugs := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if m.Slug != "" {
			slugs = append(slugs, m.Slug)
		}
	}
	return &SyncResult{
		CatalogBytes: body,
		ModelSlugs:   slugs,
		DefaultModel: slugs[0],
		Source:       "后台自动下发目录",
		TemplateInfo: remoteURL,
	}, nil
}

func loadOfficialBundledTemplates(ctx context.Context, codexBinaryPath string) ([]map[string]any, string) {
	if strings.TrimSpace(codexBinaryPath) == "" {
		return nil, "内置兜底模板（尚未安装官方 Codex）"
	}
	tctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	// 在临时干净目录执行，避免受本机现有 config.toml 干扰
	tmpDir, err := os.MkdirTemp("", "6606codex-bundled-*")
	if err != nil {
		return nil, "内置兜底模板"
	}
	defer os.RemoveAll(tmpDir)

	cmd := exec.CommandContext(tctx, codexBinaryPath, "debug", "models", "--bundled")
	cmd.Env = append(os.Environ(), "CODEX_HOME="+tmpDir)
	out, err := cmd.Output()
	if err != nil {
		return nil, "内置兜底模板（提取官方模板失败）"
	}
	// 输出可能包含前导日志，定位第一个 '{'
	idx := strings.IndexByte(string(out), '{')
	if idx < 0 {
		return nil, "内置兜底模板"
	}
	var parsed struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(out[idx:], &parsed); err != nil || len(parsed.Models) == 0 {
		return nil, "内置兜底模板"
	}
	return parsed.Models, "本机官方原版 Codex 最新内置模板"
}

func filterChatModels(models []string, mediaExclude map[string]struct{}) []string {
	nonChatTokens := []string{
		"embedding", "embed-", "rerank", "whisper", "tts", "transcribe",
		"moderation", "dall-e", "gpt-image", "flux", "midjourney", "mj_",
		"suno", "kling", "seedance", "wan2", "wan3", "happywan", "minimax-h",
		"veo", "sora", "vidu", "jimeng", "hailuo", "luma", "runway", "magi-",
		"imagen", "-image", "video", "audio", "speech", "realtime",
	}
	out := make([]string, 0, len(models))
	for _, m := range models {
		low := strings.ToLower(strings.TrimSpace(m))
		if low == "" {
			continue
		}
		if _, isMedia := mediaExclude[low]; isMedia {
			continue
		}
		skip := false
		for _, tok := range nonChatTokens {
			if strings.Contains(low, tok) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		out = append(out, m)
	}
	return out
}

func prioritizeChatModels(models []string) []string {
	score := func(s string) int {
		low := strings.ToLower(s)
		switch {
		case strings.HasPrefix(low, "gpt-6.3"):
			return 1
		case strings.HasPrefix(low, "gpt-6.2"):
			return 2
		case strings.HasPrefix(low, "gpt-6.1"):
			return 3
		case strings.HasPrefix(low, "gpt-6"):
			return 4
		case strings.HasPrefix(low, "gpt-5.4"), strings.HasPrefix(low, "gpt-5.3"):
			return 5
		case strings.HasPrefix(low, "gpt-5"):
			return 6
		case strings.Contains(low, "codex"):
			return 7
		case strings.HasPrefix(low, "o3"), strings.HasPrefix(low, "o4"):
			return 8
		default:
			return 20
		}
	}
	out := append([]string(nil), models...)
	sort.Slice(out, func(i, j int) bool {
		si, sj := score(out[i]), score(out[j])
		if si != sj {
			return si < sj
		}
		return out[i] < out[j]
	})
	return out
}

func pickClosestTemplate(slug string, bundled []map[string]any, fallback map[string]any) map[string]any {
	low := strings.ToLower(slug)
	for _, m := range bundled {
		bs, _ := m["slug"].(string)
		blow := strings.ToLower(bs)
		if strings.HasPrefix(low, "gpt-6") && strings.HasPrefix(blow, "gpt-6") {
			return m
		}
		if strings.HasPrefix(low, "gpt-5") && strings.HasPrefix(blow, "gpt-5") {
			return m
		}
	}
	return fallback
}

func formatDisplayName(slug string) string {
	parts := strings.Split(slug, "-")
	for i, p := range parts {
		if strings.EqualFold(p, "gpt") {
			parts[i] = "GPT"
		} else if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "-")
}

func deepCloneMap(src map[string]any) map[string]any {
	b, _ := json.Marshal(src)
	var dst map[string]any
	_ = json.Unmarshal(b, &dst)
	return dst
}

func defaultMinimalTemplate() map[string]any {
	return map[string]any{
		"slug":                    "gpt-6.2-sol",
		"display_name":            "GPT-6.2-Sol",
		"description":             "6606.ai Codex 对话模型",
		"default_reasoning_level": "medium",
		"supported_reasoning_levels": []map[string]any{
			{"effort": "low", "description": "快速响应，轻量思考"},
			{"effort": "medium", "description": "日常编码与推理均衡档"},
			{"effort": "high", "description": "复杂问题深度推理"},
			{"effort": "xhigh", "description": "超高深度推理"},
		},
		"shell_type":       "unified_exec",
		"visibility":       "list",
		"supported_in_api": true,
		"priority":         1,
	}
}

// WriteCatalogAtomic 安全落盘模型目录文件（不要求提权，只要文件已被授权当前用户可写）。
func WriteCatalogAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
