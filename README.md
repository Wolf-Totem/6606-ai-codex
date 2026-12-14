# 6606.ai Codex 管家 & Codex 启动器

官方网站：**[https://www.6606.ai](https://www.6606.ai)**

一套代码同时构建 **Windows** 与 **macOS** 桌面客户端，包含：
- **6606.ai Codex 管家**（主站版：零配置文件，开箱直连 `6606.ai`）
- **Codex 启动器**（通用白标版：同目录仅需一个 `site.json` 填写一行站点域名，品牌名、Logo、文档与线路全自动同步）

直接前往本仓库右侧 **[Releases](https://github.com/Wolf-Totem/6606-ai-codex/releases)** 页面即可下载对应系统的安装包。

---

## 核心功能

1. **系统级锁死 API 接口与加密凭据（防 CC-Switch 切走）**
   - 通过 OpenAI Codex 官方最高优先级系统规则文件（Windows：`C:\ProgramData\OpenAI\Codex\requirements.toml`，macOS：`/etc/codex/requirements.toml`）锁定接口地址与登录方式（`allowed_login_methods = ["api"]`）。
   - 密钥通过 Windows DPAPI / macOS 钥匙串加密存储，由内置的 `cwj-auth` 实时提供，不落盘明文环境变量。
   - 即使本机安装了 CC-Switch 改写个人配置，不手动以管理员权限删改系统规则文件也不会切走接口和密钥。

2. **官方原版安装包版本中心（R2 加速优先 + 服务器自动兜底，不走 GitHub）**
   - 无论电脑是否已安装 Codex，首页都提供 **「安装包与版本」** 入口：默认优先从 Cloudflare R2 加速节点（`https://dl.6606.ai/codex/`）下载，连不上或卡顿超时自动无缝切到服务器兜底地址（`https://www.6606.ai/downloads/codex/`），全程不依赖 GitHub；下载到当前目录后自动拉起官方安装界面。
   - 仓库内置定时任务 `.github/workflows/sync-codex-packages.yml`，每天自动从微软商店与 OpenAI 官方抓取最新原版 Windows `.msix` 和 macOS `.dmg` 同步到 R2 加速桶并更新 `codex-manifest.json`。

3. **优雅关闭 & 一键重启 Codex + 右下角系统托盘 + 默认开机自启**
   - 关闭 Codex 采用「先通知主窗口正常退出，再按父进程树收尾」两段式关闭，彻底避免强制强杀触发 Electron 自动拉起死循环。
   - 应用配置或同步新模型后可直接点击 **「重启 Codex」** 立即生效。
   - 点窗口右上角 `×` 默认**收起到桌面右下角系统托盘**（不占任务栏、不断进程），点击托盘图标可随时恢复窗口，右键托盘图标可启动/重启 Codex 或退出程序；**开机自动启动默认开启**（免管理员权限）。

4. **全屏漂浮手把手新手引导 + 左侧分步指南 + 中转站快捷入口**
   - 内置覆盖整套界面的 **漂浮聚光灯新手引导**：高亮真实按钮、自动切换标签页、一步一步点「下一步」走完，随时可关闭或重开。
   - 左侧菜单常驻 **「小白新手指南」** 与 **中转站官网 / 文档 / 线路一键复制** 快捷入口。
   - **权限分级**：普通用户只看到极简基础界面；只有主站 Root（`role >= 100`）或站点管理员登录时才会显示系统诊断、版本清单地址与测试解锁等高级面板。

5. **账号登录自动拉分组建 Key + 对话框原生画图与做视频**
   - 登录后自动读取账户分组与倍率，自动推荐 `0.4X` 对话分组并一键复用/新建令牌；也支持手动粘贴密钥并免费调用 `/v1/models` 验真。
   - 支持分别绑定 **对话**、**生图**、**生视频** 三个分组密钥，内置 `cwj-media-mcp` 与技能指南；可在 Codex 对话框里直接说“画一张图”或“做一个视频”，支持“每次先问我用哪个模型”或“默认模型直出”。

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
