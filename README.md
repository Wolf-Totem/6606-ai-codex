# 6606.ai Codex 管家 & Codex 启动器

官方网站：**[https://www.6606.ai](https://www.6606.ai)**

一套代码同时构建 **Windows** 与 **macOS** 桌面客户端，包含：
- **6606.ai Codex 管家**（主站版：免配置，开箱直接登录使用）
- **Codex 启动器**（通用版：同目录仅需一个 `site.json` 填写一行站点域名，品牌名、Logo、文档与线路全自动同步）

直接前往本仓库右侧 **[Releases](https://github.com/Wolf-Totem/6606-ai-codex/releases)** 页面即可下载对应系统的安装包。

---

## 核心功能

1. **官方原版 Codex 一键下载安装与版本管理**
   - 100% 安装官方原版 Codex 客户端（Windows `.msix` / macOS `.dmg`），保留官方数字签名与自动更新能力。
   - 内置 **安装包与版本中心**：优先走国内加速节点高速下载（连不上自动切服务器兜底），下载完成后自动弹出官方安装界面；内置 **一键彻底卸载多版本冲突** 工具，轻松清理旧版残留。
   - 定时自动同步最新官方 Windows 与 macOS 原版安装包，随时按需安装或更新。

2. **免密自动登录 + 账号一键选分组 + 随时秒切分组模型**
   - 登录账号后自动读取全部分组与倍率，智能推荐 `0.4X` 对话分组并一键复用或创建密钥，也支持手动粘贴密钥并免费联网验真。
   - 账号登录态与分组密钥均采用系统原生加密（Windows DPAPI / macOS 钥匙串）安全保存，下次打开软件自动登录并读取全部分组与密钥。
   - 已配置好的 Codex 可随时在软件里切换其他分组，自动实时同步该分组的最新模型清单并弹窗提示一键重启 Codex 立即生效。

3. **对话框原生画图与做视频（内置技能包与 MCP 工具）**
   - 支持分别绑定 **对话**、**图像生成**、**视频生成** 分组密钥，一键自动安装生图/生视频技能包。
   - 在 Codex 对话框里直接打字说“画一张图”或“做一个视频”即可自动调用并下载保存到指定文件夹，支持「每次先问我用哪个模型」或「默认模型直出」。

4. **全屏悬浮新手引导 + 系统托盘 + 开机自启 + 软件自动更新**
   - 内置覆盖整套界面的 **悬浮一步步新手引导**（高亮真实按钮、自动切页面）与左侧常驻 **小白新手指南**、站点快捷入口。
   - 支持一键优雅关闭 / 重启 Codex；关闭窗口默认收起到托盘/后台驻留，支持开机静默自启，并内置软件新版本弹窗提醒与一键在线自动更新。

---

## 本地编译打包

### 1. 6606 Codex 专属管家（主站版，免配置）
- **Windows**：运行 `.\scripts\build-windows.ps1`，产出 `build\bin\6606Codex.exe`
- **macOS**：运行 `./scripts/build-macos.sh arm64`（或 `amd64`），产出 `build/6606Codex-macos-*.dmg`（内置 `6606Codex.app`、`Applications` 拖拽快捷方式与 macOS 专属 `使用说明.txt`）

### 2. Codex 启动器（通用版，同目录 `site.json` 填一行域名）
- **Windows**：运行 `.\scripts\build-launcher-windows.ps1`，产出 `build\codex-launcher-windows-x64\` 与 `build\CodexLauncher-windows-x64.zip`（含 `CodexLauncher.exe` + `site.json` + Windows 专属 `使用说明.txt`）
- **macOS**：运行 `./scripts/build-launcher-macos.sh arm64`（或 `amd64`），产出 `build/CodexLauncher-macos-*.zip`（含 `CodexLauncher.app` + `site.json` + macOS 专属 `使用说明.txt`，亦支持把 `site.json` 放进 `CodexLauncher.app/Contents/Resources/site.json` 以便直接拖入「应用程序」）
- **`site.json` 只需改这一行**：
  ```json
  {
    "domain": "https://your-site-domain.com"
  }
  ```
  启动时自动请求 `https://<你的域名>/api/status` 同步品牌名、Logo、文档和 API 线路。

---

## 未签名软件首次放行说明

- **Windows**：首次双击若弹出蓝色「Windows 已保护你的电脑」提示，点 **「更多信息」→「仍要运行」**，以后不再提示。
- **macOS（无开发者证书版）**：
  1. 双击打开提示“Apple 无法验证……”时点 **「完成」**；
  2. 打开 **系统设置 → 隐私与安全性**，滑到底部点 **「仍要打开」** 并验证密码/指纹即可；
  3. 也可在终端执行一行命令放行：`xattr -cr /Applications/6606Codex.app`（或 `CodexLauncher.app`）。
