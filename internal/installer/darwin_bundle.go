package installer

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var dmgMountPointRe = regexp.MustCompile(`<key>mount-point</key>\s*<string>([^<]+)</string>`)

// parseDarwinDMGMountPoint 从 `hdiutil attach -plist` XML 输出中提取已挂载的卷路径（如 /Volumes/ChatGPT Installer）。
func parseDarwinDMGMountPoint(plistXML []byte) string {
	m := dmgMountPointRe.FindSubmatch(plistXML)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

const macOfficialCodexBundleID = "com.openai.codex"

// macAppInfo 描述一个 macOS .app 应用包解析后的核心元数据。
type macAppInfo struct {
	Path           string
	AppName        string // 不含 .app 后缀的包名，如 ChatGPT / Codex
	BundleID       string
	Version        string
	Executable     string
	CLIPath        string
	IsOfficial     bool
	IsCodexRelated bool
}

// parseXMLPlistTopLevelStrings 解析 Apple XML Info.plist 顶层 <dict> 中的字符串键值
// （只读顶层 dict，绝不被嵌套 CFBundleURLTypes 等子 dict 里的同名 key 污染）。
func parseXMLPlistTopLevelStrings(data []byte) map[string]string {
	out := make(map[string]string, 8)
	if len(data) == 0 || !bytes.Contains(data, []byte("<plist")) {
		return out
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dictDepth := 0
	var currentKey string
	for {
		tok, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "dict":
				dictDepth++
				if dictDepth > 1 {
					// 进入子 dict 时清空顶层 pending key，防止子内容误写入
					currentKey = ""
				}
			case "key":
				if dictDepth == 1 {
					var k string
					if dec.DecodeElement(&k, &t) == nil {
						currentKey = strings.TrimSpace(k)
					}
				}
			case "string":
				if dictDepth == 1 && currentKey != "" {
					var v string
					if dec.DecodeElement(&v, &t) == nil {
						out[currentKey] = strings.TrimSpace(v)
					}
					currentKey = ""
				}
			default:
				if dictDepth == 1 && currentKey != "" {
					// 顶层非字符串值（array/true/false/integer 等），消费掉对应的 key
					currentKey = ""
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" && dictDepth > 0 {
				dictDepth--
			}
		}
	}
	return out
}

// isManagedSelfMacApp 判断是否是本管家/启动器自身，扫描与卸载时必须严格排除。
func isManagedSelfMacApp(appFilename string) bool {
	low := strings.ToLower(strings.TrimSpace(appFilename))
	return strings.Contains(low, "6606codex") ||
		strings.Contains(low, "codexlauncher") ||
		strings.Contains(low, "codexagent")
}

// isExcludedMacAppPath 过滤掉尚未拖入本机的挂载磁盘镜像（/Volumes/）、废纸篓与系统临时转译目录。
func isExcludedMacAppPath(rawPath string) bool {
	p := filepath.ToSlash(strings.TrimSpace(rawPath))
	if p == "" {
		return true
	}
	low := strings.ToLower(p)
	if strings.HasPrefix(low, "/volumes/") {
		return true
	}
	if strings.Contains(low, "/.trash/") || strings.Contains(low, "/apptranslocation/") {
		return true
	}
	return false
}

// isMacCandidateAppFilename 判断某个 .app 文件名是否需要打开 Info.plist 进一步核验：
// 覆盖旧版 Codex.app、新版改名后的 ChatGPT.app（com.openai.codex）及各类第三方魔改 Codex 包。
func isMacCandidateAppFilename(appFilename string) bool {
	low := strings.ToLower(strings.TrimSpace(appFilename))
	if !strings.HasSuffix(low, ".app") || isManagedSelfMacApp(low) {
		return false
	}
	return strings.Contains(low, "codex") || strings.Contains(low, "chatgpt")
}

// findDarwinBundledCLI 在官方 Codex 应用包内查找内置 codex 命令行程序：
// 同时兼容新版 ChatGPT.app（v26.1218+ 移至 codex-cli 目录）与旧版 Codex.app 目录结构。
func findDarwinBundledCLI(appPath string) string {
	relCandidates := []string{
		filepath.Join("Contents", "Resources", "codex-cli", "bin", "codex"),
		filepath.Join("Contents", "Resources", "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex"),
		filepath.Join("Contents", "Resources", "codex"),
		filepath.Join("Contents", "MacOS", "codex"),
	}
	for _, rel := range relCandidates {
		p := filepath.Join(appPath, rel)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// inspectMacAppBundle 读取并识别一个 macOS .app 是否为 OpenAI 官方 Codex（com.openai.codex）
// 或其他第三方 Codex 变体。普通聊天版 ChatGPT（com.openai.chat）会被精确过滤，绝不误认或误删！
// binaryPlistReader 允许在 macOS 上传入 plutil 回调以兼容二进制格式 Info.plist。
func inspectMacAppBundle(appPath string, binaryPlistReader func(plistPath string) []byte) (macAppInfo, bool) {
	if isExcludedMacAppPath(appPath) {
		return macAppInfo{}, false
	}
	fi, err := os.Stat(appPath)
	if err != nil || !fi.IsDir() {
		return macAppInfo{}, false
	}
	base := filepath.Base(appPath)
	lowBase := strings.ToLower(base)
	if !strings.HasSuffix(lowBase, ".app") || isManagedSelfMacApp(base) {
		return macAppInfo{}, false
	}

	plistPath := filepath.Join(appPath, "Contents", "Info.plist")
	var vals map[string]string
	if raw, rerr := os.ReadFile(plistPath); rerr == nil && len(raw) > 0 {
		vals = parseXMLPlistTopLevelStrings(raw)
		if len(vals) == 0 && binaryPlistReader != nil {
			if converted := binaryPlistReader(plistPath); len(converted) > 0 {
				vals = parseXMLPlistTopLevelStrings(converted)
			}
		}
	}

	bundleID := strings.TrimSpace(vals["CFBundleIdentifier"])
	version := strings.TrimSpace(vals["CFBundleShortVersionString"])
	execName := strings.TrimSpace(vals["CFBundleExecutable"])
	appName := strings.TrimSuffix(base, ".app")

	info := macAppInfo{
		Path:       appPath,
		AppName:    appName,
		BundleID:   bundleID,
		Version:    version,
		Executable: execName,
		CLIPath:    findDarwinBundledCLI(appPath),
	}

	// 1. 最权威依据：官方 Bundle ID 固定为 com.openai.codex（无论外壳叫 Codex.app 还是新版 ChatGPT.app）
	if strings.EqualFold(bundleID, macOfficialCodexBundleID) {
		info.IsOfficial = true
		info.IsCodexRelated = true
		return info, true
	}

	// 2. 若未能读出 Bundle ID（如极旧版或 plist 损坏），仅当文件名就是 Codex.app 时兜底视为官方版
	if bundleID == "" && strings.EqualFold(base, "Codex.app") {
		info.IsOfficial = true
		info.IsCodexRelated = true
		return info, true
	}

	// 3. 非官方但文件名或 Bundle ID 含 codex：归为其他/第三方 Codex 版本
	if strings.Contains(lowBase, "codex") || strings.Contains(strings.ToLower(bundleID), "codex") {
		info.IsOfficial = false
		info.IsCodexRelated = true
		return info, true
	}

	// 4. 例如普通版 ChatGPT.app（com.openai.chat）：与 Codex 无关，直接忽略
	return macAppInfo{}, false
}

// formatMacCodexDisplayName 在新版叫 ChatGPT.app 时标注为「ChatGPT (Codex)」，方便用户一眼认出。
func formatMacCodexDisplayName(info macAppInfo) string {
	if strings.EqualFold(info.AppName, "ChatGPT") && info.IsOfficial {
		return "ChatGPT (Codex 官方版)"
	}
	return info.AppName
}
