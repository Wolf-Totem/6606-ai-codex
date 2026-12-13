import React, { useEffect, useState } from "react";
import {
  CheckCircle2,
  Film,
  FolderOpen,
  Image as ImageIcon,
  KeyRound,
  Lock,
  MessageSquareCode,
  Play,
  RefreshCw,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Unlock,
} from "lucide-react";
import { api, DashboardState, GroupItem, MediaSettings } from "./api";

type TabKey = "home" | "keys" | "media" | "settings";
type RoleKey = "chat" | "image" | "video";

export default function App() {
  const [tab, setTab] = useState<TabKey>("home");
  const [dash, setDash] = useState<DashboardState | null>(null);
  const [busy, setBusy] = useState<string>("");
  const [toast, setToast] = useState<{ kind: "ok" | "err" | "warn"; text: string } | null>(null);

  // 登录与分组状态
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [need2FA, setNeed2FA] = useState(false);
  const [twoFACode, setTwoFACode] = useState("");
  const [groups, setGroups] = useState<GroupItem[]>([]);

  // 三个密钥槽位的输入状态
  const [roleTab, setRoleTab] = useState<Record<RoleKey, "auto" | "manual">>({
    chat: "auto",
    image: "auto",
    video: "auto",
  });
  const [selectedGroup, setSelectedGroup] = useState<Record<RoleKey, string>>({
    chat: "",
    image: "",
    video: "",
  });
  const [manualKey, setManualKey] = useState<Record<RoleKey, string>>({
    chat: "",
    image: "",
    video: "",
  });
  const [manualLabel, setManualLabel] = useState<Record<RoleKey, string>>({
    chat: "0.4X 对话分组",
    image: "生图分组",
    video: "视频分组",
  });

  // 离线包路径 & 媒体设置 & 高级设置
  const [offlinePath, setOfflinePath] = useState("");
  const [mediaForm, setMediaForm] = useState<MediaSettings | null>(null);
  const [defaultChatModel, setDefaultChatModel] = useState("");
  const [defaultReasoning, setDefaultReasoning] = useState("medium");
  const [autoSyncModels, setAutoSyncModels] = useState(true);
  const [remoteCatalogURL, setRemoteCatalogURL] = useState("");
  const [offlineDownloadURL, setOfflineDownloadURL] = useState("");

  const notify = (kind: "ok" | "err" | "warn", text: string) => setToast({ kind, text });

  const applyDashboard = (d: DashboardState) => {
    setDash(d);
    if (d.config.username && !username) setUsername(d.config.username);
    if (d.codex.offline_package_path && !offlinePath) setOfflinePath(d.codex.offline_package_path);
    setMediaForm({ ...d.config.media });
    setDefaultChatModel(d.config.default_chat_model || "");
    setDefaultReasoning(d.config.default_reasoning || "medium");
    setAutoSyncModels(d.config.auto_sync_models);
    setRemoteCatalogURL(d.config.remote_catalog_url || "");
    setOfflineDownloadURL(d.config.offline_download_url || "");
  };

  const refresh = async () => {
    try {
      const d = await api.getDashboard();
      applyDashboard(d);
    } catch (e: any) {
      notify("err", String(e?.message || e));
    }
  };

  useEffect(() => {
    refresh();
  }, []);

  const run = async (label: string, fn: () => Promise<void>) => {
    setBusy(label);
    setToast(null);
    try {
      await fn();
    } catch (e: any) {
      notify("err", String(e?.message || e));
    } finally {
      setBusy("");
    }
  };

  const loadGroupsAndAutoPick = async () => {
    const list = await api.fetchGroups6606();
    setGroups(list);
    setSelectedGroup((prev) => {
      const next = { ...prev };
      if (!next.chat) {
        const rec = list.find((g) => g.recommended_chat);
        next.chat = rec ? rec.name : list[0]?.name || "";
      }
      if (!next.image) {
        const img = list.find(
          (g) =>
            g.name.includes("图") ||
            g.desc.includes("图") ||
            g.name.toLowerCase().includes("image")
        );
        next.image = img ? img.name : list[0]?.name || "";
      }
      if (!next.video) {
        const vid = list.find(
          (g) =>
            g.name.includes("视频") ||
            g.desc.includes("视频") ||
            g.name.toLowerCase().includes("video")
        );
        next.video = vid ? vid.name : list[0]?.name || "";
      }
      return next;
    });
  };

  const handleLogin = () =>
    run("正在登录 6606 账号...", async () => {
      const res = await api.login6606(username, password);
      if (res.need_2fa) {
        setNeed2FA(true);
        notify("warn", "账号已开启两步验证，请输入 6 位动态验证码完成登录。");
        return;
      }
      setNeed2FA(false);
      setPassword("");
      await loadGroupsAndAutoPick();
      await refresh();
      notify("ok", `登录成功！欢迎 ${res.user.username}，已自动拉取你的全部可用分组。`);
    });

  const handleVerify2FA = () =>
    run("正在完成两步验证...", async () => {
      const res = await api.verify2FA6606(twoFACode);
      setNeed2FA(false);
      setTwoFACode("");
      setPassword("");
      await loadGroupsAndAutoPick();
      await refresh();
      notify("ok", `两步验证通过！欢迎 ${res.user.username}，已自动拉取你的全部可用分组。`);
    });

  const handleAutoBind = (role: RoleKey) =>
    run("正在获取/创建分组密钥并拉取模型...", async () => {
      const groupName = selectedGroup[role];
      if (!groupName) {
        throw new Error("请先登录 6606 账号并选择对应分组");
      }
      const res = await api.autoBindGroupKey(role, groupName);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleManualSave = (role: RoleKey) =>
    run("正在联网核验 6606 密钥并拉取模型...", async () => {
      const res = await api.saveManualKey(role, manualKey[role], manualLabel[role]);
      applyDashboard(res.dashboard);
      setManualKey((p) => ({ ...p, [role]: "" }));
      notify("ok", res.message);
    });

  const handleClearKey = (role: RoleKey) =>
    run("正在清除密钥...", async () => {
      const res = await api.clearRoleKey(role);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleInstallCodex = () =>
    run("正在静默安装官方原版 Codex（请耐心等待 10-30 秒）...", async () => {
      const res = await api.installOfficialCodex(offlinePath);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleApplyLock = () =>
    run("正在同步最新模型并写入系统级防切走锁定（请同意管理员确认弹窗）...", async () => {
      const res = await api.applyLockAndActivate(offlinePath);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleSyncModels = () =>
    run("正在按对话分组密钥实时同步最新模型...", async () => {
      const res = await api.syncChatModelsNow();
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleLaunch = () =>
    run("正在同步模型并启动官方原版 Codex...", async () => {
      const res = await api.launchCodex();
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleUnlock = () => {
    if (!window.confirm("确定要解除 6606 系统级锁定吗？解除后 CC-Switch 或个人配置将可以自由切换服务商。")) {
      return;
    }
    run("正在解除系统级锁定...", async () => {
      const res = await api.unlockSystemPolicy();
      applyDashboard(res.dashboard);
      notify("warn", res.message);
    });
  };

  if (!dash || !mediaForm) {
    return (
      <div style={{ padding: 40, textAlign: "center", color: "#475569" }}>
        正在初始化 6606 Codex 专属管家...
      </div>
    );
  }

  const { config: cfg, codex, lock } = dash;
  const platformName = dash.platform === "darwin" ? "macOS" : "Windows";

  const renderRoleCard = (
    role: RoleKey,
    title: string,
    subtitle: string,
    icon: React.ReactNode,
    requiredTag: string
  ) => {
    const slot = cfg[role];
    const mode = roleTab[role];
    return (
      <div className="card" key={role}>
        <div className="row" style={{ justifyContent: "space-between", marginBottom: 6 }}>
          <div className="card-title" style={{ margin: 0 }}>
            {icon}
            <span>{title}</span>
            <span className={`badge ${slot.configured ? "ok" : requiredTag === "必填" ? "warn" : "muted"}`}>
              {slot.configured ? `已加密保存（${slot.model_count} 个模型）` : `未配置 · ${requiredTag}`}
            </span>
          </div>
          {slot.configured && (
            <button
              className="btn btn-sm btn-danger"
              disabled={!!busy}
              onClick={() => handleClearKey(role)}
            >
              清除此密钥
            </button>
          )}
        </div>
        <p className="card-sub">{subtitle}</p>

        {slot.configured && (
          <div
            style={{
              background: "#f8fafc",
              border: "1px solid #e2e8f0",
              borderRadius: 10,
              padding: "10px 12px",
              marginBottom: 12,
              fontSize: 12.5,
            }}
          >
            <div className="row" style={{ gap: 16 }}>
              <span>
                当前密钥：<span className="mono">{slot.masked_key}</span>
              </span>
              <span>
                对应分组：<strong>{slot.group_name || "未标注"}</strong>
              </span>
              {slot.updated_at && <span style={{ color: "#64748b" }}>更新于 {slot.updated_at}</span>}
            </div>
            {slot.models && slot.models.length > 0 && (
              <div className="model-chips">
                {slot.models.slice(0, 8).map((m) => (
                  <span className="chip" key={m}>
                    {m}
                  </span>
                ))}
                {slot.models.length > 8 && <span className="chip">等共 {slot.models.length} 个模型</span>}
              </div>
            )}
          </div>
        )}

        <div className="seg-tabs">
          <button
            className={`seg-tab ${mode === "auto" ? "active" : ""}`}
            onClick={() => setRoleTab((p) => ({ ...p, [role]: "auto" }))}
          >
            登录账号自动选分组建 Key
          </button>
          <button
            className={`seg-tab ${mode === "manual" ? "active" : ""}`}
            onClick={() => setRoleTab((p) => ({ ...p, [role]: "manual" }))}
          >
            手动粘贴密钥
          </button>
        </div>

        {mode === "auto" ? (
          <div>
            {groups.length === 0 ? (
              <div style={{ fontSize: 12.5, color: "#64748b", marginBottom: 8 }}>
                请先在上方登录 6606 账号，登录成功后会自动拉取你的全部可用分组并在这里供选择。
              </div>
            ) : (
              <div className="row">
                <select
                  className="select"
                  style={{ flex: 1, minWidth: 260 }}
                  value={selectedGroup[role]}
                  onChange={(e) => setSelectedGroup((p) => ({ ...p, [role]: e.target.value }))}
                >
                  {groups.map((g) => (
                    <option key={g.name} value={g.name}>
                      {g.name}
                      {g.ratio_text ? `（倍率 ${g.ratio_text}）` : ""}
                      {g.recommended_chat ? " ★ 推荐 0.4X" : ""}
                      {g.desc ? ` - ${g.desc.slice(0, 28)}` : ""}
                    </option>
                  ))}
                </select>
                <button
                  className="btn btn-primary"
                  disabled={!!busy || !selectedGroup[role]}
                  onClick={() => handleAutoBind(role)}
                >
                  <Sparkles size={15} />
                  一键获取/创建并保存
                </button>
              </div>
            )}
          </div>
        ) : (
          <div className="grid-2">
            <div className="field" style={{ marginBottom: 0 }}>
              <label>粘贴 6606 密钥（sk-...）</label>
              <input
                type="password"
                className="input"
                placeholder="sk-..."
                value={manualKey[role]}
                onChange={(e) => setManualKey((p) => ({ ...p, [role]: e.target.value }))}
              />
            </div>
            <div className="field" style={{ marginBottom: 0 }}>
              <label>分组备注名（仅方便自己区分）</label>
              <div className="row">
                <input
                  className="input"
                  style={{ flex: 1 }}
                  value={manualLabel[role]}
                  onChange={(e) => setManualLabel((p) => ({ ...p, [role]: e.target.value }))}
                />
                <button
                  className="btn btn-primary"
                  disabled={!!busy || !manualKey[role].trim()}
                  onClick={() => handleManualSave(role)}
                >
                  核验并保存
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    );
  };

  return (
    <div className="layout">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-badge">6606</div>
          <div>
            <div className="brand-title">6606 Codex 管家</div>
            <div className="brand-sub">创无界专版 · {platformName}</div>
          </div>
        </div>

        <button className={`nav-btn ${tab === "home" ? "active" : ""}`} onClick={() => setTab("home")}>
          <ShieldCheck size={17} /> 一键部署与状态
        </button>
        <button className={`nav-btn ${tab === "keys" ? "active" : ""}`} onClick={() => setTab("keys")}>
          <KeyRound size={17} /> 账号与分组密钥
        </button>
        <button className={`nav-btn ${tab === "media" ? "active" : ""}`} onClick={() => setTab("media")}>
          <ImageIcon size={17} /> 生图与生视频设置
        </button>
        <button className={`nav-btn ${tab === "settings" ? "active" : ""}`} onClick={() => setTab("settings")}>
          <Settings size={17} /> 线路与更新高级
        </button>

        <div className="sidebar-footer">
          <div>当前线路：{cfg.route === "cf" ? "CF 加速备选线" : "6606 国内主线"}</div>
          <div style={{ marginTop: 4 }}>
            锁定状态：{lock.system_locked ? "🟢 系统级已锁死" : "🟡 尚未锁定"}
          </div>
        </div>
      </aside>

      <main className="main">
        <div className="topbar">
          <div>
            <h1 className="page-title">
              {tab === "home" && "一键部署与防切走状态"}
              {tab === "keys" && "6606 账号登录与多分组密钥"}
              {tab === "media" && "Codex 内置生图与生视频设置"}
              {tab === "settings" && "6606 专属线路与模型更新设置"}
            </h1>
            <p className="page-desc">
              {tab === "home" && "保留官方原版自动更新，同时通过系统管理员规则防 CC-Switch 切走接口与密钥"}
              {tab === "keys" && "对话（0.4X）、生图、视频三组密钥分开配置，全系统加密存盘，永不写进明文配置"}
              {tab === "media" && "在 Codex 聊天框里说一句话即可画图、改图、做视频，支持每次询问模型或用默认模型"}
              {tab === "settings" && "仅允许 6606 官方两条线路；对话模型根据密钥实时拉取并自动套用官方最新能力模板"}
            </p>
          </div>
          <button className="btn btn-sm" disabled={!!busy} onClick={() => run("正在刷新状态...", refresh)}>
            <RefreshCw size={14} /> 刷新状态
          </button>
        </div>

        {busy && (
          <div className="toast warn">
            <span>⏳ {busy}</span>
          </div>
        )}

        {toast && (
          <div className={`toast ${toast.kind}`}>
            <span>{toast.text}</span>
            <button
              className="btn btn-sm"
              style={{ padding: "2px 8px" }}
              onClick={() => setToast(null)}
            >
              关闭
            </button>
          </div>
        )}

        {lock.user_config_tampered && lock.system_locked && (
          <div className="toast ok">
            <div>
              <strong>防切走保护已拦下外部修改！</strong> 检测到个人配置文件曾被 CC-Switch 或其他工具改为{" "}
              <span className="mono">{lock.user_config_provider}</span>，但系统级 6606 锁定正在生效，Codex
              依然强制只连 <span className="mono">{lock.locked_base_url}</span> 和你的加密 6606 密钥。
            </div>
            <button
              className="btn btn-sm btn-primary"
              disabled={!!busy}
              onClick={() =>
                run("正在修复个人配置中的 MCP 插件...", async () => {
                  const res = await api.repairUserMCP();
                  applyDashboard(res.dashboard);
                  notify("ok", res.message);
                })
              }
            >
              顺手修复 MCP 插件
            </button>
          </div>
        )}

        {tab === "home" && (
          <>
            <div className="grid-3">
              <div className="card" style={{ marginBottom: 0 }}>
                <div className="card-title">1. 官方原版 Codex</div>
                <div style={{ marginBottom: 8 }}>
                  <span className={`badge ${codex.installed ? "ok" : "warn"}`}>
                    {codex.installed ? `已安装 v${codex.version || "官方版"}` : "尚未安装"}
                  </span>
                  {codex.running && <span className="badge warn" style={{ marginLeft: 6 }}>运行中</span>}
                </div>
                <div style={{ fontSize: 12, color: "#64748b", marginBottom: 10 }}>
                  {codex.installed
                    ? "保留官方签名，后续 100% 跟随官方自动更新。"
                    : codex.offline_package_path
                    ? "已检测到同目录官方离线包，可直接静默首装。"
                    : "未检测到离线包，可选文件或打开官方商店安装。"}
                </div>
                <div className="row">
                  {!codex.installed && (
                    <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={handleInstallCodex}>
                      安装离线包
                    </button>
                  )}
                  {!codex.installed && (
                    <button
                      className="btn btn-sm"
                      disabled={!!busy}
                      onClick={() => run("正在打开官方安装入口...", () => api.openOfficialDownload())}
                    >
                      官方商店/下载
                    </button>
                  )}
                  {codex.running && (
                    <button
                      className="btn btn-sm btn-danger"
                      disabled={!!busy}
                      onClick={() =>
                        run("正在关闭 Codex...", async () => {
                          const res = await api.stopCodex();
                          applyDashboard(res.dashboard);
                          notify("ok", res.message);
                        })
                      }
                    >
                      关闭 Codex
                    </button>
                  )}
                </div>
              </div>

              <div className="card" style={{ marginBottom: 0 }}>
                <div className="card-title">2. 系统级防切走锁死</div>
                <div style={{ marginBottom: 8 }}>
                  <span className={`badge ${lock.system_locked ? "ok" : "warn"}`}>
                    {lock.system_locked ? "已锁死 6606 接口" : "未写入系统锁"}
                  </span>
                </div>
                <div style={{ fontSize: 12, color: "#64748b" }}>
                  {lock.system_locked ? (
                    <>
                      锁定地址：<span className="mono">{lock.locked_base_url}</span>
                      <div style={{ marginTop: 4 }}>
                        加密取 Key 组件：{lock.auth_helper_ready ? "✅ 就绪" : "⚠ 缺失"} · 生图视频 MCP：
                        {lock.mcp_registered ? "✅ 已注册" : "⚠ 未注册"}
                      </div>
                    </>
                  ) : (
                    "点击下方「一键锁定 6606 并生效」后，写入系统管理员目录，CC-Switch 将无法切走。"
                  )}
                </div>
              </div>

              <div className="card" style={{ marginBottom: 0 }}>
                <div className="card-title">3. 6606 分组密钥与模型</div>
                <div style={{ fontSize: 12.5, display: "grid", gap: 5 }}>
                  <div>
                    对话密钥：{" "}
                    <strong>{cfg.chat.configured ? `✅ ${cfg.chat.group_name}（${cfg.chat.model_count} 模型）` : "⚠ 待配置"}</strong>
                  </div>
                  <div>
                    生图密钥：{" "}
                    <strong>{cfg.image.configured ? `✅ ${cfg.image.group_name}（${cfg.image.model_count} 模型）` : "未配置（选填）"}</strong>
                  </div>
                  <div>
                    视频密钥：{" "}
                    <strong>{cfg.video.configured ? `✅ ${cfg.video.group_name}（${cfg.video.model_count} 模型）` : "未配置（选填）"}</strong>
                  </div>
                </div>
              </div>
            </div>

            <div className="card">
              <div className="card-title">
                <Lock size={17} color="#2563eb" /> 核心操作区
              </div>
              <p className="card-sub">
                首次配置完对话密钥后，点一次「一键锁定 6606 并生效」即可完成：离线包首装（如需）+ 实时拉取模型 + 系统级防切走锁定 + 自动装好生图/生视频插件。以后刷新模型不再弹管理员框。
              </p>
              <div className="row">
                <button
                  className="btn btn-primary"
                  disabled={!!busy || !cfg.chat.configured}
                  onClick={handleApplyLock}
                >
                  <ShieldCheck size={16} /> 一键锁定 6606 并生效
                </button>
                <button
                  className="btn"
                  disabled={!!busy || !cfg.chat.configured}
                  onClick={handleSyncModels}
                >
                  <RefreshCw size={15} /> 按密钥立即刷新最新模型
                </button>
                <button
                  className="btn btn-success"
                  disabled={!!busy || !codex.installed}
                  onClick={handleLaunch}
                >
                  <Play size={15} /> 启动官方 Codex
                </button>
                {!cfg.chat.configured && (
                  <button className="btn" onClick={() => setTab("keys")}>
                    <KeyRound size={15} /> 先去登录 / 填密钥 →
                  </button>
                )}
              </div>
              {cfg.last_catalog_sync_at && (
                <div style={{ marginTop: 12, fontSize: 12, color: "#64748b" }}>
                  上次模型同步：{cfg.last_catalog_sync_at} · 共 {cfg.last_catalog_model_count} 个对话模型 ·{" "}
                  {cfg.last_catalog_source}
                </div>
              )}
            </div>

            <div className="guide-box">
              <strong>小白 3 步使用说明（大白话版）：</strong>
              <ol>
                <li>
                  点左侧 <strong>「账号与分组密钥」</strong>，登录你的 6606 账号，点一下就能自动建好 <strong>0.4X 对话密钥</strong>（也可以顺手把生图、视频分组密钥一起绑好，或直接手填已有密钥）。
                </li>
                <li>
                  回到本页点 <strong>「一键锁定 6606 并生效」</strong>，弹出系统管理员确认时点允许。此后无论是否装了 CC-Switch，不手动删系统文件都切不走 6606 接口和密钥。
                </li>
                <li>
                  点 <strong>「启动官方 Codex」</strong> 开始使用！在 Codex 对话框里直接说“帮我画一张海报”或“帮我做一个 5 秒视频”，它会自动读取你的生图/视频密钥，按你的设置先问你用哪个模型或直接生成保存到电脑。
                </li>
              </ol>
            </div>
          </>
        )}

        {tab === "keys" && (
          <>
            <div className="card">
              <div className="card-title">
                <CheckCircle2 size={17} color="#2563eb" /> 6606 账号一键登录（自动拉取可用分组）
                {dash.logged_in && <span className="badge ok">已登录：{cfg.username}</span>}
              </div>
              <p className="card-sub">
                登录成功后会自动读取你账号下所有可用分组与倍率，帮你在下面一键复用或创建 0.4X 对话、生图、视频专属密钥（密码仅用于本次登录，绝不保存在本地）。
              </p>
              <div className="row">
                <input
                  className="input"
                  style={{ maxWidth: 230 }}
                  placeholder="6606 用户名或邮箱"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                />
                <input
                  type="password"
                  className="input"
                  style={{ maxWidth: 230 }}
                  placeholder="登录密码"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
                <button className="btn btn-primary" disabled={!!busy} onClick={handleLogin}>
                  登录并拉取分组
                </button>
                {dash.logged_in && (
                  <button
                    className="btn"
                    disabled={!!busy}
                    onClick={() => run("正在刷新分组列表...", loadGroupsAndAutoPick)}
                  >
                    刷新分组
                  </button>
                )}
              </div>
              {need2FA && (
                <div className="row" style={{ marginTop: 12 }}>
                  <input
                    className="input"
                    style={{ maxWidth: 220 }}
                    placeholder="输入 6 位两步验证码"
                    value={twoFACode}
                    onChange={(e) => setTwoFACode(e.target.value)}
                  />
                  <button className="btn btn-primary" disabled={!!busy} onClick={handleVerify2FA}>
                    提交验证码
                  </button>
                </div>
              )}
            </div>

            {renderRoleCard(
              "chat",
              "对话与写代码密钥（主密钥）",
              "用于 Codex 本体写代码和对话。登录账号后会自动推荐倍率 0.4（0.4X）的分组，也支持手动粘贴密钥。",
              <MessageSquareCode size={17} color="#2563eb" />,
              "必填"
            )}
            {renderRoleCard(
              "image",
              "图像生成分组密钥",
              "配置后，在 Codex 对话框里说「画一张图 / 改一下这张图」时，会自动用这把密钥拉取该分组最新生图模型并出图。",
              <ImageIcon size={17} color="#059669" />,
              "选填"
            )}
            {renderRoleCard(
              "video",
              "视频生成分组密钥",
              "配置后，在 Codex 对话框里说「生成一个视频」时，会自动用这把密钥拉取该分组最新视频模型与规范并生成下载。",
              <Film size={17} color="#d97706" />,
              "选填"
            )}
          </>
        )}

        {tab === "media" && (
          <>
            <div className="card">
              <div className="card-title">
                <ImageIcon size={17} color="#059669" /> 生图交互方式与默认参数
              </div>
              <p className="card-sub">
                决定你在 Codex 里要求出图时，它是先列出你生图分组的实时模型问你选哪个，还是直接用默认模型出图。
              </p>

              <div className="radio-group">
                <div
                  className={`radio-card ${mediaForm.image_mode === "ask" ? "selected" : ""}`}
                  onClick={() => setMediaForm({ ...mediaForm, image_mode: "ask" })}
                >
                  <div className="radio-card-title">每次出图前先问我用哪个模型（推荐）</div>
                  <div className="radio-card-desc">Codex 会先实时查一遍你生图分组最新模型，让你拍板再扣费生成</div>
                </div>
                <div
                  className={`radio-card ${mediaForm.image_mode === "default" ? "selected" : ""}`}
                  onClick={() => setMediaForm({ ...mediaForm, image_mode: "default" })}
                >
                  <div className="radio-card-title">直接使用下方默认生图模型</div>
                  <div className="radio-card-desc">你说画什么它就直接按默认模型出图，你口头指定别的模型时仍按你说的换</div>
                </div>
              </div>

              <div className="grid-3" style={{ marginBottom: 0 }}>
                <div className="field">
                  <label>默认生图模型（来自生图分组密钥实时清单）</label>
                  <select
                    className="select"
                    value={mediaForm.default_image_model}
                    onChange={(e) => setMediaForm({ ...mediaForm, default_image_model: e.target.value })}
                  >
                    <option value="">（不设默认，每次询问）</option>
                    {(cfg.image.models || []).map((m) => (
                      <option key={m} value={m}>
                        {m}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field">
                  <label>默认图片比例</label>
                  <select
                    className="select"
                    value={mediaForm.default_image_size}
                    onChange={(e) => setMediaForm({ ...mediaForm, default_image_size: e.target.value })}
                  >
                    {["1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"].map((s) => (
                      <option key={s} value={s}>
                        {s}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field">
                  <label>默认画质档位</label>
                  <select
                    className="select"
                    value={mediaForm.default_image_quality}
                    onChange={(e) => setMediaForm({ ...mediaForm, default_image_quality: e.target.value })}
                  >
                    {["512", "1K", "2K", "4K"].map((q) => (
                      <option key={q} value={q}>
                        {q}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
            </div>

            <div className="card">
              <div className="card-title">
                <Film size={17} color="#d97706" /> 视频生成交互方式与默认参数
              </div>
              <p className="card-sub">
                内置防重复扣费机制：提交视频任务绝不自动重提，轮询拿到成片并校验视频文件头后自动保存到本地。
              </p>

              <div className="radio-group">
                <div
                  className={`radio-card ${mediaForm.video_mode === "ask" ? "selected" : ""}`}
                  onClick={() => setMediaForm({ ...mediaForm, video_mode: "ask" })}
                >
                  <div className="radio-card-title">每次做视频前先问我用哪个模型（推荐）</div>
                  <div className="radio-card-desc">视频费用相对高，先列出当前视频分组可用模型和参数让你确认最稳妥</div>
                </div>
                <div
                  className={`radio-card ${mediaForm.video_mode === "default" ? "selected" : ""}`}
                  onClick={() => setMediaForm({ ...mediaForm, video_mode: "default" })}
                >
                  <div className="radio-card-title">直接使用下方默认视频模型</div>
                  <div className="radio-card-desc">直接按你定好的默认视频模型、画幅、清晰度和秒数发起生成</div>
                </div>
              </div>

              <div className="grid-2">
                <div className="field">
                  <label>默认视频模型（来自视频分组密钥实时清单）</label>
                  <select
                    className="select"
                    value={mediaForm.default_video_model}
                    onChange={(e) => setMediaForm({ ...mediaForm, default_video_model: e.target.value })}
                  >
                    <option value="">（不设默认，每次询问）</option>
                    {(cfg.video.models || []).map((m) => (
                      <option key={m} value={m}>
                        {m}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field">
                  <label>默认作品保存文件夹</label>
                  <div className="row">
                    <input
                      className="input"
                      style={{ flex: 1 }}
                      value={mediaForm.output_dir}
                      onChange={(e) => setMediaForm({ ...mediaForm, output_dir: e.target.value })}
                    />
                    <button
                      className="btn"
                      onClick={async () => {
                        const dir = await api.pickOutputDirectory();
                        if (dir) setMediaForm({ ...mediaForm, output_dir: dir });
                      }}
                    >
                      <FolderOpen size={15} /> 选择
                    </button>
                  </div>
                </div>
              </div>

              <div className="grid-3" style={{ marginBottom: 14 }}>
                <div className="field" style={{ marginBottom: 0 }}>
                  <label>默认视频画幅</label>
                  <select
                    className="select"
                    value={mediaForm.default_video_aspect}
                    onChange={(e) => setMediaForm({ ...mediaForm, default_video_aspect: e.target.value })}
                  >
                    {["16:9", "9:16", "1:1", "4:3", "3:4"].map((a) => (
                      <option key={a} value={a}>
                        {a}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field" style={{ marginBottom: 0 }}>
                  <label>默认清晰度</label>
                  <select
                    className="select"
                    value={mediaForm.default_video_resolution}
                    onChange={(e) => setMediaForm({ ...mediaForm, default_video_resolution: e.target.value })}
                  >
                    {["480p", "720p", "768p", "1080p"].map((r) => (
                      <option key={r} value={r}>
                        {r}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field" style={{ marginBottom: 0 }}>
                  <label>默认时长（秒，自动按模型规范兜底校正）</label>
                  <input
                    type="number"
                    min={4}
                    max={30}
                    className="input"
                    value={mediaForm.default_video_seconds}
                    onChange={(e) =>
                      setMediaForm({ ...mediaForm, default_video_seconds: Number(e.target.value) || 5 })
                    }
                  />
                </div>
              </div>

              <button
                className="btn btn-primary"
                disabled={!!busy}
                onClick={() =>
                  run("正在保存生图与生视频设置...", async () => {
                    const res = await api.saveMediaPreferences(mediaForm);
                    applyDashboard(res.dashboard);
                    notify("ok", res.message);
                  })
                }
              >
                保存生图与生视频偏好（立即生效）
              </button>
            </div>
          </>
        )}

        {tab === "settings" && (
          <>
            <div className="card">
              <div className="card-title">6606 专属线路选择（锁死 6606，不可改第三方站）</div>
              <p className="card-sub">平时用国内直连主线最快；如果个别地区网络波动，可切到 CF 全球加速备选线。</p>
              <div className="radio-group">
                <div
                  className={`radio-card ${cfg.route === "main" ? "selected" : ""}`}
                  onClick={() =>
                    run("正在切换线路...", async () => {
                      const res = await api.setRoute("main");
                      applyDashboard(res.dashboard);
                      notify("ok", res.message);
                    })
                  }
                >
                  <div className="radio-card-title">国内直连主线（CN2 GIA）</div>
                  <div className="radio-card-desc">https://api.6606.ai/v1</div>
                </div>
                <div
                  className={`radio-card ${cfg.route === "cf" ? "selected" : ""}`}
                  onClick={() =>
                    run("正在切换线路...", async () => {
                      const res = await api.setRoute("cf");
                      applyDashboard(res.dashboard);
                      notify("ok", res.message);
                    })
                  }
                >
                  <div className="radio-card-title">CF 全球加速备选线</div>
                  <div className="radio-card-desc">https://cf.6606.ai/v1</div>
                </div>
              </div>
            </div>

            <div className="card">
              <div className="card-title">对话模型自动同步与离线包来源</div>
              <div className="grid-2">
                <div className="field">
                  <label>默认对话模型</label>
                  <select
                    className="select"
                    value={defaultChatModel}
                    onChange={(e) => setDefaultChatModel(e.target.value)}
                  >
                    <option value="">（自动选择推荐模型）</option>
                    {(cfg.chat.models || []).map((m) => (
                      <option key={m} value={m}>
                        {m}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field">
                  <label>默认思考深度</label>
                  <select
                    className="select"
                    value={defaultReasoning}
                    onChange={(e) => setDefaultReasoning(e.target.value)}
                  >
                    <option value="low">低（最快响应）</option>
                    <option value="medium">中（日常写代码推荐）</option>
                    <option value="high">高（复杂难题深度思考）</option>
                    <option value="xhigh">超高（极限深度推理）</option>
                  </select>
                </div>
              </div>

              <div className="field">
                <label style={{ display: "flex", alignItems: "center", gap: 8, cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={autoSyncModels}
                    onChange={(e) => setAutoSyncModels(e.target.checked)}
                  />
                  每次点「启动官方 Codex」时，自动按对话分组密钥同步最新模型清单
                </label>
              </div>

              <div className="field">
                <label>6606 后台统一模型目录接口（可选预留，留空则自动按分组密钥拉取并套用官方最新模板）</label>
                <input
                  className="input"
                  placeholder="留空即可（未来 6606 后台上线开关页后可填 https://api.6606.ai/v1/codex/catalog）"
                  value={remoteCatalogURL}
                  onChange={(e) => setRemoteCatalogURL(e.target.value)}
                />
              </div>

              <div className="grid-2">
                <div className="field">
                  <label>本地官方离线安装包路径（.msix / .dmg）</label>
                  <div className="row">
                    <input
                      className="input"
                      style={{ flex: 1 }}
                      placeholder="自动检测同目录 ChatGPT-x64.msix / Codex.dmg"
                      value={offlinePath}
                      onChange={(e) => setOfflinePath(e.target.value)}
                    />
                    <button
                      className="btn"
                      onClick={async () => {
                        const p = await api.pickOfflinePackageFile();
                        if (p) setOfflinePath(p);
                      }}
                    >
                      选择文件
                    </button>
                  </div>
                </div>
                <div className="field">
                  <label>无离线包时的官方原版包 HTTPS 镜像地址（可选兜底）</label>
                  <input
                    className="input"
                    placeholder="例如 https://cdn.6606.ai/codex/ChatGPT-x64.msix"
                    value={offlineDownloadURL}
                    onChange={(e) => setOfflineDownloadURL(e.target.value)}
                  />
                </div>
              </div>

              <button
                className="btn btn-primary"
                disabled={!!busy}
                onClick={() =>
                  run("正在保存高级设置...", async () => {
                    const res = await api.saveAdvancedSettings(
                      defaultChatModel,
                      defaultReasoning,
                      autoSyncModels,
                      remoteCatalogURL,
                      offlineDownloadURL
                    );
                    applyDashboard(res.dashboard);
                    notify("ok", res.message);
                  })
                }
              >
                保存设置
              </button>
            </div>

            <div className="card" style={{ borderColor: "#fecaca" }}>
              <div className="card-title" style={{ color: "#991b1b" }}>
                <ShieldAlert size={17} /> 解除 6606 系统级锁定（测试/卸载用）
              </div>
              <p className="card-sub">
                系统锁定规则文件位于 <span className="mono">{lock.requirements_path}</span>。如需测试解锁或卸载本工具，可点此按钮由管理员安全移除 6606 锁定文件（原文件会留存备份）。
              </p>
              <button className="btn btn-danger" disabled={!!busy || !lock.system_locked} onClick={handleUnlock}>
                <Unlock size={15} /> 解除 6606 系统锁定
              </button>
            </div>
          </>
        )}
      </main>
    </div>
  );
}
