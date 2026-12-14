# 6606.ai Codex 管家 & Codex 启动器 — 项目架构说明

> 目标平台：Windows (x64) + macOS (Apple Silicon / Intel) 一套代码双端打包  
> 技术栈：Go + Wails v2（系统原生 WebView，轻量化单文件）+ React / TypeScript 全中文界面

---

## 一、核心模块设计

1. **官方原版客户端管理与版本中心**
   - 保留官方原版 Codex 客户端（Windows `.msix` / macOS `.dmg`）数字签名与自动更新机制。
   - 通过加速节点 + 服务器自动兜底提供高速下载，并内置多版本检测、优雅关闭/重启与一键彻底卸载冲突版本能力。

2. **账号免密自动登录与多分组模型实时同步**
   - 对接站点登录（支持 2FA）、分组倍率查询与令牌管理接口，自动推荐 `0.4X` 对话分组并一键复用或创建专属密钥，也支持手动粘贴密钥联网核验。
   - 登录会话、账号凭据与多角色密钥全部采用系统原生加密（Windows DPAPI / macOS Keychain）保存，下次打开自动恢复登录与分组。
   - 实时结合分组可用模型列表与官方模型能力模板自动生成模型目录，换分组后免重复繁琐配置即可立即切换对应模型。

3. **对话框原生生图与生视频（MCP + Skill）**
   - 内置 `cwj-media-mcp` 标准 MCP stdio 服务并自动安装生图/生视频技能包，让用户在 Codex 聊天框直接出图、改图与生成视频。
   - 支持「每次询问模型」或「默认模型直出」，异步任务内置防重复扣费保护与媒体文件完整性校验。

4. **通用 Codex 启动器与在线自动更新**
   - 通过同目录（或 macOS `.app/Contents/Resources/`）的 `site.json` 单行域名自动发现品牌名称、Logo、文档和专属线路。
   - 内置桌面软件版本检查弹窗、SHA-256 校验、原地原子覆盖更新与自动重启。

---

## 二、目录结构

```text
6606codex/
├── main.go                       # Wails 桌面主程序入口与双版本构建切换
├── app.go                        # Wails 绑定 API（登录、分组、模型同步、安装、更新、公告）
├── cmd/
│   ├── cwj-auth/                 # 系统加密凭据读取辅助工具
│   └── cwj-media-mcp/            # 生图 & 生视频 MCP stdio 服务
├── internal/
│   ├── config/                   # 本地偏好配置与站点配置解析（支持 site.json）
│   ├── secret/                   # Windows DPAPI / macOS Keychain 加密存储
│   ├── api6606/                  # 登录、2FA、分组、令牌与模型接口客户端
│   ├── catalog/                  # 对话模型实时拉取与模板自动合并
│   ├── installer/                # 官方 Codex 检测、高速下载、安装、启停与卸载
│   ├── lockpolicy/               # Codex 配置写入、技能包安装与 MCP 注册
│   ├── mcpserver/                # MCP JSON-RPC 2.0 服务端与生图/视频执行器
│   ├── notice/                   # 顶部流动公告拉取
│   ├── updater/                  # 桌面软件自动检查更新、哈希校验与原地替换
│   ├── tray/                     # 系统托盘控制
│   ├── autostart/                # 开机自动启动管理
│   └── assets/                   # 内嵌辅助组件与兜底模板
├── frontend/                     # 全中文 React + Vite 前端界面与悬浮新手引导
├── launcher/                     # 通用启动器模板（site.json、Win/Mac 专属使用说明）
├── scripts/                      # Windows / macOS 一键编译打包脚本
└── .github/workflows/            # GitHub Actions 双端自动发版与定时官方包同步
```
