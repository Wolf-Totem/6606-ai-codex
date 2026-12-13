package autostart

import (
	"fmt"
	"os"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
)

func appEntryID() string {
	prof := config.GetActiveProfile()
	if prof.Edition == config.EditionAgent {
		slug := config.AgentSlugFromHost(prof.AgentDomain)
		return "CodexLauncher_" + slug
	}
	return "6606CodexManager"
}

func currentExePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法定位当前程序路径: %w", err)
	}
	return strings.TrimSpace(p), nil
}
