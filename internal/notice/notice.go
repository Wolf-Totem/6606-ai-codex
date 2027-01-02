package notice

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/config"
)

const (
	// PrimaryAdminNoticeURL 优先直连 6606 后台「Codex 管理工具」实时下发接口（保存即生效，免发版）。
	PrimaryAdminNoticeURL = "https://www.6606.ai/api/codex-client/notice"
	DefaultNoticeURL      = "https://dl.6606.ai/app/notice.json"
	FallbackNoticeURL     = "https://www.6606.ai/downloads/app/notice.json"
)

// Announcement 单条流动醒目公告配置。
type Announcement struct {
	Enabled   bool   `json:"enabled"`
	Level     string `json:"level"`     // promo | info | warn | urgent
	Badge     string `json:"badge"`     // 左侧醒目标签，如「6606 官方公告」「系统公告」
	Text      string `json:"text"`      // 滚动文字正文
	LinkURL   string `json:"link_url"`  // 可选点击跳转链接
	LinkText  string `json:"link_text"` // 可选按钮文字
	Closable  bool   `json:"closable"`  // 是否允许用户本次关闭
	UpdatedAt string `json:"updated_at,omitempty"`
}

// NoticeBundle 远程 notice.json 结构：主站单独一条（main），所有代理站/启动器统一一条（launcher）。
type NoticeBundle struct {
	UpdatedAt string       `json:"updated_at"`
	Main      Announcement `json:"main"`
	Launcher  Announcement `json:"launcher"`
}

func defaultAnnouncement(edition config.Edition) Announcement {
	if edition == config.EditionAgent {
		return Announcement{
			Enabled:  true,
			Level:    "info",
			Badge:    "系统公告",
			Text:     "欢迎使用 Codex 启动器！已支持 R2 极速直连下载官方原版 Codex、自动同步最新模型、对话框原生生图/生视频技能包，以及右下角托盘静默运行与自动检查更新！",
			Closable: true,
		}
	}
	return Announcement{
		Enabled:  true,
		Level:    "promo",
		Badge:    "6606 官方公告",
		Text:     "欢迎使用 6606.ai Codex 管家！已全面支持 R2 国内极速直连下载、自动检查更新提醒、一键彻底卸载多版本冲突，以及对话框原生画图/做视频技能包，推荐绑定「gpt分组」享超值高缓不降智倍率！",
		LinkURL:  config.SiteURL,
		LinkText: "前往 6606.ai",
		Closable: true,
	}
}

// FetchForEdition 按当前版本（主站版 / 代理站启动器版）拉取对应流动公告：
// 优先直连后台实时管理接口（保存后秒级生效），不可达时自动降级到 R2 加速桶与服务器兜底，离线使用内置欢迎公告。
func FetchForEdition(ctx context.Context, edition config.Edition) Announcement {
	urls := []string{PrimaryAdminNoticeURL, DefaultNoticeURL, FallbackNoticeURL}
	for _, u := range urls {
		if bundle, err := fetchBundle(ctx, u); err == nil && bundle != nil {
			var chosen Announcement
			if edition == config.EditionAgent {
				chosen = bundle.Launcher
			} else {
				chosen = bundle.Main
			}
			chosen.UpdatedAt = bundle.UpdatedAt
			if strings.TrimSpace(chosen.Badge) == "" {
				if edition == config.EditionAgent {
					chosen.Badge = "系统公告"
				} else {
					chosen.Badge = "官方公告"
				}
			}
			if strings.TrimSpace(chosen.Level) == "" {
				chosen.Level = "promo"
			}
			// 若远程明确关闭（enabled=false）或正文为空，则不显示公告
			if !chosen.Enabled || strings.TrimSpace(chosen.Text) == "" {
				chosen.Enabled = false
			}
			return chosen
		}
	}
	return defaultAnnouncement(edition)
}

func fetchBundle(ctx context.Context, rawURL string) (*NoticeBundle, error) {
	if !strings.HasPrefix(rawURL, "https://") {
		return nil, errors.New("仅允许 HTTPS 公告地址")
	}
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "6606Codex-Notice/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("status not ok")
	}
	var b NoticeBundle
	if err := json.NewDecoder(resp.Body).Decode(&b); err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.UpdatedAt) == "" && strings.TrimSpace(b.Main.Badge) == "" && strings.TrimSpace(b.Launcher.Badge) == "" && strings.TrimSpace(b.Main.Text) == "" && strings.TrimSpace(b.Launcher.Text) == "" {
		return nil, errors.New("invalid notice bundle")
	}
	return &b, nil
}
