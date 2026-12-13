# 6606 Codex 专属管家

面向 **6606.ai（创无界）** 用户的跨平台 Codex 封装与多媒体增强管家（一套代码支持 **Windows** 与 **macOS**）。

## 核心能力

1. **系统级锁死 6606 API 接口（防 CC-Switch 切走）**
   - 通过 OpenAI Codex 官方最高优先级系统规则文件（Windows：`C:\ProgramData\OpenAI\Codex\requirements.toml`，macOS：`/etc/codex/requirements.toml`）锁定 `model_provider = "cwj6606"`、`base_url = "https://api.6606.ai/v1"`（仅允许在 6606 国内主线与 `cf.6606.ai` 之间切换）以及禁用官方账号登录（`allowed_login_methods = ["api"]`）。
   - 密钥不存入明文环境变量和 `auth.json`，而是通过 Windows DPAPI / macOS 钥匙串系统加密，由内置的 `cwj-auth` 组件动态提供。
   - 即使电脑里装了 CC-Switch 并改写个人 `~/.codex/config.toml`，不手动以管理员身份删改系统策略文件就绝对切不走接口与对话密钥。

2. **离线包自动下载与拉起安装 + 100% 跟随官方更新**
   - **客户端本体**：检测未安装官方 Codex 时，优先识别当前目录附带的官方离线包；若本地没有，直接从 6606 服务器下载到当前目录（实时显示「下载 Codex 中.....」进度条），下载完成后自动打开官方安装窗口交给用户点击完成；保留官方数字签名，后续自动跟随官方更新。
   - **对话模型**：拿着对话分组密钥实时调用 `/v1/models`，自动提取本机已安装官方原版 Codex 的最新内置模板（`codex debug models --bundled`）合成模型目录，零手工维护；且已预留对接未来 6606 后台“自动同步开关面板”接口。
   - **生图 / 视频模型**：实时取对应分组密钥 `/v1/models` 与 `/v1/specs/image`、`/v1/specs/video` 交集，随站内上架实时生效。

3. **面向小白的极简体验 + Root 权限分级**
   - 普通用户端仅展示清晰易懂的基础配置，不暴露底层系统策略路径与解锁项；登录 6606 的 Root 管理员账号（`role >= 100`）后才显示系统锁定诊断、离线包镜像配置与测试解锁等高级面板。
   - 左侧菜单常驻 **「小白新手指南」**（5 步详细教程，实时打勾联动，首页引导可随时关闭）以及 **6606 中转站网址与双线路快捷入口**。

3. **6606 账号一键登录自动拉分组建 Key + 手动填 Key 验真**
   - 支持同时配置 **对话写代码（推荐 0.4X）**、**图像生成**、**视频生成** 三个独立分组密钥。
   - 账号登录后自动拉取全部可用分组与倍率，一键复用已有同名令牌或自动新建永不过期无限额令牌；手动粘贴密钥会先免费调用 `/v1/models` 核验真伪。

4. **Codex 对话框原生画图与做视频（内置 MCP + Skill）**
   - 自动部署内置 `cwj-media-mcp` 插件与 `6606-media` 技能指南。
   - 用户可自由设置生图/视频策略：**「每次先问我用哪个模型」** 或 **「直接使用默认模型」**；生成后自动校验文件头并保存到指定本地目录，视频提交绝不自动重试防重复扣费。

---

## 本地编译打包

### Windows（产出单文件 `build\bin\6606Codex.exe`）
```powershell
.\scripts\build-windows.ps1
```
> 若要发「完整离线包」，把官方原版 `ChatGPT-x64.msix` 与 `6606Codex.exe` 放在同一个文件夹一起压缩分发即可；若发「精简版」，仅发单个 `6606Codex.exe`（约 10-15MB）。

### macOS（本机或 GitHub Actions 自动产出 `.dmg`）
```bash
chmod +x scripts/build-macos.sh
./scripts/build-macos.sh arm64   # Apple Silicon (M1/M2/M3/M4)
./scripts/build-macos.sh amd64   # Intel Mac
```

---

## 未签名软件首次放行说明（给终端用户）

- **Windows**：首次双击若出现蓝色「Windows 已保护你的电脑」提示，点 **「更多信息」→「仍要运行」**，以后不再弹窗。
- **macOS（无开发者证书版）**：
  1. 双击打开提示“Apple 无法验证……”时点 **「完成」**；
  2. 打开 **系统设置 → 隐私与安全性**，滑到底部点 **「仍要打开」** 并验证密码/指纹即可（此后不再弹窗）；
  3. 也可在终端运行一行放行：`xattr -cr /Applications/6606Codex.app`
