# 6606 Codex 专属管家 — 架构设计文档

> 项目目录：`E:\6606codex`  
> 目标平台：Windows (x64) + macOS (Apple Silicon / Intel) 一套代码双端打包  
> 技术栈：Go + Wails v2（系统原生 WebView，单文件轻量化 ~10-15MB）+ React/TypeScript 全中文界面

---

## 一、核心目标与防线设计

1. **锁死 6606 API 接口，防 CC-Switch 等工具切走**
   - 依托 OpenAI Codex 官方最高优先级系统策略文件：
     - Windows：`C:\ProgramData\OpenAI\Codex\requirements.toml`
     - macOS：`/etc/codex/requirements.toml`
   - 在 `requirements.toml` 中写入 `model_provider = "cwj6606"`、`[model_providers.cwj6606]`（指向 `https://api.6606.ai/v1` 或备选 `https://cf.6606.ai/v1`）、`model_catalog_json` 与 `[model_providers.cwj6606.auth]`。
   - **为什么 CC-Switch 切不走？**
     - CC-Switch 以普通用户权限运行，只修改 `~/.codex/config.toml` 与 `~/.codex/auth.json`；
     - Codex 官方在 `config_requirements.rs` 中强制用 `requirements.toml` 的 `model_provider` 和 `model_providers` 覆盖个人配置及会话参数；
     - 密钥不存于明文环境变量和 `auth.json`，而是通过独立系统级加密存储（Windows DPAPI CurrentUser / macOS Keychain），由 `[model_providers.cwj6606.auth]` 调用 `cwj-auth` 动态输出。
   - **不干扰后续免提权更新模型**：安装提权时仅把 `cwj6606-models.json` 授权当前用户可写，而 `requirements.toml` 与 `cwj-auth` 保持管理员保护。

2. **100% 跟随官方软件更新 + 按分组密钥自动更新模型**
   - **软件本体**：安装未篡改的官方原版 Codex 客户端（Windows `.msix` / macOS `.dmg`），保留官方数字签名，并显式设置 `check_for_update_on_startup = true`；首次安装优先使用同目录官方离线包，无离线包时支持自定义下载源兜底；已安装更高或相同版本绝不降级。
   - **对话模型目录（自动合成，零人工维护）**：
     - 拿着用户的**对话分组密钥**实时调用 `GET https://api.6606.ai/v1/models`；
     - 调用已安装官方 Codex 内置命令 `codex debug models --bundled` 实时提取当前官方最新模型能力模板（思考深度档位、`shell_type`、`instructions_template` 等）；
     - 将 6606 分组密钥实时可用对话模型与官方最新模板自动合成 `cwj6606-models.json`；
     - 预留可选远程目录接口（未来可在 6606 后台增加「Codex 模型目录自动同步开关面板」统一管控）。
   - **生图与视频模型**：直接由 `cwj-media-mcp` 拿着对应的**生图分组密钥**、**视频分组密钥**实时取 `/v1/models` 与 `/v1/specs/image`、`/v1/specs/video` 交集，彻底实时同步。

3. **多分组密钥管理（对话 / 生图 / 视频）**
   - 支持 **6606 账号一键登录**（对接 `https://www.6606.ai/api/user/login`，支持 2FA）：
     - 登录后自动调用 `/api/user/self/groups` 拉取该账号所有可用分组与倍率；
     - 对话密钥默认优先匹配倍率 `0.4`（`0.4X`）分组，生图/视频密钥可选择对应分组；
     - 自动查重（`/api/token/search`），若该分组已有同名启用令牌则直接复用，否则自动创建（`/api/token/`）并通过 `POST /api/token/:id/key` 取回完整 `sk-...` 加密保存。
   - 支持 **手动输入密钥**：输入后先免费调用 `GET /v1/models` 联网核验是否属于 6606 有效密钥，并实时展示该密钥可用模型数量。

4. **Codex 内置生图与生视频能力（MCP + Skill）**
   - 自动部署内置 `cwj-media-mcp`（标准 MCP stdio 服务）并在 `~/.codex/config.toml` 注册 `[mcp_servers.cwj6606_media]`；
   - 自动写入 `~/.codex/skills/6606-media/SKILL.md` 及 `requirements.toml` 的 `additional_developer_instructions`；
   - 提供工具：`cwj_get_media_config`、`cwj_list_image_models`、`cwj_generate_image`、`cwj_list_video_models`、`cwj_generate_video`；
   - 用户可在管家里设置生图/视频策略：
     - **每次出图/出视频前先询问我使用哪个模型**；
     - 或 **直接使用指定的默认生图/视频模型**；
   - 视频与异步图片任务内置防重复扣费机制（提交 POST 绝不自动重试、保存任务号轮询、下载时校验文件头与非空后原子写入本地作品目录）。

---

## 二、目录结构

```text
E:\6606codex\
├── main.go                       # Wails 桌面主程序 + --apply-system / --unlock-system 提权子命令
├── app.go                        # Wails 绑定 API（登录、拉分组、建/验 Key、模型同步、锁定、安装离线包）
├── cmd/
│   ├── cwj-auth/                 # Codex 外部加密取 Key 工具（输出 stdout）
│   └── cwj-media-mcp/            # 6606 生图 & 生视频 MCP stdio 服务
├── internal/
│   ├── config/                   # 用户本地偏好（线路、分组角色、默认模型/询问模式、输出目录）
│   ├── secret/                   # Windows DPAPI / macOS Keychain 加密存储
│   ├── api6606/                  # 6606.ai 登录、分组、令牌与媒体接口客户端
│   ├── catalog/                  # 对话模型自动合并器（/v1/models + codex debug models --bundled）
│   ├── installer/                # Windows .msix / macOS .dmg 离线安装与官方客户端检测
│   ├── lockpolicy/               # requirements.toml 生成、提权部署、防 CC-Switch 检测、Skill 与 MCP 注册
│   ├── mcpserver/                # MCP JSON-RPC 2.0 服务端与生图/视频执行器
│   └── assets/                   # 内嵌辅助二进制与兜底模型模板
├── frontend/                     # 全中文 React + Vite 前端界面
├── scripts/                      # Windows / macOS 一键编译脚本
└── .github/workflows/release.yml # GitHub Actions 双端自动编译发布
```
