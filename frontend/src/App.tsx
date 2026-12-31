import React, { useEffect, useMemo, useState } from "react";
import {
  ArrowRight,
  BookOpen,
  Check,
  CheckCircle2,
  Copy,
  Crown,
  Download,
  ExternalLink,
  Film,
  FolderOpen,
  Globe,
  Home,
  Image as ImageIcon,
  KeyRound,
  Languages,
  LogOut,
  Mail,
  Megaphone,
  MessageSquareCode,
  Package,
  Play,
  RefreshCw,
  RotateCw,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Trash2,
  Unlock,
  UserPlus,
  Wallet,
  X,
  Zap,
} from "lucide-react";
import {
  Announcement,
  api,
  CaptchaPayload,
  CloudClientDefaults,
  CodexManifest,
  CodexUpdateCheck,
  DashboardState,
  DownloadProgress,
  GroupItem,
  InstalledCodexItem,
  MediaSettings,
  UninstallReport,
  UpdateCheckResult,
  UpdateProgress,
} from "./api";
import TourOverlay, { TourStep } from "./TourOverlay";
import TopUpModal from "./TopUpModal";
import GeetestWidget from "./GeetestWidget";

type TabKey = "home" | "guide" | "keys" | "media" | "settings";
type RoleKey = "chat" | "image" | "video";

function stripScheme(raw: string): string {
  return raw.replace(/^https?:\/\//i, "").replace(/\/+$/, "");
}

function parseVersionNums(raw?: string): number[] {
  const s = (raw || "").trim().replace(/^[vV]/, "").split("-")[0];
  if (!s) return [];
  return s.split(".").map((part) => {
    const m = part.match(/^\d+/);
    return m ? parseInt(m[0], 10) : 0;
  });
}

function compareVersionNums(a?: string, b?: string): number {
  const pa = parseVersionNums(a);
  const pb = parseVersionNums(b);
  const n = Math.max(pa.length, pb.length);
  for (let i = 0; i < n; i++) {
    const va = pa[i] ?? 0;
    const vb = pb[i] ?? 0;
    if (va > vb) return 1;
    if (va < vb) return -1;
  }
  return 0;
}

function isSpecialtyTextGroup(g: GroupItem): boolean {
  const combined = `${g.name || ""} ${g.desc || ""}`.toLowerCase();
  const kws = [
    "自研",
    "翻译",
    "translate",
    "嵌入",
    "embedding",
    "embed",
    "向量",
    "vector",
    "语音",
    "tts",
    "asr",
    "audio",
    "whisper",
    "ocr",
    "rerank",
    "重排",
    "审核",
    "moderation",
    "图片",
    "生图",
    "绘图",
    "画图",
    "图像",
    "image",
    "视频",
    "video",
    "音乐",
    "music",
    "suno",
  ];
  return kws.some((k) => combined.includes(k));
}

function findGroupByName(list: GroupItem[], target?: string): string {
  const w = (target || "").trim();
  if (!w) return "";
  const exact = list.find((g) => g.name === w);
  if (exact) return exact.name;
  const ci = list.find((g) => g.name.trim().toLowerCase() === w.toLowerCase());
  return ci ? ci.name : "";
}

export default function App() {
  const [tab, setTab] = useState<TabKey>("home");
  const [dash, setDash] = useState<DashboardState | null>(null);
  const [busy, setBusy] = useState<string>("");
  const [toast, setToast] = useState<{
    kind: "ok" | "err" | "warn";
    text: string;
    showRestart?: boolean;
  } | null>(null);
  const [copiedKey, setCopiedKey] = useState<string>("");
  const [dlProgress, setDlProgress] = useState<DownloadProgress | null>(null);
  const [logoBroken, setLogoBroken] = useState(false);

  // 悬浮交互式一步步引导状态
  const [tourOpen, setTourOpen] = useState(false);
  const [tourIndex, setTourIndex] = useState(0);
  const [autoTourChecked, setAutoTourChecked] = useState(false);

  // Codex 官方安装包与版本中心弹窗
  const [versionModalOpen, setVersionModalOpen] = useState(false);
  const [manifest, setManifest] = useState<CodexManifest | null>(null);
  const [loadingManifest, setLoadingManifest] = useState(false);

  // 彻底卸载全部版本 Codex 弹窗
  const [uninstallModalOpen, setUninstallModalOpen] = useState(false);
  const [scannedCodex, setScannedCodex] = useState<InstalledCodexItem[]>([]);
  const [scanningCodex, setScanningCodex] = useState(false);
  const [uninstallDeepClean, setUninstallDeepClean] = useState(false);
  const [uninstallReport, setUninstallReport] = useState<UninstallReport | null>(null);

  // 软件自身自动检查更新与弹窗提醒
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);
  const [updateModalOpen, setUpdateModalOpen] = useState(false);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updateProgress, setUpdateProgress] = useState<UpdateProgress | null>(null);
  const [autoCheckedOnce, setAutoCheckedOnce] = useState(false);

  // 官方 Codex 客户端版本对比与更新检测
  const [codexUpdate, setCodexUpdate] = useState<CodexUpdateCheck | null>(null);
  const [checkingCodexUpdate, setCheckingCodexUpdate] = useState(false);

  // 顶部流动醒目公告（主站单独一条，所有代理站启动器统一一条）
  const [announcement, setAnnouncement] = useState<Announcement | null>(null);
  const [noticeDismissed, setNoticeDismissed] = useState(false);

  // 配置完成或切换分组后的「是否现在重启/启动 Codex」确认弹窗
  const [restartPrompt, setRestartPrompt] = useState<{
    reason: string;
    codexRunning: boolean;
  } | null>(null);

  // Codex 启动器首次未配置 site.json 时的域名输入
  const [siteDomainInput, setSiteDomainInput] = useState("");

  // 登录、注册与分组状态（支持浏览器一键授权、系统访问令牌免 Turnstile 登录、账号密码登录、端内免费注册）
  const [loginMethod, setLoginMethod] = useState<"token" | "password" | "register">("password");
  const [loginMethodPicked, setLoginMethodPicked] = useState(false);
  const [accessUserID, setAccessUserID] = useState("");
  const [accessTokenInput, setAccessTokenInput] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [need2FA, setNeed2FA] = useState(false);
  const [twoFACode, setTwoFACode] = useState("");
  const [groups, setGroups] = useState<GroupItem[]>([]);
  const [mediaSaved, setMediaSaved] = useState(false);

  // 注册新账号、极验 4.0 人机验证与在线充值弹窗状态
  const [topUpModalOpen, setTopUpModalOpen] = useState(false);
  const [loginCaptcha, setLoginCaptcha] = useState<CaptchaPayload | null>(null);
  const [loginCaptchaReset, setLoginCaptchaReset] = useState(0);
  const [regCaptcha, setRegCaptcha] = useState<CaptchaPayload | null>(null);
  const [regCaptchaReset, setRegCaptchaReset] = useState(0);
  const [regUsername, setRegUsername] = useState("");
  const [regPassword, setRegPassword] = useState("");
  const [regPassword2, setRegPassword2] = useState("");
  const [regEmail, setRegEmail] = useState("");
  const [regCode, setRegCode] = useState("");
  const [regAffCode, setRegAffCode] = useState("");
  const [regCodeCooldown, setRegCodeCooldown] = useState(0);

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

  // 媒体设置 & 基础/管理员设置
  const [offlinePath, setOfflinePath] = useState("");
  const [mediaForm, setMediaForm] = useState<MediaSettings | null>(null);
  const [defaultChatModel, setDefaultChatModel] = useState("");
  const [defaultReasoning, setDefaultReasoning] = useState("medium");
  const [autoSyncModels, setAutoSyncModels] = useState(true);
  const [remoteCatalogURL, setRemoteCatalogURL] = useState("");
  const [offlineDownloadURL, setOfflineDownloadURL] = useState("");
  const [manifestURL, setManifestURL] = useState("");

  const notify = (kind: "ok" | "err" | "warn", text: string, showRestart = false) =>
    setToast({ kind, text, showRestart });

  const maybePromptRestart = (res: {
    need_restart_codex?: boolean;
    restart_reason?: string;
    message?: string;
    dashboard?: DashboardState;
  }) => {
    if (res.need_restart_codex && res.dashboard?.codex.installed) {
      setRestartPrompt({
        reason:
          res.restart_reason ||
          res.message ||
          "配置已写入并生效，重启 Codex 即可使用最新分组与模型。",
        codexRunning: res.dashboard.codex.running,
      });
    }
  };

  const applyGroupsAndAutoPick = (
    list: GroupItem[],
    cfgSnap?: DashboardState["config"],
    cloudDefaults?: CloudClientDefaults
  ) => {
    setGroups(list);
    const cd = cloudDefaults || dash?.cloud_defaults;
    setSelectedGroup((prev) => {
      const next = { ...prev };
      const pickBest = (
        boundName: string | undefined,
        cloudName: string | undefined,
        cur: string,
        fallback: () => string
      ) => {
        const bound = findGroupByName(list, boundName);
        if (bound) return bound;
        const cloud = findGroupByName(list, cloudName);
        if (cloud) return cloud;
        if (cur && list.some((g) => g.name === cur)) return cur;
        return fallback();
      };
      next.chat = pickBest(cfgSnap?.chat.group_name, cd?.chat_group, prev.chat, () => {
        const rec = list.find((g) => g.recommended_chat && !isSpecialtyTextGroup(g));
        if (rec) return rec.name;
        const coding = list.find(
          (g) =>
            g.billing_currency !== "media" &&
            !isSpecialtyTextGroup(g) &&
            /codex|编程|代码|code|openai|gpt|综合|通用|特惠|default|默认/i.test(`${g.name} ${g.desc}`)
        );
        if (coding) return coding.name;
        const nonSpec = list.find((g) => g.billing_currency !== "media" && !isSpecialtyTextGroup(g));
        return nonSpec ? nonSpec.name : list[0]?.name || "";
      });
      next.image = pickBest(cfgSnap?.image.group_name, cd?.image_group, prev.image, () => {
        const img = list.find((g) => {
          const low = `${g.name} ${g.desc}`.toLowerCase();
          if (low.includes("视频") || low.includes("video")) return false;
          return /图片|生图|绘图|画图|图像|image|flux|banana|midjourney/i.test(low);
        });
        return img ? img.name : "";
      });
      next.video = pickBest(cfgSnap?.video.group_name, cd?.video_group, prev.video, () => {
        const vid = list.find((g) =>
          /视频|video|sora|veo|kling|可灵|seedance|即梦|jimeng|runway/i.test(`${g.name} ${g.desc}`)
        );
        return vid ? vid.name : "";
      });
      return next;
    });
  };

  const applyDashboard = (d: DashboardState) => {
    setDash(d);
    setLogoBroken(false);
    if (d.config.username && !username) setUsername(d.config.username);
    if (d.config.user_id && !accessUserID) setAccessUserID(String(d.config.user_id));
    if (d.site.turnstile_check && !d.site.geetest_check && !loginMethodPicked) {
      setLoginMethod("token");
    }
    if (d.codex.offline_package_path && !offlinePath) setOfflinePath(d.codex.offline_package_path);
    setMediaForm({ ...d.config.media });
    setDefaultChatModel(d.config.default_chat_model || "");
    setDefaultReasoning(d.config.default_reasoning || "medium");
    setAutoSyncModels(d.config.auto_sync_models);
    if (d.is_root) {
      setRemoteCatalogURL(d.config.remote_catalog_url || "");
      setOfflineDownloadURL(d.config.offline_download_url || "");
      setManifestURL(d.config.manifest_url || "");
    }
  };

  const refresh = async () => {
    try {
      const d = await api.getDashboard();
      applyDashboard(d);
      api
        .checkCodexUpdate()
        .then((cu) => setCodexUpdate(cu))
        .catch(() => {});
      if (!autoTourChecked) {
        setAutoTourChecked(true);
        // 只要站点已就绪且用户没有点击「不再显示（永不显示）」，每次打开软件都会自动弹出悬浮引导
        if (d.site.agent_configured && !d.config.tour_never_show) {
          setTourIndex(0);
          setTourOpen(true);
        }
      }
    } catch (e: any) {
      notify("err", String(e?.message || e));
    }
  };

  useEffect(() => {
    refresh();
    // 启动后自动尝试读取系统加密保存的中转站账号与登录会话，免密自动登录并加载分组与密钥
    api
      .tryAutoLogin()
      .then((res) => {
        if (res.dashboard) {
          applyDashboard(res.dashboard);
        }
        if (res.logged_in && res.groups && res.groups.length > 0) {
          applyGroupsAndAutoPick(res.groups, res.dashboard?.config, res.dashboard?.cloud_defaults);
        }
        if (res.auto_restored && res.message) {
          notify("ok", res.message, !!res.need_restart_codex);
        }
        if (res.need_restart_codex) {
          maybePromptRestart(res);
        }
      })
      .catch(() => {});
    api
      .getAnnouncement()
      .then((ann) => setAnnouncement(ann))
      .catch(() => {});
    const offDl = api.onDownloadProgress((p) => {
      setDlProgress(p);
      if (p.status === "done") {
        refresh();
      }
    });
    const offUpd = api.onAppUpdateProgress((p) => {
      setUpdateProgress(p);
    });
    const offProfile = api.onSiteProfileUpdated((d) => {
      if (d) applyDashboard(d);
    });
    const offBrowserAuth = api.onBrowserAuthDone((res) => {
      if (res.dashboard) applyDashboard(res.dashboard);
      if (res.logged_in && res.groups && res.groups.length > 0) {
        applyGroupsAndAutoPick(res.groups, res.dashboard?.config, res.dashboard?.cloud_defaults);
      }
      if (res.message) {
        notify(res.logged_in ? "ok" : "err", res.message, !!res.need_restart_codex);
      }
      if (res.need_restart_codex) {
        maybePromptRestart(res);
      }
    });
    return () => {
      if (typeof offDl === "function") offDl();
      if (typeof offUpd === "function") offUpd();
      if (typeof offProfile === "function") offProfile();
      if (typeof offBrowserAuth === "function") offBrowserAuth();
    };
  }, []);

  // 启动后静默自动检查软件新版本（若未关闭自动检测且未跳过该版本，自动弹窗提醒）
  useEffect(() => {
    if (!dash || autoCheckedOnce) return;
    setAutoCheckedOnce(true);
    if (dash.config.auto_check_update === false) return;
    const timer = window.setTimeout(async () => {
      try {
        const res = await api.checkAppUpdate(false);
        setUpdateInfo(res);
        if (res.has_update && !res.skipped) {
          setUpdateModalOpen(true);
        }
      } catch {
        // 静默忽略启动期临时网络波动，不打扰使用
      }
    }, 1500);
    return () => window.clearTimeout(timer);
  }, [dash, autoCheckedOnce]);

  // 注册邮箱验证码 60 秒倒计时
  useEffect(() => {
    if (regCodeCooldown <= 0) return;
    const t = window.setInterval(() => {
      setRegCodeCooldown((prev) => (prev > 1 ? prev - 1 : 0));
    }, 1000);
    return () => window.clearInterval(t);
  }, [regCodeCooldown > 0]);

  const brand = dash?.site.brand_name || "6606.ai";
  const isMacOS = dash?.platform === "darwin";

  const tourSteps = useMemo<TourStep[]>(
    () => [
      {
        id: "tour-codex",
        tab: "home",
        title: "第 1 步：检查或安装官方原版 Codex",
        description: dash?.codex.installed
          ? `检测到你已安装官方原版 Codex v${dash.codex.version}！${
              codexUpdate?.has_update
                ? `云端已有新版 v${codexUpdate.latest_version}，可以直接点框内「一键更新 Codex」，或直接点下一步继续配置。`
                : "本步已自动就绪，直接点「下一步」继续登录账号！"
            }`
          : "高亮区可以直接操作！请先点框里的「立即下载安装 Codex」，等下载完成点一下「安装」，装好后直接点「下一步」。",
        tip: "支持直接点击高亮框里的所有按钮；后续官方发新版时，首页顶部会醒目提示更新。",
        completed: !!dash?.codex.installed,
      },
      {
        id: "tour-login",
        tab: "keys",
        title: `第 2 步：直接登录 ${brand} 账号（自动建好密钥）`,
        description: dash?.logged_in
          ? `已登录账号 ${dash.config.username || ""}，分组与云端推荐密钥也已自动同步好！直接点「下一步」检查确认即可。`
          : `直接在高亮框内操作：最推荐点最上面的蓝色「浏览器一键授权登录」（在真实浏览器过人机验证/两步验证后自动回传登录），登录完会自动按云端推荐建好对话/生图/视频密钥，不用再手动逐个点保存！`,
        tip: "登录成功后本步会自动亮起绿色「已完成」，然后点「下一步」。",
        completed: !!dash?.logged_in,
      },
      {
        id: "tour-chat-key",
        tab: "keys",
        title: "第 3 步：确认对话分组密钥（登录后已自动建好）",
        description: dash?.config.chat.configured
          ? `已自动同步对话分组「${dash.config.chat.group_name}」（${dash.config.chat.model_count} 个模型）！想换别的分组直接在下拉框里选一下就会自动保存生效，无需再点保存，直接点「下一步」即可。`
          : "直接操作高亮框：在下拉框里选好对话分组就会自动创建并保存密钥（也可切到「手动粘贴密钥」粘贴 sk-...）。",
        tip: "已经自动保存好就不用重复点保存，只有你想换分组时下拉选一下才会更新！",
        completed: !!dash?.config.chat.configured,
      },
      {
        id: "tour-media",
        tab: "media",
        title: "第 4 步：按需调整聊天画图习惯（点选即自动保存）",
        description:
          "直接点击高亮框内的卡片即可自动保存生效：推荐保持「每次出图前先问我用哪个模型」，不想改可以直接点「下一步」。",
        tip: "本步为选配项，默认已按云端推荐配好；任何修改都会自动保存，无需额外点保存按钮！",
        completed: mediaSaved || !!dash?.config.image.configured || !!dash?.config.video.configured,
      },
      {
        id: "tour-apply",
        tab: "home",
        title: "第 5 步：直接点「一键应用配置并启用」",
        description: dash?.setup_ready
          ? "专线配置和生图/生视频技能包均已就绪！直接点「下一步」去启动 Codex 吧。"
          : "直接点击高亮框里的蓝色「一键应用配置并启用」按钮：程序会自动同步最新模型、写入配置并装好生图/生视频技能包（首次会弹一次系统确认，点「是」即可）。",
        tip: "点击按钮即可直接执行，等顶部变绿成功提示后再点「下一步」。",
        completed: !!dash?.setup_ready,
      },
      {
        id: "tour-launch-shortcuts",
        tab: "home",
        title: "第 6 步：直接点「启动 / 重启 Codex」，大功告成！",
        description: isMacOS
          ? "现在直接点高亮框里的「启动 Codex」或「重启 Codex」就能立刻开用了！平时关闭管家窗口会默认隐藏在后台（点 Dock 图标可随时唤回）。"
          : "现在直接点高亮框里的「启动 Codex」或「重启 Codex」就能立刻开用了！平时点右上角关闭会收起到桌面右下角系统托盘待命。",
        completed: !!dash?.codex.running,
      },
    ],
    [
      brand,
      isMacOS,
      dash?.codex.installed,
      dash?.codex.version,
      dash?.codex.running,
      dash?.logged_in,
      dash?.config.username,
      dash?.config.chat.configured,
      dash?.config.chat.group_name,
      dash?.config.chat.model_count,
      dash?.config.image.configured,
      dash?.config.video.configured,
      dash?.setup_ready,
      dash?.site.turnstile_check,
      dash?.site.browser_auth_ready,
      codexUpdate?.has_update,
      codexUpdate?.latest_version,
      mediaSaved,
    ]
  );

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

  const openVersionCenter = async () => {
    setVersionModalOpen(true);
    setLoadingManifest(true);
    try {
      const m = await api.fetchCodexVersions();
      setManifest(m);
      api
        .checkCodexUpdate()
        .then((cu) => setCodexUpdate(cu))
        .catch(() => {});
    } catch (e: any) {
      notify("err", String(e?.message || e));
    } finally {
      setLoadingManifest(false);
    }
  };

  const openUninstallModal = async () => {
    setUninstallModalOpen(true);
    setUninstallReport(null);
    setScanningCodex(true);
    try {
      const list = await api.scanInstalledCodex();
      setScannedCodex(list || []);
    } catch (e: any) {
      notify("err", String(e?.message || e));
    } finally {
      setScanningCodex(false);
    }
  };

  const handleUninstallCodex = () =>
    run("正在彻底卸载电脑上的全部 Codex 版本与残留缓存...", async () => {
      const res = await api.uninstallCodex(uninstallDeepClean);
      setUninstallReport(res.report);
      setScannedCodex(res.report?.remaining || []);
      applyDashboard(res.dashboard);
      notify(res.success ? "ok" : "warn", res.message);
    });

  const handleInstallMediaSkill = () =>
    run("正在将生图/生视频技能包安装到 Codex 技能目录...", async () => {
      const res = await api.installMediaSkillNow();
      applyDashboard(res.dashboard);
      notify("ok", res.message, true);
      maybePromptRestart(res);
    });

  const handleManualCheckUpdate = async () => {
    setCheckingUpdate(true);
    setUpdateProgress(null);
    try {
      const res = await api.checkAppUpdate(true);
      setUpdateInfo(res);
      if (res.error) {
        notify("warn", res.error);
      } else if (res.has_update) {
        setUpdateModalOpen(true);
      } else {
        notify("ok", `当前桌面软件已是最新版本 v${res.current_version}，无需更新！`);
      }
    } catch (e: any) {
      notify("err", String(e?.message || e));
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleCheckCodexUpdate = async () => {
    setCheckingCodexUpdate(true);
    try {
      const res = await api.checkCodexUpdate();
      setCodexUpdate(res);
      if (!res.installed) {
        notify("warn", "尚未检测到官方 Codex，请点「打开版本中心」下载最新版。");
        openVersionCenter();
      } else if (res.has_update) {
        notify(
          "ok",
          `检测到官方 Codex 新版本 v${res.latest_version}（本机当前 v${res.installed_version}），点击首页蓝色横幅即可一键更新！`
        );
      } else if (res.up_to_date) {
        notify("ok", `当前官方 Codex 已是最新版（v${res.installed_version}），无需更新！`);
      } else {
        notify("ok", `本机已安装官方 Codex v${res.installed_version}。`);
      }
    } catch (e: any) {
      notify("err", String(e?.message || e));
    } finally {
      setCheckingCodexUpdate(false);
    }
  };

  const handleDownloadLatestCodex = () => {
    if (codexUpdate?.latest_url && codexUpdate?.latest_filename) {
      handleDownloadVersion(codexUpdate.latest_url, codexUpdate.latest_filename);
    } else {
      openVersionCenter();
    }
  };

  const handleDownloadAndInstallUpdate = () =>
    run("正在下载新版本并准备自动重启更新...", async () => {
      setUpdateProgress({
        status: "downloading",
        percent: 0,
        downloaded_mb: 0,
        total_mb: 0,
        speed_mb: 0,
        message: "正在连接 R2 加速节点下载新版本...",
      });
      try {
        const res = await api.downloadAndInstallAppUpdate();
        notify("ok", res.message);
      } catch (e) {
        setUpdateProgress(null);
        throw e;
      }
    });

  const handleSkipUpdate = () => {
    if (!updateInfo) return;
    run("正在记录跳过该版本...", async () => {
      const res = await api.skipAppUpdateVersion(updateInfo.latest_version);
      applyDashboard(res.dashboard);
      setUpdateModalOpen(false);
      notify("ok", res.message);
    });
  };

  const copyText = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      notify("ok", `已复制到剪贴板：${text}`);
      setTimeout(() => setCopiedKey(""), 2000);
    } catch {
      notify("warn", `请手动复制地址：${text}`);
    }
  };

  const loadGroupsAndAutoPick = async (
    cfgSnap?: DashboardState["config"],
    cloudDefaults?: CloudClientDefaults
  ) => {
    const list = await api.fetchGroups6606();
    applyGroupsAndAutoPick(list, cfgSnap || dash?.config, cloudDefaults || dash?.cloud_defaults);
  };

  const finishPostLoginAutoSync = async (
    user: { username: string; role: number; is_agent?: boolean },
    prefixMsg: string
  ) => {
    setBusy("登录成功，正在按云端默认配置自动同步并创建分组密钥...");
    const prov = await api.autoProvisionMissingKeys();
    applyDashboard(prov.dashboard);
    applyGroupsAndAutoPick(prov.groups || [], prov.dashboard.config, prov.dashboard.cloud_defaults);
    const adminTag =
      user.role >= 100 || (prov.dashboard.site.edition === "agent" && user.is_agent)
        ? "（已识别管理员权限，已解锁高级管理面板）"
        : "";
    const rememberTag =
      prov.dashboard.config.remember_login !== false ? " 已系统加密记住登录态，下次打开自动登录。" : "";
    notify("ok", `${prefixMsg}欢迎 ${user.username}！${prov.message}${adminTag}${rememberTag}`, !!prov.need_restart_codex);
    if (prov.need_restart_codex) {
      maybePromptRestart(prov);
    }
  };

  const handleSaveSiteDomain = () =>
    run("正在写入 site.json 并自动拉取站点配置...", async () => {
      const res = await api.configureAgentDomain(siteDomainInput);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleLogin = () =>
    run("正在登录账号...", async () => {
      const needGeetest = !!(dash?.site.geetest_check && dash?.site.geetest_captcha_id);
      if (needGeetest && !loginCaptcha) {
        throw new Error("请先点击下方的「极验安全验证」框完成滑块/点击验证，再点登录");
      }
      try {
        const res = await api.login6606WithCaptcha(username, password, loginCaptcha || {});
        if (needGeetest) {
          setLoginCaptcha(null);
          setLoginCaptchaReset((v) => v + 1);
        }
        if (res.need_2fa) {
          setNeed2FA(true);
          notify("warn", "账号已开启两步验证，请输入 6 位动态验证码完成登录。");
          return;
        }
        setNeed2FA(false);
        setPassword("");
        await finishPostLoginAutoSync(res.user, "登录成功！");
      } catch (e: any) {
        if (needGeetest) {
          setLoginCaptcha(null);
          setLoginCaptchaReset((v) => v + 1);
        }
        const msg = String(e?.message || e);
        if (/极验|geetest/i.test(msg)) {
          throw new Error(
            `${msg}（已为你自动重置验证框，请重新点一下下方极验安全验证后再点登录）`
          );
        }
        if (/turnstile/i.test(msg)) {
          setLoginMethod("token");
          setLoginMethodPicked(true);
          throw new Error(
            "该站点开启了 Cloudflare Turnstile 验证（受浏览器域名限制无法在桌面端直接展示）。已为你切到「系统访问令牌」免验证登录（也可点上方「浏览器一键授权」），一次保存永久自动登录！"
          );
        }
        throw e;
      }
    });

  const handleStartBrowserAuth = () =>
    run("正在打开系统浏览器进行安全授权...", async () => {
      const res = await api.startBrowserAuth();
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleLoginWithAccessToken = () =>
    run("正在验证系统访问令牌并同步云端默认密钥...", async () => {
      const uid = parseInt(accessUserID.trim(), 10);
      if (!uid || uid <= 0) {
        throw new Error("请填写正确的数字「用户 ID」（在网页个人设置里可以看到，例如 12）");
      }
      if (!accessTokenInput.trim()) {
        throw new Error("请粘贴「系统访问令牌 (Access Token)」");
      }
      const res = await api.loginWithAccessToken(uid, accessTokenInput.trim());
      setAccessTokenInput("");
      await finishPostLoginAutoSync(res.user, "令牌登录成功！");
    });

  const handleVerify2FA = () =>
    run("正在完成两步验证并自动同步密钥...", async () => {
      const res = await api.verify2FA6606(twoFACode);
      setNeed2FA(false);
      setTwoFACode("");
      setPassword("");
      await finishPostLoginAutoSync(res.user, "两步验证通过！");
    });

  const handleToggleRememberLogin = (enabled: boolean) =>
    run(enabled ? "正在开启自动记住登录..." : "正在关闭并清除保存的登录凭据...", async () => {
      const res = await api.setRememberLogin(enabled);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleLogout = () =>
    run("正在退出账号...", async () => {
      const res = await api.logout6606();
      setGroups([]);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleRefreshBalance = () =>
    run("正在查询账户最新余额...", async () => {
      const res = await api.refreshAccountBalance();
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleSendRegisterCode = () =>
    run("正在发送注册邮箱验证码...", async () => {
      if (!regEmail.trim() || !regEmail.includes("@")) {
        throw new Error("请先填写正确的邮箱地址");
      }
      const needGeetest = !!(dash?.site.geetest_check && dash?.site.geetest_captcha_id);
      if (needGeetest && !regCaptcha) {
        throw new Error("请先点击下方「极验安全验证」框完成验证，再点击发送邮箱验证码");
      }
      try {
        const res = await api.sendRegisterEmailCodeWithCaptcha(regEmail.trim(), regCaptcha || {});
        applyDashboard(res.dashboard);
        setRegCodeCooldown(60);
        notify("ok", res.message);
      } finally {
        if (needGeetest) {
          setRegCaptcha(null);
          setRegCaptchaReset((v) => v + 1);
        }
      }
    });

  const handleRegisterAccount = () =>
    run("正在注册新账号...", async () => {
      const u = regUsername.trim();
      if (u.length < 3 || u.length > 20) {
        throw new Error("用户名长度需在 3～20 位之间（建议字母和数字）");
      }
      if (regPassword.length < 8 || regPassword.length > 20) {
        throw new Error("登录密码长度需在 8～20 位之间");
      }
      if (regPassword !== regPassword2) {
        throw new Error("两次输入的登录密码不一致，请核对");
      }
      const needGeetest = !!(dash?.site.geetest_check && dash?.site.geetest_captcha_id);
      if (needGeetest && !regCaptcha) {
        throw new Error("请先点击下方「极验安全验证」框完成验证，再点击立即注册");
      }
      try {
        const res = await api.registerAccountWithCaptcha(
          u,
          regPassword,
          regEmail.trim(),
          regCode.trim(),
          regAffCode.trim(),
          regCaptcha || {}
        );
        applyDashboard(res.dashboard);
        if (res.groups && res.groups.length > 0) {
          applyGroupsAndAutoPick(res.groups, res.dashboard.config, res.dashboard.cloud_defaults);
        }
        if (res.need_manual_login) {
          setUsername(u);
          setPassword(regPassword);
          setLoginCaptcha(null);
          setLoginCaptchaReset((v) => v + 1);
        }
        setRegPassword("");
        setRegPassword2("");
        setRegCode("");
        setLoginMethod("password");
        notify("ok", res.message, !!res.need_restart_codex);
        if (res.need_restart_codex) {
          maybePromptRestart(res);
        }
      } finally {
        if (needGeetest) {
          setRegCaptcha(null);
          setRegCaptchaReset((v) => v + 1);
        }
      }
    });

  const handleToggleForceChineseUI = (enabled: boolean) =>
    run(
      enabled ? "正在将 Codex 界面切换为简体中文..." : "正在恢复 Codex 默认界面语言...",
      async () => {
        const res = await api.setForceChineseUI(enabled);
        applyDashboard(res.dashboard);
        notify("ok", res.message, !!res.need_restart_codex);
        maybePromptRestart(res);
      }
    );

  const handleAutoBind = (role: RoleKey, overrideGroup?: string) =>
    run("正在自动同步分组密钥与最新模型...", async () => {
      const groupName = (overrideGroup ?? selectedGroup[role]).trim();
      if (!groupName) {
        throw new Error("请先登录账号并选择对应分组");
      }
      const res = await api.autoBindGroupKey(role, groupName);
      applyDashboard(res.dashboard);
      setSelectedGroup((p) => ({ ...p, [role]: groupName }));
      notify("ok", res.message, !!res.need_restart_codex);
      maybePromptRestart(res);
    });

  const autoSaveMedia = (nextMedia: MediaSettings) => {
    setMediaForm(nextMedia);
    run("正在自动保存生图/视频偏好...", async () => {
      const res = await api.saveMediaPreferences(nextMedia);
      applyDashboard(res.dashboard);
      setMediaSaved(true);
      notify("ok", "生图与生视频偏好已自动保存，并同步好内置技能包（重启 Codex 后生效）。", !!res.need_restart_codex);
    });
  };

  const autoSaveBasic = (nextModel: string, nextReasoning: string, nextAutoSync: boolean) => {
    setDefaultChatModel(nextModel);
    setDefaultReasoning(nextReasoning);
    setAutoSyncModels(nextAutoSync);
    run("正在自动保存基础设置...", async () => {
      const res = await api.saveBasicSettings(nextModel, nextReasoning, nextAutoSync);
      applyDashboard(res.dashboard);
      notify("ok", "默认模型与自动同步设置已自动保存。", !!res.need_restart_codex);
    });
  };

  const handleManualSave = (role: RoleKey) =>
    run("正在联网核验密钥并同步模型...", async () => {
      const res = await api.saveManualKey(role, manualKey[role], manualLabel[role]);
      applyDashboard(res.dashboard);
      setManualKey((p) => ({ ...p, [role]: "" }));
      notify("ok", res.message, !!res.need_restart_codex);
      maybePromptRestart(res);
    });

  const handleClearKey = (role: RoleKey) =>
    run("正在清除密钥...", async () => {
      const res = await api.clearRoleKey(role);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleDownloadVersion = (url: string, filename: string) =>
    run("正在准备下载并打开官方 Codex 安装包...", async () => {
      setVersionModalOpen(false);
      const res = await api.downloadCodexVersion(url, filename);
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleOfficialInstantInstall = () =>
    run("正在通过官方渠道安装/更新最新 Codex...", async () => {
      setVersionModalOpen(false);
      const res = await api.installCodexViaOfficialSource();
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleApplyConfig = () =>
    run("正在同步最新模型并启用配置（如弹出系统权限确认请点允许）...", async () => {
      const res = await api.applyLockAndActivate(offlinePath);
      applyDashboard(res.dashboard);
      notify("ok", res.message, true);
      maybePromptRestart(res);
    });

  const handleSyncModels = () =>
    run("正在按对话密钥实时同步最新模型...", async () => {
      const res = await api.syncChatModelsNow();
      applyDashboard(res.dashboard);
      notify("ok", res.message, true);
      maybePromptRestart(res);
    });

  const handleLaunch = () =>
    run("正在同步模型并为您启动 Codex...", async () => {
      const res = await api.launchCodex();
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleRestartCodex = () =>
    run("正在彻底关闭并重新启动 Codex...", async () => {
      const res = await api.restartCodex();
      applyDashboard(res.dashboard);
      notify("ok", res.message);
    });

  const handleCloseTour = () => {
    // 仅关闭本次引导弹窗，不设为「不再显示」，下次打开软件依然会自动弹出
    setTourOpen(false);
  };

  const handleNeverShowTour = async () => {
    setTourOpen(false);
    try {
      const res = await api.setTourNeverShow(true);
      applyDashboard(res.dashboard);
      notify("ok", res.message || "已设为不再自动显示引导弹窗，随时可从左侧「小白新手指南」重新打开。");
    } catch {}
  };

  const handleFinishTour = () => {
    setTourOpen(false);
    setTab("home");
    notify("ok", "本次新手引导已走完！只要没点「不再显示」，下次打开仍会自动提示；不想再弹可随时点「不再显示」。");
  };

  const handleStartTour = () => {
    setTourIndex(0);
    setTab("home");
    setTourOpen(true);
  };

  const handleToggleGuideBanner = (dismissed: boolean) =>
    run("正在更新新手指南提示...", async () => {
      const res = await api.setGuideDismissed(dismissed);
      applyDashboard(res.dashboard);
      if (dismissed) {
        notify("ok", "已关闭首页新手提示，随时可以从左侧菜单「小白新手指南」再查看。");
      }
    });

  const handleUnlock = () => {
    if (!window.confirm("【管理员操作确认】确定要解除系统级锁定吗？解除后 CC-Switch 或个人配置将可自由切换服务商。")) {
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
        正在初始化 Codex 启动器...
      </div>
    );
  }

  const { site, config: cfg, codex, lock, is_root: isAdmin, setup_ready: setupReady } = dash;
  const isLauncherEdition = site.edition === "agent";
  const platformName = dash.platform === "darwin" ? "macOS" : "Windows";
  const adminBadgeLabel = isLauncherEdition ? "站长管理员" : "Root 管理员";
  const appTitle = isLauncherEdition ? `${brand} · Codex 启动器` : "6606.ai Codex 管家";
  const minimizeOnClose = cfg.minimize_on_close !== false;
  const autoCheckUpdate = cfg.auto_check_update !== false;
  const forceChineseUI = cfg.force_chinese_ui !== false;
  const rememberLogin = cfg.remember_login !== false;

  // Codex 启动器版若尚未配置 site.json 域名，展示极简的一行域名配置页（零“代理商”字眼）
  if (isLauncherEdition && !site.agent_configured) {
    return (
      <div style={{ maxWidth: 640, margin: "64px auto", padding: "0 20px" }}>
        <div className="card">
          <div className="card-title" style={{ fontSize: 19, marginBottom: 8 }}>
            <Globe size={22} color="#2563eb" /> Codex 启动器 · 首次站点配置
          </div>
          <p className="card-sub" style={{ fontSize: 13.5 }}>
            只需填写中转站域名，启动器会自动同步站点名称、Logo、专属线路和文档地址，无需手动写其他配置。
          </p>

          {site.agent_init_error && (
            <div className="toast warn" style={{ marginBottom: 14 }}>
              <span>{site.agent_init_error}</span>
            </div>
          )}

          {toast && (
            <div className={`toast ${toast.kind}`} style={{ marginBottom: 14 }}>
              <span>{toast.text}</span>
            </div>
          )}

          <div className="field">
            <label>中转站域名（例如 https://ai.example.com 或 ai.example.com）</label>
            <input
              className="input"
              placeholder="https://你的中转站域名.com"
              value={siteDomainInput}
              onChange={(e) => setSiteDomainInput(e.target.value)}
            />
          </div>

          <div className="row" style={{ marginBottom: 16 }}>
            <button
              className="btn btn-primary"
              disabled={!!busy || !siteDomainInput.trim()}
              onClick={handleSaveSiteDomain}
            >
              <Sparkles size={15} /> 保存到 site.json 并自动加载
            </button>
            <button
              className="btn"
              disabled={!!busy}
              onClick={() =>
                run("正在重新读取 site.json...", async () => {
                  const res = await api.reloadAgentSite();
                  applyDashboard(res.dashboard);
                })
              }
            >
              <RefreshCw size={14} /> 已手动改好，重新读取
            </button>
          </div>

          <div className="guide-banner" style={{ marginBottom: 0 }}>
            <strong>打包分发说明（{platformName}）：</strong>
            <div style={{ fontSize: 12.5, marginTop: 6 }}>
              1. 填好上面的域名后，同目录会自动生成 <span className="mono">{site.agent_config_path || "site.json"}</span>（只需一行 <span className="mono">{`{"domain": "https://你的域名"}`}</span>）。
              <br />
              {isMacOS
                ? "2. Mac 分发建议：右键 CodexLauncher.app →「显示包内容」→ 把改好的 site.json 放进 Contents/Resources/ 后再压缩发给客户，客户拖进「应用程序」也不会丢品牌配置（也可直接把 .app 和 site.json 放同一文件夹打包）。"
                : "2. 把本启动器和 site.json 放在同一文件夹压缩发给用户，用户打开后直接就是您的专属品牌界面！"}
            </div>
          </div>
        </div>
      </div>
    );
  }

  const activeRouteObj =
    site.routes.find((r) => r.id === cfg.route) ||
    site.routes[0] || { id: "primary", name: "专属主线", url: site.site_url, description: "" };

  const step1Done = codex.installed;
  const step2Done = cfg.chat.configured;
  const step3Done = cfg.image.configured || cfg.video.configured;
  const step4Done = setupReady;

  const jumpToKeyRole = (role?: RoleKey) => {
    setTab("keys");
    if (!role) return;
    window.setTimeout(() => {
      const el = document.querySelector(`[data-role="${role}"]`) as HTMLElement | null;
      if (el) {
        el.scrollIntoView({ behavior: "smooth", block: "center" });
      }
    }, 80);
  };

  const renderRoleCard = (
    role: RoleKey,
    title: string,
    subtitle: string,
    icon: React.ReactNode,
    requiredTag: string,
    tourId?: string
  ) => {
    const slot = cfg[role];
    const mode = roleTab[role];
    const cloudGroupForRole =
      role === "chat"
        ? dash.cloud_defaults?.chat_group
        : role === "image"
        ? dash.cloud_defaults?.image_group
        : dash.cloud_defaults?.video_group;
    const isSyncedCurrent =
      slot.configured && !!selectedGroup[role] && selectedGroup[role] === slot.group_name;
    return (
      <div className="card" key={role} data-tour={tourId} data-role={role}>
        <div className="row" style={{ justifyContent: "space-between", marginBottom: 6 }}>
          <div className="card-title" style={{ margin: 0 }}>
            {icon}
            <span>{title}</span>
            <span className={`badge ${slot.configured ? "ok" : requiredTag === "必填" ? "warn" : "muted"}`}>
              {slot.configured ? `已自动同步（${slot.model_count} 个模型）` : `未配置 · ${requiredTag}`}
            </span>
            {cloudGroupForRole && slot.group_name === cloudGroupForRole && (
              <span className="badge info">☁ 云端默认</span>
            )}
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
            登录后自动创建 / 下拉改分组即生效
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
                在上方登录你的 {brand} 账号后，会自动按云端推荐建好并保存此分组密钥；无需手动一步步点保存。
              </div>
            ) : (
              <div className="row">
                <select
                  className="select"
                  style={{ flex: 1, minWidth: 260 }}
                  disabled={!!busy}
                  value={selectedGroup[role]}
                  onChange={(e) => {
                    const nextGroup = e.target.value;
                    setSelectedGroup((p) => ({ ...p, [role]: nextGroup }));
                    if (nextGroup && (!slot.configured || nextGroup !== slot.group_name)) {
                      handleAutoBind(role, nextGroup);
                    }
                  }}
                >
                  {!selectedGroup[role] && <option value="">（暂未绑定，选择任意分组即自动创建并保存）</option>}
                  {groups.map((g) => {
                    const isCloudDef =
                      !!cloudGroupForRole &&
                      g.name.trim().toLowerCase() === cloudGroupForRole.trim().toLowerCase();
                    return (
                      <option key={g.name} value={g.name}>
                        {g.name}
                        {g.ratio_text ? `（倍率 ${g.ratio_text}）` : ""}
                        {isCloudDef ? " ☁ 云端推荐" : g.recommended_chat && role === "chat" ? " ★ 推荐 0.4X" : ""}
                        {g.desc ? ` - ${g.desc.slice(0, 28)}` : ""}
                      </option>
                    );
                  })}
                </select>
                {isSyncedCurrent ? (
                  <button
                    className="btn btn-sm"
                    disabled={!!busy || !selectedGroup[role]}
                    title="已自动保存生效；仅在站点刚上线新模型时点此刷新模型列表"
                    onClick={() => handleAutoBind(role, selectedGroup[role])}
                  >
                    <RefreshCw size={14} /> 刷新模型
                  </button>
                ) : (
                  <button
                    className="btn btn-primary"
                    disabled={!!busy || !selectedGroup[role]}
                    onClick={() => handleAutoBind(role, selectedGroup[role])}
                  >
                    <Sparkles size={15} /> 同步此分组密钥
                  </button>
                )}
              </div>
            )}
            <div style={{ fontSize: 12, color: isSyncedCurrent ? "#047857" : "#0369a1", marginTop: 8 }}>
              {isSyncedCurrent
                ? "✅ 当前分组密钥已自动保存生效，无需再点保存！只有当你在上方下拉框更换成其他分组时，才会自动重新建密并同步该分组的新模型。"
                : "💡 在上方下拉框直接选中想用的分组，松手即自动创建/复用密钥并保存（无需额外点保存）。"}
            </div>
          </div>
        ) : (
          <div className="grid-2">
            <div className="field" style={{ marginBottom: 0 }}>
              <label>粘贴 {brand} 密钥（sk-...）</label>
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
          <div className="brand-badge" style={{ overflow: "hidden" }}>
            {site.logo_url && !logoBroken ? (
              <img
                src={site.logo_url}
                alt={brand}
                style={{ width: "100%", height: "100%", objectFit: "cover" }}
                onError={() => setLogoBroken(true)}
              />
            ) : (
              site.short_badge
            )}
          </div>
          <div style={{ minWidth: 0 }}>
            <div className="brand-title" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
              {isLauncherEdition ? `${brand}` : "6606.ai Codex 管家"}
            </div>
            <div className="brand-sub">
              {isLauncherEdition ? `Codex 启动器 · ${platformName}` : platformName}
            </div>
            {isAdmin && (
              <div className="root-pill">
                <Crown size={11} /> {adminBadgeLabel}
              </div>
            )}
          </div>
        </div>

        <button className={`nav-btn ${tab === "home" ? "active" : ""}`} onClick={() => setTab("home")}>
          <Home size={17} /> 一键配置与启动
        </button>
        <button className={`nav-btn ${tab === "guide" ? "active" : ""}`} onClick={() => setTab("guide")}>
          <BookOpen size={17} /> 小白新手指南
        </button>
        <button className={`nav-btn ${tab === "keys" ? "active" : ""}`} onClick={() => setTab("keys")}>
          <KeyRound size={17} /> 账号与分组密钥
        </button>
        <button className={`nav-btn ${tab === "media" ? "active" : ""}`} onClick={() => setTab("media")}>
          <ImageIcon size={17} /> 生图与生视频设置
        </button>
        <button className={`nav-btn ${tab === "settings" ? "active" : ""}`} onClick={() => setTab("settings")}>
          <Settings size={17} /> {isAdmin ? "线路与管理员高级" : "线路与模型设置"}
        </button>

        {/* 左侧栏常驻：账户余额与快捷充值 / 注册入口 */}
        {dash.logged_in && dash.balance ? (
          <div className="sidebar-balance-box">
            <div className="sidebar-balance-top">
              <span style={{ fontSize: 11, color: "#93c5fd", fontWeight: 600 }}>账户可用余额</span>
              <span style={{ fontSize: 10.5, color: "#cbd5e1", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap", maxWidth: 96 }}>
                {dash.balance.username}
              </span>
            </div>
            <div className="sidebar-balance-amt">{dash.balance.balance_text}</div>
            <div className="sidebar-balance-actions">
              <button
                className="sidebar-topup-btn"
                type="button"
                onClick={() => setTopUpModalOpen(true)}
              >
                <Wallet size={12} /> 在线充值
              </button>
              <button
                className="sidebar-refresh-btn"
                type="button"
                title="立即刷新余额"
                disabled={!!busy}
                onClick={handleRefreshBalance}
              >
                <RefreshCw size={12} />
              </button>
            </div>
          </div>
        ) : (
          <div className="sidebar-balance-box" style={{ background: "rgba(255,255,255,0.05)", borderColor: "rgba(148,163,184,0.22)" }}>
            <div style={{ fontSize: 11.5, color: "#cbd5e1", marginBottom: 6 }}>
              登录即可查余额、在线充值并自动配密钥
            </div>
            <button
              className="sidebar-topup-btn"
              type="button"
              onClick={() => {
                setTab("keys");
                setLoginMethod("register");
                setLoginMethodPicked(true);
              }}
            >
              <UserPlus size={12} /> 注册 / 登录账号
            </button>
          </div>
        )}

        {/* 左侧菜单常驻：中转站网址与线路快捷入口 */}
        <div className="sidebar-shortcuts">
          <div className="shortcut-heading">{brand} 中转站快捷入口</div>

          {site.site_url && (
            <button
              className="shortcut-item"
              title={`打开 ${site.site_url} 注册、充值或查看余额`}
              onClick={() => api.openExternalURL(site.site_url)}
            >
              <span className="shortcut-left">
                <Globe size={13} color="#38bdf8" /> {stripScheme(site.site_url)} 官网
              </span>
              <ExternalLink size={12} color="#94a3b8" />
            </button>
          )}

          {site.docs_url && (
            <button
              className="shortcut-item"
              title={`打开 ${site.docs_url}`}
              onClick={() => api.openExternalURL(site.docs_url)}
            >
              <span className="shortcut-left">
                <BookOpen size={13} color="#38bdf8" /> 使用文档
              </span>
              <ExternalLink size={12} color="#94a3b8" />
            </button>
          )}

          {site.routes.map((r, idx) => (
            <button
              key={r.id}
              className="shortcut-item"
              title={`点击复制 ${r.url}`}
              onClick={() => copyText(r.id, r.url)}
            >
              <span className="shortcut-left">
                <Zap size={13} color={idx === 0 ? "#fbbf24" : "#fb923c"} /> {stripScheme(r.url)}
              </span>
              <span className="shortcut-tag">
                {copiedKey === r.id ? <Check size={12} /> : <Copy size={12} />}
              </span>
            </button>
          ))}
        </div>

        <div className="sidebar-footer">
          <div style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
            当前线路：{activeRouteObj.name}
          </div>
          <div
            style={{
              marginTop: 3,
              cursor: !setupReady ? "pointer" : "default",
              textDecoration: !setupReady ? "underline" : "none",
              textUnderlineOffset: 3,
            }}
            title={!setupReady ? "点击立即前往配置" : undefined}
            onClick={() => {
              if (!cfg.chat.configured) {
                jumpToKeyRole("chat");
              } else if (!setupReady) {
                setTab("home");
              }
            }}
          >
            接入状态：{setupReady ? "🟢 已就绪" : "🟡 待配置（点我去配）"}
          </div>
          <div style={{ marginTop: 3, display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <span>当前版本：v{dash.app_version || "1.0.4"}</span>
            {updateInfo?.has_update && (
              <button
                style={{
                  border: "none",
                  background: "rgba(37,99,235,0.28)",
                  color: "#93c5fd",
                  borderRadius: 999,
                  padding: "1px 7px",
                  fontSize: 10.5,
                  fontWeight: 700,
                  cursor: "pointer",
                }}
                onClick={() => setUpdateModalOpen(true)}
              >
                有新版 v{updateInfo.latest_version}
              </button>
            )}
          </div>
        </div>
      </aside>

      <main className="main">
        {/* 顶部流动醒目公告（主站与代理站分开下发；鼠标悬停暂停滚动） */}
        {announcement?.enabled && announcement.text && !noticeDismissed && (
          <div className={`notice-bar level-${announcement.level || "promo"}`} title="鼠标悬停可暂停滚动阅读">
            <span className="notice-badge">
              <span className="notice-dot" />
              <Megaphone size={12} />
              {announcement.badge || "系统公告"}
            </span>
            <div className="notice-marquee-viewport">
              <div className="notice-marquee-track">
                <span className="notice-marquee-item">{announcement.text}</span>
                <span className="notice-marquee-item" aria-hidden="true">
                  {announcement.text}
                </span>
              </div>
            </div>
            {announcement.link_url && (
              <button className="notice-link" onClick={() => api.openNoticeLink()}>
                {announcement.link_text || "查看详情"} <ExternalLink size={11} />
              </button>
            )}
            {announcement.closable && (
              <button
                className="notice-close"
                title="本次隐藏公告"
                onClick={() => setNoticeDismissed(true)}
              >
                <X size={14} />
              </button>
            )}
          </div>
        )}

        <div className="topbar">
          <div>
            <h1 className="page-title">
              {tab === "home" && `欢迎使用 ${appTitle}`}
              {tab === "guide" && "小白新手指南（图文步骤 + 悬浮手把手引导）"}
              {tab === "keys" && `${brand} 账号登录与多分组密钥`}
              {tab === "media" && "Codex 内置生图与生视频设置"}
              {tab === "settings" && (isAdmin ? "线路、启动与管理员设置" : `${brand} 线路与基础设置`)}
            </h1>
            <p className="page-desc">
              {tab === "home" && "自动下载安装官方原版 Codex、一键同步最新模型，支持在对话框直接画图与做视频"}
              {tab === "guide" && "点击「开启漂浮一步步引导」会直接在屏幕上高亮圈出每个按钮带你走一遍"}
              {tab === "keys" && "对话、生图、视频三组密钥分开配置，全系统加密保存"}
              {tab === "media" && "在 Codex 聊天框说一句话就能出图、改图、做视频，支持每次询问模型或用默认模型"}
              {tab === "settings" && "切换线路、调整默认模型与思考深度，以及设置开机自启和关闭最小化"}
            </p>
          </div>
          <div className="row">
            {dash.logged_in && dash.balance ? (
              <button
                className="topbar-balance-pill"
                type="button"
                title="点击打开余额查询与在线充值窗口"
                onClick={() => setTopUpModalOpen(true)}
              >
                <Wallet size={14} /> 余额 {dash.balance.balance_text} · 充值
              </button>
            ) : (
              <button
                className="btn btn-sm"
                type="button"
                onClick={() => {
                  setTab("keys");
                  setLoginMethod("register");
                  setLoginMethodPicked(true);
                }}
              >
                <UserPlus size={14} color="#2563eb" /> 免费注册 / 登录
              </button>
            )}
            {updateInfo?.has_update && (
              <button className="btn btn-sm btn-primary" onClick={() => setUpdateModalOpen(true)}>
                <Download size={14} /> 发现新版 v{updateInfo.latest_version}
              </button>
            )}
            <button className="btn btn-sm" onClick={handleStartTour}>
              <Sparkles size={14} color="#2563eb" /> 一步步引导
            </button>
            <button
              className="btn btn-sm"
              disabled={!!busy}
              onClick={() =>
                run("正在刷新状态与云端默认配置...", async () => {
                  const res = await api.reloadAgentSite();
                  applyDashboard(res.dashboard);
                  api
                    .checkCodexUpdate()
                    .then((cu) => setCodexUpdate(cu))
                    .catch(() => {});
                  api
                    .getAnnouncement()
                    .then((ann) => setAnnouncement(ann))
                    .catch(() => {});
                })
              }
            >
              <RefreshCw size={14} /> 刷新状态
            </button>
          </div>
        </div>

        {site.agent_init_error && (
          <div className="toast warn">
            <span>{site.agent_init_error}</span>
          </div>
        )}

        {/* 实时离线包下载进度提示条 */}
        {dlProgress && (dlProgress.status === "downloading" || dlProgress.status === "launching") && (
          <div className="download-box">
            <div className="row" style={{ justifyContent: "space-between" }}>
              <strong style={{ color: "#1d4ed8", fontSize: 14 }}>
                <Download size={15} style={{ verticalAlign: "-2px", marginRight: 6 }} />
                {dlProgress.status === "launching"
                  ? "下载完成！正在为您自动打开官方 Codex 安装窗口..."
                  : dlProgress.message || "下载 Codex 中....."}
              </strong>
              <span style={{ fontSize: 12.5, color: "#1e40af", fontWeight: 600 }}>
                {dlProgress.percent > 0 ? `${dlProgress.percent.toFixed(1)}%` : "连接中..."}
                {dlProgress.total_mb > 0
                  ? `（${dlProgress.downloaded_mb.toFixed(1)} MB / ${dlProgress.total_mb.toFixed(1)} MB`
                  : dlProgress.downloaded_mb > 0
                  ? `（已下载 ${dlProgress.downloaded_mb.toFixed(1)} MB`
                  : ""}
                {dlProgress.speed_mb > 0 ? ` · ${dlProgress.speed_mb.toFixed(1)} MB/s）` : dlProgress.downloaded_mb > 0 ? "）" : ""}
              </span>
            </div>
            <div className="progress-track">
              <div className="progress-fill" style={{ width: `${Math.max(4, dlProgress.percent)}%` }} />
            </div>
            <div style={{ fontSize: 12, color: "#475569" }}>
              保存位置：<span className="mono">{dlProgress.file_path}</span>（下载完成后会自动帮您打开安装程序，接下来只需点「安装」即可）
            </div>
          </div>
        )}

        {/* 实时桌面软件自身更新进度条（无论从首页横幅还是弹窗点更新，均直观显示进度与网速） */}
        {updateProgress &&
          (updateProgress.status === "downloading" ||
            updateProgress.status === "verifying" ||
            updateProgress.status === "applying") && (
            <div className="download-box">
              <div className="row" style={{ justifyContent: "space-between", gap: 10 }}>
                <strong style={{ color: "#1d4ed8", fontSize: 14 }}>
                  <Download size={15} style={{ verticalAlign: "-2px", marginRight: 6 }} />
                  {updateProgress.status === "applying"
                    ? "校验通过！正在原地替换程序并自动重启..."
                    : updateProgress.status === "verifying"
                    ? "下载完成！正在校验安装包完整性..."
                    : updateProgress.message || "正在下载桌面软件新版本..."}
                </strong>
                <span style={{ fontSize: 12.5, color: "#1e40af", fontWeight: 700, flexShrink: 0 }}>
                  {updateProgress.status === "verifying" || updateProgress.status === "applying"
                    ? "100%"
                    : updateProgress.percent > 0
                    ? `${updateProgress.percent.toFixed(1)}%`
                    : "连接中..."}
                  {updateProgress.total_mb > 0
                    ? `（${updateProgress.downloaded_mb.toFixed(1)} MB / ${updateProgress.total_mb.toFixed(1)} MB`
                    : updateProgress.downloaded_mb > 0
                    ? `（已下载 ${updateProgress.downloaded_mb.toFixed(1)} MB`
                    : ""}
                  {updateProgress.speed_mb > 0
                    ? ` · ${updateProgress.speed_mb.toFixed(1)} MB/s）`
                    : updateProgress.downloaded_mb > 0
                    ? "）"
                    : ""}
                </span>
              </div>
              <div className="progress-track">
                <div
                  className="progress-fill"
                  style={{
                    width: `${
                      updateProgress.status === "verifying" || updateProgress.status === "applying"
                        ? 100
                        : Math.max(4, updateProgress.percent)
                    }%`,
                  }}
                />
              </div>
              <div style={{ fontSize: 12, color: "#475569" }}>
                {updateInfo?.latest_version
                  ? `正在升级到 v${updateInfo.latest_version}（下载完成后自动校验并无缝重启，你的所有加密密钥与配置完整保留）`
                  : "下载完成后将自动校验并无缝重启，请稍候片刻..."}
              </div>
            </div>
          )}

        {busy && !dlProgress && !(updateProgress && updateProgress.status !== "error" && updateProgress.status !== "done") && (
          <div className="toast warn">
            <span>⏳ {busy}</span>
          </div>
        )}

        {toast && (
          <div className={`toast ${toast.kind}`}>
            <span>{toast.text}</span>
            <div className="row" style={{ gap: 6, flexShrink: 0 }}>
              {toast.showRestart && codex.installed && (
                <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={handleRestartCodex}>
                  <RotateCw size={13} /> 立即重启 Codex
                </button>
              )}
              <button
                className="btn btn-sm"
                style={{ padding: "2px 8px" }}
                onClick={() => setToast(null)}
              >
                关闭
              </button>
            </div>
          </div>
        )}

        {/* 仅管理员登录时才展示防切走告警条 */}
        {isAdmin && lock.user_config_tampered && lock.system_locked && (
          <div className="toast ok">
            <div>
              <strong>【{adminBadgeLabel}】系统级防切走已生效！</strong> 检测到个人配置曾被 CC-Switch 等工具改为{" "}
              <span className="mono">{lock.user_config_provider}</span>，但系统策略仍强制锁死在{" "}
              <span className="mono">{lock.locked_base_url}</span>。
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
              修复个人 MCP 配置
            </button>
          </div>
        )}

        {/* ==================== 首页：一键配置与启动 ==================== */}
        {tab === "home" && (
          <>
            {/* 醒目双版本更新提示横幅：桌面软件更新 + 官方 Codex 更新 */}
            {updateInfo?.has_update && (
              <div className="home-update-banner">
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 800, fontSize: 14.5, display: "flex", alignItems: "center", gap: 6 }}>
                    <Sparkles size={16} /> 发现桌面软件新版本 v{updateInfo.latest_version}（当前 v{dash.app_version}）
                  </div>
                  <div style={{ fontSize: 12.5, marginTop: 3 }}>
                    支持 R2 加速原地自动替换升级，你的所有加密密钥与站点配置全部完整保留！
                  </div>
                </div>
                <div className="row" style={{ flexShrink: 0, gap: 8 }}>
                  <button className="btn btn-sm" onClick={() => setUpdateModalOpen(true)}>
                    查看详情
                  </button>
                  <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={handleDownloadAndInstallUpdate}>
                    <Download size={13} />{" "}
                    {updateProgress && updateProgress.status === "downloading"
                      ? `下载中 ${updateProgress.percent > 0 ? `${updateProgress.percent.toFixed(0)}%` : "..."}`
                      : updateProgress && (updateProgress.status === "verifying" || updateProgress.status === "applying")
                      ? "正在安装重启..."
                      : "立即一键更新"}
                  </button>
                </div>
              </div>
            )}

            {codexUpdate?.has_update && (
              <div className="home-update-banner codex">
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 800, fontSize: 14.5, display: "flex", alignItems: "center", gap: 6 }}>
                    <Package size={16} /> 官方原版 Codex 有新版本可升级：v{codexUpdate.installed_version || "未安装"} → v{codexUpdate.latest_version}
                  </div>
                  <div style={{ fontSize: 12.5, marginTop: 3 }}>
                    已从微软商店 / OpenAI 官方同步好最新原版离线包（{codexUpdate.latest_size_mb > 0 ? `${codexUpdate.latest_size_mb.toFixed(0)} MB · ` : ""}优先 R2 极速直连），下完自动弹出安装！
                  </div>
                </div>
                <div className="row" style={{ flexShrink: 0, gap: 8 }}>
                  <button className="btn btn-sm" disabled={!!busy} onClick={openVersionCenter}>
                    版本中心
                  </button>
                  <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={handleDownloadLatestCodex}>
                    <Download size={13} /> 立即下载更新 Codex
                  </button>
                </div>
              </div>
            )}

            {/* 核心快捷操作置顶展示：一进软件即可一眼看到并一键启用、装技能包、启动/重启 Codex */}
            <div className="card quick-actions-hero">
              <div className="row" style={{ justifyContent: "space-between", alignItems: "center", marginBottom: 6 }}>
                <div className="card-title" style={{ margin: 0 }}>
                  <Sparkles size={18} color="#2563eb" /> 快捷配置与启动
                  <span className={`badge ${setupReady ? "ok" : "warn"}`}>
                    {setupReady ? "已就绪" : !cfg.chat.configured ? "待登录配密钥" : "待一键启用"}
                  </span>
                </div>
                {cfg.last_catalog_sync_at && (
                  <span style={{ fontSize: 12, color: "#475569" }}>
                    上次模型同步：{cfg.last_catalog_sync_at}（{cfg.last_catalog_model_count} 个模型）
                  </span>
                )}
              </div>
              <p className="card-sub" style={{ marginBottom: 12 }}>
                「一键应用配置并启用」会自动同步最新模型、写入配置并把生图/生视频技能包一并装进 Codex；改完分组或设置后直接点「重启 Codex」立即生效。
              </p>
              <div className="row" style={{ gap: 10 }}>
                {!cfg.chat.configured && (
                  <button className="btn btn-primary" onClick={() => setTab("keys")}>
                    <KeyRound size={16} /> 去登录自动建密钥 →
                  </button>
                )}
                <button
                  className={`btn ${cfg.chat.configured ? "btn-primary" : ""}`}
                  data-tour="tour-apply"
                  disabled={!!busy || !cfg.chat.configured || !codex.installed}
                  onClick={handleApplyConfig}
                >
                  <ShieldCheck size={16} /> 一键应用配置并启用
                </button>
                <button
                  className="btn btn-skill"
                  disabled={!!busy}
                  onClick={handleInstallMediaSkill}
                >
                  <Sparkles size={16} />
                  {lock.skill_installed && lock.mcp_registered ? "更新生图/视频技能包 ✓" : "安装生图/视频技能包"}
                </button>
                <button
                  className="btn"
                  disabled={!!busy || !cfg.chat.configured}
                  onClick={handleSyncModels}
                >
                  <RefreshCw size={15} /> 同步最新模型
                </button>
                <div className="row" style={{ gap: 8 }} data-tour="tour-launch-shortcuts">
                  <button
                    className="btn btn-success"
                    disabled={!!busy || !codex.installed}
                    onClick={handleLaunch}
                  >
                    <Play size={15} /> 启动 Codex
                  </button>
                  <button
                    className="btn"
                    disabled={!!busy || !codex.installed}
                    onClick={handleRestartCodex}
                  >
                    <RotateCw size={15} /> 重启 Codex
                  </button>
                </div>
              </div>
            </div>

            <div className="grid-3">
              {/* 卡片 1：首页展示清爽状态 + 直达安装/升级入口（方便第一步悬浮引导直接点） */}
              <div className="card" style={{ marginBottom: 0 }} data-tour="tour-codex">
                <div className="card-title">1. 官方原版 Codex</div>
                <div style={{ marginBottom: 8, display: "flex", flexWrap: "wrap", gap: 6 }}>
                  <span className={`badge ${codex.installed ? "ok" : "warn"}`}>
                    {codex.installed ? `已安装 v${codex.version || "官方版"}` : "尚未安装"}
                  </span>
                  {codex.installed && codexUpdate?.up_to_date && (
                    <span className="badge info">已是最新</span>
                  )}
                  {codex.installed && codexUpdate?.has_update && (
                    <span className="badge warn">可升级 v{codexUpdate.latest_version}</span>
                  )}
                  {codex.running && <span className="badge warn">运行中</span>}
                  {(codex.other_versions_count || 0) > 0 && (
                    <span
                      className="badge warn"
                      style={{ cursor: "pointer" }}
                      title="点击查看或一键清理冲突版本"
                      onClick={openUninstallModal}
                    >
                      检测到 {codex.other_versions_count} 个其他版本/运行库 →
                    </span>
                  )}
                </div>
                <div style={{ fontSize: 12, color: "#64748b", marginBottom: !codex.installed || codexUpdate?.has_update ? 10 : 0 }}>
                  {!codex.installed
                    ? "尚未安装官方原版 Codex，点击下方按钮立即高速下载安装。"
                    : codexUpdate?.has_update
                    ? `云端已同步官方最新原版 v${codexUpdate.latest_version}，点下方按钮即可快速下载覆盖升级。`
                    : "已就绪！后续自动跟随官方更新。如需换版本、关闭或卸载 Codex，可去左侧「线路与模型设置」。"}
                </div>
                {!codex.installed && (
                  <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={openVersionCenter}>
                    <Download size={13} /> 立即下载安装 Codex
                  </button>
                )}
                {codex.installed && codexUpdate?.has_update && (
                  <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={handleDownloadLatestCodex}>
                    <Download size={13} /> 一键更新到 v{codexUpdate.latest_version}
                  </button>
                )}
              </div>

              <div
                className={`card ${isAdmin ? "card-root" : ""} ${!setupReady ? "card-clickable" : ""}`}
                style={{ marginBottom: 0, display: "flex", flexDirection: "column", justifyContent: "space-between" }}
                title={!setupReady ? "点击直接跳转或执行对应配置" : undefined}
                onClick={() => {
                  if (setupReady || busy) return;
                  if (!cfg.chat.configured) {
                    jumpToKeyRole("chat");
                  } else if (!codex.installed) {
                    openVersionCenter();
                  } else {
                    handleApplyConfig();
                  }
                }}
              >
                <div>
                  <div className="card-title">
                    {isAdmin ? (
                      <>
                        <Crown size={15} color="#d97706" /> 2. {adminBadgeLabel}锁定诊断
                      </>
                    ) : (
                      `2. ${brand} 专线接入状态`
                    )}
                  </div>
                  <div style={{ marginBottom: 8 }}>
                    <span className={`badge ${setupReady ? "ok" : "warn"}`}>
                      {setupReady ? "已就绪，可以直接使用" : !cfg.chat.configured ? "待配置对话密钥" : "待应用配置"}
                    </span>
                  </div>
                  {isAdmin ? (
                    <div style={{ fontSize: 12, color: "#78350f" }}>
                      <div>
                        系统锁状态：{lock.system_locked ? "✅ 已写入 requirements.toml" : "⚠ 未写入系统锁"}
                      </div>
                      {lock.locked_base_url && (
                        <div style={{ marginTop: 3 }}>
                          锁死地址：<span className="mono">{lock.locked_base_url}</span>
                        </div>
                      )}
                      <div style={{ marginTop: 3 }}>
                        加密取 Key：{lock.auth_helper_ready ? "✅" : "⚠"} · 媒体 MCP：{lock.mcp_registered ? "✅" : "⚠"}
                      </div>
                    </div>
                  ) : (
                    <div style={{ fontSize: 12, color: "#64748b" }}>
                      {setupReady
                        ? `${brand} 专线与内置生图/生视频功能均已就绪，点上方「启动 / 重启 Codex」即可开始使用。`
                        : !cfg.chat.configured
                        ? "还没有配置对话密钥，点此前往登录账号，登录完会自动按云端推荐建好密钥。"
                        : !codex.installed
                        ? "请先安装官方原版 Codex 客户端，点此即可直接打开版本中心下载。"
                        : "对话密钥已就绪！点此或上方「一键应用配置并启用」即可立即完成全部对接。"}
                    </div>
                  )}
                </div>
                {!setupReady && (
                  <div style={{ marginTop: 10 }}>
                    <span className="slot-jump-link" style={{ fontSize: 12.5 }}>
                      {!cfg.chat.configured
                        ? "点此前往配置对话密钥"
                        : !codex.installed
                        ? "点此去下载安装 Codex"
                        : "点此立即应用配置并启用"}
                      <ArrowRight size={13} />
                    </span>
                  </div>
                )}
              </div>

              <div className="card" style={{ marginBottom: 0 }}>
                <div className="card-title">3. 分组密钥与可用模型</div>
                <div style={{ display: "grid", gap: 6 }}>
                  <button
                    type="button"
                    className={`slot-jump-row ${!cfg.chat.configured ? "needs-action" : ""}`}
                    title={cfg.chat.configured ? `对话写代码：${cfg.chat.group_name}（${cfg.chat.model_count} 个模型）` : "前往配置对话密钥"}
                    onClick={() => jumpToKeyRole("chat")}
                  >
                    <span>
                      对话：{" "}
                      <strong>
                        {cfg.chat.configured ? `✅ ${cfg.chat.group_name}（${cfg.chat.model_count}）` : "⚠ 待配置"}
                      </strong>
                    </span>
                    <span className="slot-jump-link">
                      {cfg.chat.configured ? "换分组" : "去配置"} <ArrowRight size={12} />
                    </span>
                  </button>
                  <button
                    type="button"
                    className="slot-jump-row"
                    title={cfg.image.configured ? `图像生成：${cfg.image.group_name}（${cfg.image.model_count} 个模型）` : "前往配置生图密钥"}
                    onClick={() => jumpToKeyRole("image")}
                  >
                    <span>
                      生图：{" "}
                      <strong>
                        {cfg.image.configured ? `✅ ${cfg.image.group_name}（${cfg.image.model_count}）` : "未配置"}
                      </strong>
                    </span>
                    <span className="slot-jump-link">
                      {cfg.image.configured ? "换分组" : "去配置"} <ArrowRight size={12} />
                    </span>
                  </button>
                  <button
                    type="button"
                    className="slot-jump-row"
                    title={cfg.video.configured ? `视频生成：${cfg.video.group_name}（${cfg.video.model_count} 个模型）` : "前往配置视频密钥"}
                    onClick={() => jumpToKeyRole("video")}
                  >
                    <span>
                      视频：{" "}
                      <strong>
                        {cfg.video.configured ? `✅ ${cfg.video.group_name}（${cfg.video.model_count}）` : "未配置"}
                      </strong>
                    </span>
                    <span className="slot-jump-link">
                      {cfg.video.configured ? "换分组" : "去配置"} <ArrowRight size={12} />
                    </span>
                  </button>
                </div>
              </div>
            </div>

            {/* 首页常驻双版本状态条：一眼看清桌面端 & Codex 是否都是最新 */}
            <div className="home-version-strip">
              <div className="row" style={{ gap: 14, flexWrap: "wrap" }}>
                <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <strong style={{ color: "#0f172a" }}>当前桌面软件：</strong>
                  <span className="mono">v{dash.app_version}</span>
                  {updateInfo?.has_update ? (
                    <span
                      className="badge warn"
                      style={{ cursor: "pointer" }}
                      onClick={() => setUpdateModalOpen(true)}
                    >
                      发现新版 v{updateInfo.latest_version}
                    </span>
                  ) : updateInfo ? (
                    <span className="badge ok">已是最新版</span>
                  ) : (
                    <span className="badge muted">待检查</span>
                  )}
                </span>
                <span style={{ color: "#cbd5e1" }}>|</span>
                <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <strong style={{ color: "#0f172a" }}>官方 Codex：</strong>
                  <span className="mono">{codex.installed ? `v${codex.version}` : "未安装"}</span>
                  {codexUpdate?.has_update ? (
                    <span
                      className="badge warn"
                      style={{ cursor: "pointer" }}
                      onClick={openVersionCenter}
                    >
                      可升级 v{codexUpdate.latest_version}
                    </span>
                  ) : codexUpdate?.up_to_date ? (
                    <span className="badge ok">已是最新版</span>
                  ) : !codex.installed ? (
                    <span className="badge warn">待安装</span>
                  ) : null}
                </span>
              </div>
              <div className="row" style={{ gap: 8 }}>
                <button
                  className={`btn btn-sm ${updateInfo?.has_update ? "btn-check-urgent" : "btn-check-app"}`}
                  disabled={!!busy || checkingUpdate}
                  onClick={updateInfo?.has_update ? () => setUpdateModalOpen(true) : handleManualCheckUpdate}
                >
                  <RefreshCw size={13} />{" "}
                  {checkingUpdate
                    ? "正在检查软件更新..."
                    : updateInfo?.has_update
                    ? `升级软件 v${updateInfo.latest_version}`
                    : "检查软件更新"}
                </button>
                <button
                  className={`btn btn-sm ${codexUpdate?.has_update ? "btn-check-urgent" : "btn-check-codex"}`}
                  disabled={!!busy || checkingCodexUpdate}
                  onClick={codexUpdate?.has_update ? openVersionCenter : handleCheckCodexUpdate}
                >
                  <Package size={13} />{" "}
                  {checkingCodexUpdate
                    ? "正在检测 Codex..."
                    : codexUpdate?.has_update
                    ? `更新 Codex v${codexUpdate.latest_version}`
                    : "检查 Codex 更新"}
                </button>
              </div>
            </div>

            {!cfg.guide_dismissed && (
              <div className="guide-banner">
                <div className="row" style={{ justifyContent: "space-between", alignItems: "flex-start" }}>
                  <div>
                    <div style={{ fontWeight: 700, fontSize: 14, marginBottom: 4 }}>
                      👋 第一次用？点右边「开启悬浮一步步引导」手把手带你走一遍！
                    </div>
                    <div style={{ fontSize: 12.5, color: "#1e40af" }}>
                      ① 安装 Codex → ② 登录 {brand} 自动按云端推荐建好密钥 → ③ 点上方「一键应用配置并启用」→ ④ 点「启动 Codex」直接开用！
                    </div>
                  </div>
                  <div className="row" style={{ flexShrink: 0 }}>
                    <button className="btn btn-sm btn-primary" onClick={handleStartTour}>
                      <Sparkles size={13} /> 开启悬浮一步步引导
                    </button>
                    <button
                      className="btn btn-sm"
                      title="关闭后不再在首页显示，随时可从左侧菜单打开新手指南"
                      onClick={() => handleToggleGuideBanner(true)}
                    >
                      <X size={14} /> 关闭提示
                    </button>
                  </div>
                </div>
              </div>
            )}
          </>
        )}

        {/* ==================== 小白新手指南 ==================== */}
        {tab === "guide" && (
          <>
            <div className="card" style={{ background: "#eff6ff", borderColor: "#bfdbfe" }}>
              <div className="row" style={{ justifyContent: "space-between" }}>
                <div>
                  <div className="card-title" style={{ color: "#1e3a8a", marginBottom: 4 }}>
                    <BookOpen size={17} /> 跟着下面 5 步走，或直接开启“漂浮一步步引导”！
                  </div>
                  <div style={{ fontSize: 12.5, color: "#1e40af" }}>
                    悬浮引导会自动高亮每个按钮并帮你切页面，点「下一步」一路跟着走就能全部配好。
                  </div>
                </div>
                <div className="row">
                  <button className="btn btn-sm btn-primary" onClick={handleStartTour}>
                    <Sparkles size={14} /> 开启漂浮一步步引导
                  </button>
                  <button
                    className="btn btn-sm"
                    disabled={!!busy}
                    onClick={() =>
                      run("正在切换每次启动自动弹窗设置...", async () => {
                        const res = await api.setTourNeverShow(!cfg.tour_never_show);
                        applyDashboard(res.dashboard);
                        notify("ok", res.message);
                      })
                    }
                  >
                    {cfg.tour_never_show ? "恢复每次打开自动弹窗" : "关闭每次打开自动弹窗"}
                  </button>
                  <button
                    className="btn btn-sm"
                    onClick={() => handleToggleGuideBanner(!cfg.guide_dismissed)}
                  >
                    {cfg.guide_dismissed ? "重新在首页显示提示条" : "关闭首页引导提示条"}
                  </button>
                </div>
              </div>
            </div>

            <div className={`step-card ${step1Done ? "done" : ""}`}>
              <div className="step-num">{step1Done ? <Check size={18} /> : "1"}</div>
              <div className="step-body">
                <div className="step-title">
                  第一步：下载并安装官方原版 Codex 客户端
                  <span className={`badge ${step1Done ? "ok" : "warn"}`}>
                    {step1Done ? `已完成（v${codex.version || "官方版"}）` : "待完成"}
                  </span>
                </div>
                <p className="step-desc">
                  {isMacOS
                    ? "支持从定时自动同步的官方版本库直接下载最新 macOS .dmg 安装包并自动挂载弹出，把里面的 ChatGPT.app（新版 Codex 已更名为 ChatGPT 图标，或旧版 Codex.app）拖进「应用程序」即可。"
                    : "支持从定时自动同步的官方版本库按版本下载到当前目录并自动弹出安装窗口，也支持通过微软商店 / 官方直链安装。"}
                </p>
                <ol className="step-detail-list">
                  <li>点击下方 <strong>「打开安装包与版本中心」</strong>，选择最新版（或你想装的指定版本）点下载。</li>
                  <li>
                    {isMacOS
                      ? "顶部会出现「下载 Codex 中.....」实时进度条，下载完自动挂载打开 .dmg 窗口，把里面的 ChatGPT（或旧版 Codex）图标拖进右侧「应用程序」文件夹即可。"
                      : "顶部会出现「下载 Codex 中.....」实时进度条，下载完自动为您打开官方安装窗口，您点一下「安装」即可。"}
                  </li>
                  <li>装完回到本软件点右上角 <strong>「刷新状态」</strong>，变绿后进入第二步！</li>
                </ol>
                <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={openVersionCenter}>
                  <Package size={14} /> 打开安装包与版本中心
                </button>
              </div>
            </div>

            <div className={`step-card ${step2Done ? "done" : ""}`}>
              <div className="step-num">{step2Done ? <Check size={18} /> : "2"}</div>
              <div className="step-body">
                <div className="step-title">
                  第二步：登录 {brand} 账号，一键创建对话密钥（必填）
                  <span className={`badge ${step2Done ? "ok" : "warn"}`}>
                    {step2Done ? `已完成（${cfg.chat.group_name}）` : "待完成"}
                  </span>
                </div>
                <p className="step-desc">让 Codex 连上 {brand} 专属高速专线，免去手动翻网页复制密钥的麻烦。</p>
                <ol className="step-detail-list">
                  <li>如果还没有 {brand} 账号，先点左侧菜单底部的 <strong>「官网」</strong> 注册并充值余额。</li>
                  <li>进入左侧 <strong>「账号与分组密钥」</strong>，登录你的 {brand} 账号。</li>
                  <li>在第一张卡片选中推荐的 <strong>0.4X 分组</strong>，点 <strong>「一键获取/创建并保存」</strong>（或切到「手动粘贴密钥」填入 <span className="mono">sk-...</span>）。</li>
                </ol>
                <button className="btn btn-sm btn-primary" onClick={() => setTab("keys")}>
                  马上去配置对话密钥 <ArrowRight size={14} />
                </button>
              </div>
            </div>

            <div className={`step-card ${step3Done ? "done" : ""}`}>
              <div className="step-num">{step3Done ? <Check size={18} /> : "3"}</div>
              <div className="step-body">
                <div className="step-title">
                  第三步：按需绑定「生图」和「视频」分组密钥（选填，推荐！）
                  <span className={`badge ${step3Done ? "ok" : "muted"}`}>
                    {step3Done ? "已配置多媒体密钥" : "选填"}
                  </span>
                </div>
                <p className="step-desc">配好后在 Codex 对话框里打字就能直接出图、改图、做视频，并自动下载保存到电脑。</p>
                <ol className="step-detail-list">
                  <li>在 <strong>「账号与分组密钥」</strong> 下方给「图像生成」和「视频生成」分别选好分组并一键保存。</li>
                  <li>去 <strong>「生图与生视频设置」</strong> 选择「每次先问我用哪个模型」或「直接用默认模型」，并选好保存目录。</li>
                </ol>
                <div className="row">
                  <button className="btn btn-sm" onClick={() => setTab("keys")}>
                    去绑生图/视频密钥
                  </button>
                  <button className="btn btn-sm" onClick={() => setTab("media")}>
                    去设生图/视频偏好 <ArrowRight size={14} />
                  </button>
                </div>
              </div>
            </div>

            <div className={`step-card ${step4Done ? "done" : ""}`}>
              <div className="step-num">{step4Done ? <Check size={18} /> : "4"}</div>
              <div className="step-body">
                <div className="step-title">
                  第四步：回到首页，点「一键应用配置并启用」
                  <span className={`badge ${step4Done ? "ok" : "warn"}`}>
                    {step4Done ? "已完成" : "待完成"}
                  </span>
                </div>
                <p className="step-desc">自动按密钥拉取最新模型并启用内置生图/生视频插件。</p>
                <ol className="step-detail-list">
                  <li>如 Codex 正在运行，先点首页红色 <strong>「关闭 Codex」</strong>（已优化为正常退场，不再自动重启）。</li>
                  <li>点蓝色 <strong>「一键应用配置并启用」</strong>，遇到系统权限确认弹窗点「是 / 允许」。</li>
                </ol>
                <button className="btn btn-sm btn-primary" onClick={() => setTab("home")}>
                  回到首页一键启用 <ArrowRight size={14} />
                </button>
              </div>
            </div>

            <div className="step-card">
              <div className="step-num">5</div>
              <div className="step-body">
                <div className="step-title">第五步：点「启动 / 重启 Codex」，开用！</div>
                <p className="step-desc">改完配置或同步新模型后随时点「重启 Codex」即可立即生效。</p>
                <div className="row">
                  <button className="btn btn-sm btn-success" disabled={!!busy || !codex.installed} onClick={handleLaunch}>
                    <Play size={14} /> 启动 Codex
                  </button>
                  <button className="btn btn-sm" disabled={!!busy || !codex.installed} onClick={handleRestartCodex}>
                    <RotateCw size={14} /> 重启 Codex
                  </button>
                </div>
              </div>
            </div>
          </>
        )}

        {/* ==================== 账号与分组密钥 ==================== */}
        {tab === "keys" && (
          <>
            {/* 已登录时展示实时余额与快捷充值卡 */}
            {dash.logged_in && dash.balance && (
              <div className="account-balance-card">
                <div>
                  <div style={{ fontSize: 12.5, color: "#475569", display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                    <Wallet size={15} color="#2563eb" />
                    <span>
                      <strong>{dash.balance.username}</strong> 的 {brand} 实时余额
                    </span>
                    {dash.balance.group && <span className="badge info">分组：{dash.balance.group}</span>}
                  </div>
                  <div className="balance-big-num" style={{ marginTop: 4 }}>
                    {dash.balance.balance_text}
                  </div>
                  <div style={{ fontSize: 12, color: "#475569", marginTop: 3 }}>
                    累计已用：<strong>{dash.balance.used_text}</strong> · 累计请求：
                    <strong>{dash.balance.request_count}</strong> 次
                    {dash.balance.updated_at ? ` · 刷新于 ${dash.balance.updated_at}` : ""}
                  </div>
                </div>
                <div className="row" style={{ gap: 8 }}>
                  <button className="btn btn-sm" disabled={!!busy} onClick={handleRefreshBalance}>
                    <RefreshCw size={13} /> 刷新余额
                  </button>
                  <button
                    className="btn btn-primary"
                    disabled={!!busy}
                    onClick={() => setTopUpModalOpen(true)}
                  >
                    <Wallet size={15} /> 在线充值 / 兑换码
                  </button>
                  {site.site_url && (
                    <button
                      className="btn btn-sm"
                      onClick={() => api.openExternalURL(`${site.site_url.replace(/\/+$/, "")}/wallet`)}
                    >
                      <ExternalLink size={13} /> 网页钱包明细
                    </button>
                  )}
                </div>
              </div>
            )}

            <div className="card" data-tour="tour-login">
              <div className="row" style={{ justifyContent: "space-between", marginBottom: 6 }}>
                <div className="card-title" style={{ margin: 0 }}>
                  <CheckCircle2 size={17} color="#2563eb" /> {brand} 账号登录与免费注册
                  {dash.logged_in && <span className="badge ok">已登录：{cfg.username}</span>}
                  {isAdmin && <span className="badge warn">👑 {adminBadgeLabel}</span>}
                </div>
                <div className="row" style={{ gap: 6 }}>
                  {!dash.logged_in && (
                    <button
                      className="btn btn-sm"
                      onClick={() => {
                        setLoginMethod("register");
                        setLoginMethodPicked(true);
                      }}
                    >
                      <UserPlus size={13} color="#2563eb" /> 没有账号？免费注册
                    </button>
                  )}
                  {dash.logged_in && (
                    <button
                      className="btn btn-sm"
                      disabled={!!busy}
                      onClick={() => run("正在刷新分组列表...", () => loadGroupsAndAutoPick())}
                    >
                      <RefreshCw size={13} /> 刷新分组
                    </button>
                  )}
                  {dash.logged_in && (
                    <button className="btn btn-sm" disabled={!!busy} onClick={handleLogout}>
                      <LogOut size={13} /> 退出登录
                    </button>
                  )}
                </div>
              </div>
              <p className="card-sub">
                登录成功后会自动读取你账号下所有可用分组与倍率，帮你在下面一键复用或创建对话、生图、视频专属密钥。开启下方「记住登录」后，凭据通过系统加密（{isMacOS ? "macOS 钥匙串" : "Windows DPAPI"}）保存，下次打开自动登录。
              </p>

              {/* 站点开启了 Cloudflare Turnstile 人机验证时的贴心提示 */}
              {site.turnstile_check && !dash.logged_in && (
                <div
                  style={{
                    background: "#eff6ff",
                    border: "1px solid #bfdbfe",
                    borderRadius: 10,
                    padding: "9px 12px",
                    marginBottom: 12,
                    fontSize: 12.5,
                    color: "#1e40af",
                    lineHeight: 1.55,
                  }}
                >
                  🛡 检测到 <strong>{brand}</strong> 已开启 Cloudflare 人机验证，直接输入账号密码会被站点拦截（提示 Turnstile token 为空）。
                  {site.browser_auth_ready
                    ? "请直接点下方蓝色「浏览器一键授权登录」，或使用「系统访问令牌」免验证登录（一次保存，以后永久自动登录）！"
                    : "已为你自动切换到「系统访问令牌登录（免人机验证）」：去网页个人设置复制一下「用户 ID」和「系统访问令牌」，填一次即可加密保存、永久免验证自动登录！"}
                </div>
              )}

              {/* 常驻展示最省心的「浏览器一键授权登录」入口：实时探测 /codex-auth，支持即自动回传，未支持则平滑打开网页个人设置拿令牌 */}
              <div
                style={{
                  background: "#f8fafc",
                  border: "1px solid #cbd5e1",
                  borderRadius: 11,
                  padding: "11px 14px",
                  marginBottom: 12,
                  display: "flex",
                  justifyContent: "space-between",
                  alignItems: "center",
                  gap: 12,
                  flexWrap: "wrap",
                }}
              >
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontWeight: 700, fontSize: 13.5, color: "#0f172a", display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                    <Globe size={15} color="#2563eb" /> 浏览器一键授权登录
                    {site.browser_auth_ready ? (
                      <span className="badge ok">已就绪 · 自动回传</span>
                    ) : (
                      <span className="badge info">安全过人机验证 / 两步验证</span>
                    )}
                  </div>
                  <div style={{ fontSize: 12, color: "#475569", marginTop: 3 }}>
                    {site.browser_auth_ready
                      ? "点右侧按钮跳到电脑默认浏览器完成正常登录与人机验证，点一下「确认授权」账号就会自动传回本软件并加密记住！"
                      : "点右侧按钮会在电脑浏览器打开安全授权页（若站点尚未部署一键回传页，会自动跳到网页个人设置方便你复制访问令牌）。"}
                  </div>
                </div>
                <button
                  className="btn btn-primary"
                  style={{ flexShrink: 0 }}
                  disabled={!!busy}
                  onClick={handleStartBrowserAuth}
                >
                  <Globe size={15} /> {dash.logged_in ? "用浏览器切换账号" : "浏览器一键授权登录"}
                </button>
              </div>

              <div className="seg-tabs">
                <button
                  className={`seg-tab ${loginMethod === "token" ? "active" : ""}`}
                  onClick={() => {
                    setLoginMethod("token");
                    setLoginMethodPicked(true);
                  }}
                >
                  系统访问令牌登录{site.turnstile_check ? "（推荐 · 免人机验证）" : "（免验证码）"}
                </button>
                <button
                  className={`seg-tab ${loginMethod === "password" ? "active" : ""}`}
                  onClick={() => {
                    setLoginMethod("password");
                    setLoginMethodPicked(true);
                  }}
                >
                  账号密码登录
                  {site.geetest_check
                    ? "（原生支持极验）"
                    : site.turnstile_check
                    ? "（需站点关闭 Turnstile）"
                    : ""}
                </button>
                <button
                  className={`seg-tab ${loginMethod === "register" ? "active" : ""}`}
                  onClick={() => {
                    setLoginMethod("register");
                    setLoginMethodPicked(true);
                  }}
                >
                  <UserPlus size={12} style={{ verticalAlign: "-2px", marginRight: 4 }} />
                  注册新账号
                </button>
              </div>

              {loginMethod === "token" ? (
                <div>
                  <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
                    <input
                      className="input"
                      style={{ maxWidth: 140 }}
                      placeholder="用户 ID（数字）"
                      value={accessUserID}
                      onChange={(e) => setAccessUserID(e.target.value)}
                    />
                    <input
                      type="password"
                      className="input"
                      style={{ flex: 1, minWidth: 220 }}
                      placeholder="粘贴网页个人设置里的「系统访问令牌 (Access Token)」"
                      value={accessTokenInput}
                      onChange={(e) => setAccessTokenInput(e.target.value)}
                    />
                    <button className="btn btn-primary" disabled={!!busy} onClick={handleLoginWithAccessToken}>
                      {dash.logged_in ? "更新令牌登录" : "验证令牌并登录"}
                    </button>
                    {site.site_url && (
                      <button
                        className="btn"
                        type="button"
                        onClick={() => api.openExternalURL(`${site.site_url.replace(/\/+$/, "")}/profile?tab=account-settings`)}
                      >
                        <ExternalLink size={14} /> 去网页获取 ID 与令牌
                      </button>
                    )}
                  </div>
                  <div style={{ fontSize: 12, color: "#64748b", marginTop: 8 }}>
                    💡 获取方式：点右边「去网页获取 ID 与令牌」登录网页 → 在「个人设置 / 账号设置」里查看你的数字用户 ID，并点「生成系统访问令牌」复制粘贴到这里即可（永不过期、不触发人机验证）。
                  </div>
                </div>
              ) : loginMethod === "register" ? (
                <div>
                  {!site.register_enabled || !site.password_register_enabled ? (
                    <div className="row" style={{ justifyContent: "space-between", background: "#f8fafc", padding: "12px 14px", borderRadius: 10, border: "1px solid #e2e8f0" }}>
                      <span style={{ fontSize: 13, color: "#475569" }}>
                        当前站点暂未开放端内账号密码注册，请前往官网查看可用的注册方式。
                      </span>
                      {site.site_url && (
                        <button
                          className="btn btn-sm btn-primary"
                          onClick={() => api.openExternalURL(`${site.site_url.replace(/\/+$/, "")}/register`)}
                        >
                          <ExternalLink size={13} /> 前往官网注册
                        </button>
                      )}
                    </div>
                  ) : site.turnstile_check ? (
                    <div
                      style={{
                        background: "#eff6ff",
                        border: "1px solid #bfdbfe",
                        borderRadius: 11,
                        padding: "12px 14px",
                        display: "flex",
                        justifyContent: "space-between",
                        alignItems: "center",
                        gap: 12,
                        flexWrap: "wrap",
                      }}
                    >
                      <div style={{ fontSize: 12.5, color: "#1e40af", flex: 1, minWidth: 240 }}>
                        🛡 <strong>{brand}</strong> 当前开启了 Cloudflare 人机验证，注册需要在浏览器里点一下人机校验。注册完后回到这里点上方蓝色 <strong>「浏览器一键授权登录」</strong> 即可一键同步账号和密钥！
                      </div>
                      {site.site_url && (
                        <button
                          className="btn btn-primary"
                          onClick={() => api.openExternalURL(`${site.site_url.replace(/\/+$/, "")}/register`)}
                        >
                          <ExternalLink size={14} /> 去网页免费注册
                        </button>
                      )}
                    </div>
                  ) : (
                    <div style={{ background: "#f8fafc", border: "1px solid #e2e8f0", borderRadius: 11, padding: "14px 16px" }}>
                      <div className="grid-2" style={{ gap: 10, marginBottom: 10 }}>
                        <div className="field" style={{ marginBottom: 0 }}>
                          <label>用户名（3～20 位字母或数字）</label>
                          <input
                            className="input"
                            placeholder="例如 zhangsan2026"
                            value={regUsername}
                            onChange={(e) => setRegUsername(e.target.value)}
                          />
                        </div>
                        <div className="field" style={{ marginBottom: 0 }}>
                          <label>邀请码（{site.invitation_code_required ? "必填" : "选填"}）</label>
                          <input
                            className="input"
                            placeholder={site.invitation_code_required ? "请填写邀请码" : "没有可留空"}
                            value={regAffCode}
                            onChange={(e) => setRegAffCode(e.target.value)}
                          />
                        </div>
                        <div className="field" style={{ marginBottom: 0 }}>
                          <label>登录密码（8～20 位）</label>
                          <input
                            type="password"
                            className="input"
                            placeholder="至少 8 位密码"
                            value={regPassword}
                            onChange={(e) => setRegPassword(e.target.value)}
                          />
                        </div>
                        <div className="field" style={{ marginBottom: 0 }}>
                          <label>确认登录密码</label>
                          <input
                            type="password"
                            className="input"
                            placeholder="再次输入密码"
                            value={regPassword2}
                            onChange={(e) => setRegPassword2(e.target.value)}
                          />
                        </div>
                      </div>

                      {site.email_verification && (
                        <div className="grid-2" style={{ gap: 10, marginBottom: 12 }}>
                          <div className="field" style={{ marginBottom: 0 }}>
                            <label>邮箱地址（接收注册验证码）</label>
                            <div className="row" style={{ gap: 6 }}>
                              <input
                                type="email"
                                className="input"
                                style={{ flex: 1 }}
                                placeholder="例如 name@qq.com"
                                value={regEmail}
                                onChange={(e) => setRegEmail(e.target.value)}
                              />
                              <button
                                type="button"
                                className="btn btn-sm"
                                disabled={!!busy || regCodeCooldown > 0 || !regEmail.trim()}
                                onClick={handleSendRegisterCode}
                              >
                                <Mail size={13} />{" "}
                                {regCodeCooldown > 0 ? `${regCodeCooldown}s 后重发` : "发验证码"}
                              </button>
                            </div>
                          </div>
                          <div className="field" style={{ marginBottom: 0 }}>
                            <label>邮箱验证码</label>
                            <input
                              className="input"
                              placeholder="填写邮件里收到的验证码"
                              value={regCode}
                              onChange={(e) => setRegCode(e.target.value)}
                            />
                          </div>
                        </div>
                      )}

                      {site.geetest_check && site.geetest_captcha_id && (
                        <div className="field" style={{ marginBottom: 12 }}>
                          <label style={{ display: "flex", alignItems: "center", gap: 8 }}>
                            <span>极验安全验证（发邮箱验证码与提交注册各需点一次，发码后会自动重置）</span>
                            {regCaptcha && <span className="badge ok">已通过</span>}
                          </label>
                          <div style={{ maxWidth: 420 }}>
                            <GeetestWidget
                              captchaId={site.geetest_captcha_id}
                              resetSignal={regCaptchaReset}
                              onVerify={(p) => setRegCaptcha(p)}
                              onExpire={() => setRegCaptcha(null)}
                            />
                          </div>
                        </div>
                      )}

                      <div className="row" style={{ justifyContent: "space-between", alignItems: "center" }}>
                        <span style={{ fontSize: 12, color: "#64748b" }}>
                          {site.geetest_check
                            ? "注册成功后会自动为你填好登录表单，再点一次极验登录即自动建好分组密钥！"
                            : "注册成功后会自动为你登录并按云端推荐建好全部常用分组密钥！"}
                        </span>
                        <div className="row" style={{ gap: 8 }}>
                          {site.site_url && (
                            <button
                              type="button"
                              className="btn btn-sm"
                              onClick={() => api.openExternalURL(`${site.site_url.replace(/\/+$/, "")}/register`)}
                            >
                              <ExternalLink size={13} /> 网页注册
                            </button>
                          )}
                          <button
                            type="button"
                            className="btn btn-primary"
                            disabled={!!busy}
                            onClick={handleRegisterAccount}
                          >
                            <UserPlus size={15} /> {site.geetest_check ? "立即注册账号" : "立即注册并自动登录"}
                          </button>
                        </div>
                      </div>
                    </div>
                  )}
                </div>
              ) : (
                <div>
                  <div className="row">
                    <input
                      className="input"
                      style={{ maxWidth: 230 }}
                      placeholder={`${brand} 用户名或邮箱`}
                      value={username}
                      onChange={(e) => setUsername(e.target.value)}
                    />
                    <input
                      type="password"
                      className="input"
                      style={{ maxWidth: 230 }}
                      placeholder={dash.logged_in && dash.has_saved_account ? "已加密记住凭据（可直接切换分组）" : "登录密码"}
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" && !busy) handleLogin();
                      }}
                    />
                    <button className="btn btn-primary" disabled={!!busy} onClick={handleLogin}>
                      {dash.logged_in ? "重新登录" : "登录并拉取分组"}
                    </button>
                  </div>
                  {site.geetest_check && site.geetest_captcha_id && (
                    <div style={{ marginTop: 10, maxWidth: 420 }}>
                      <div style={{ fontSize: 12, color: "#475569", marginBottom: 6, display: "flex", alignItems: "center", gap: 8 }}>
                        <span>🛡 当前站点已开启极验安全验证，请先点击下方验证框完成验证：</span>
                        {loginCaptcha && <span className="badge ok">验证通过</span>}
                      </div>
                      <GeetestWidget
                        captchaId={site.geetest_captcha_id}
                        resetSignal={loginCaptchaReset}
                        onVerify={(p) => setLoginCaptcha(p)}
                        onExpire={() => setLoginCaptcha(null)}
                      />
                    </div>
                  )}
                </div>
              )}

              <div className="row" style={{ marginTop: 10, justifyContent: "space-between", flexWrap: "wrap", gap: 8 }}>
                <label
                  style={{
                    display: "inline-flex",
                    alignItems: "center",
                    gap: 8,
                    fontSize: 12.5,
                    color: "#334155",
                    cursor: "pointer",
                  }}
                >
                  <input
                    type="checkbox"
                    checked={rememberLogin}
                    disabled={!!busy}
                    onChange={(e) => handleToggleRememberLogin(e.target.checked)}
                  />
                  <span>
                    记住中转站登录凭据与状态，下次打开自动登录（已通过系统加密保存，点退出登录自动清除）
                  </span>
                </label>
                {dash.has_saved_account && (
                  <span className="badge info" style={{ fontSize: 11.5 }}>
                    已开启下次自动登录
                  </span>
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
              "必填",
              "tour-chat-key"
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

        {/* ==================== 生图与生视频设置 ==================== */}
        {tab === "media" && (
          <>
            <div className="card">
              <div className="row" style={{ justifyContent: "space-between", marginBottom: 6 }}>
                <div className="card-title" style={{ margin: 0 }}>
                  <Sparkles size={17} color="#2563eb" /> Codex 生图/生视频技能包与插件安装状态
                </div>
                <div className="row" style={{ gap: 6 }}>
                  <span className={`badge ${lock.skill_installed ? "ok" : "warn"}`}>
                    技能包：{lock.skill_installed ? "已装入 Codex" : "尚未安装"}
                  </span>
                  <span className={`badge ${lock.mcp_registered && lock.mcp_binary_ready ? "ok" : "warn"}`}>
                    MCP 插件：{lock.mcp_registered && lock.mcp_binary_ready ? "已注册就绪" : "待注册"}
                  </span>
                </div>
              </div>
              <p className="card-sub">
                工作原理（两步自动联动）：① 把技能说明（<span className="mono">SKILL.md</span> + <span className="mono">agents/openai.yaml</span>）装进 Codex 技能目录，让 Codex 一听到“画图/改图/做视频”就自动识别触发并压过官方自带画图脚本；② 在 <span className="mono">~/.codex/config.toml</span> 注册内置 <span className="mono">cwj-media-mcp</span> 插件，拿着你的生图/视频分组密钥直接出图出片。
              </p>
              {lock.skill_paths && lock.skill_paths.length > 0 && (
                <div
                  style={{
                    background: "#f8fafc",
                    border: "1px solid #e2e8f0",
                    borderRadius: 10,
                    padding: "8px 12px",
                    marginBottom: 12,
                    fontSize: 12,
                    color: "#475569",
                  }}
                >
                  <div style={{ fontWeight: 600, marginBottom: 4, color: "#0f172a" }}>当前已安装的 Codex 技能包位置：</div>
                  {lock.skill_paths.map((p) => (
                    <div key={p} className="mono" style={{ display: "block", marginBottom: 2 }}>
                      {p}
                    </div>
                  ))}
                  {lock.mcp_binary_path && (
                    <div style={{ marginTop: 4 }}>
                      MCP 执行程序：<span className="mono">{lock.mcp_binary_path}</span>
                    </div>
                  )}
                </div>
              )}
              <div className="row">
                <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={handleInstallMediaSkill}>
                  <Download size={14} /> 立即安装 / 刷新到 Codex 技能包（免管理员）
                </button>
                {codex.installed && (
                  <button className="btn btn-sm" disabled={!!busy} onClick={handleRestartCodex}>
                    <RotateCw size={13} /> 重启 Codex 使技能生效
                  </button>
                )}
              </div>
            </div>

            <div className="card" data-tour="tour-media">
              <div className="card-title">
                <ImageIcon size={17} color="#059669" /> 生图交互方式与默认参数
              </div>
              <p className="card-sub">
                决定你在 Codex 里要求出图时，它是先列出你生图分组的实时模型问你选哪个，还是直接用默认模型出图。
              </p>

              <div className="radio-group">
                <div
                  className={`radio-card ${mediaForm.image_mode === "ask" ? "selected" : ""}`}
                  onClick={() => autoSaveMedia({ ...mediaForm, image_mode: "ask" })}
                >
                  <div className="radio-card-title">每次出图前先问我用哪个模型（推荐）</div>
                  <div className="radio-card-desc">Codex 会先实时查一遍你生图分组最新模型，让你拍板再扣费生成</div>
                </div>
                <div
                  className={`radio-card ${mediaForm.image_mode === "default" ? "selected" : ""}`}
                  onClick={() => autoSaveMedia({ ...mediaForm, image_mode: "default" })}
                >
                  <div className="radio-card-title">直接使用下方默认生图模型</div>
                  <div className="radio-card-desc">你说画什么它就直接按默认模型出图，你口头指定别的模型时仍按你说的换</div>
                </div>
              </div>

              <div className="grid-3" style={{ marginBottom: 10 }}>
                <div className="field">
                  <label>默认生图模型（来自生图分组实时清单）</label>
                  <select
                    className="select"
                    disabled={!!busy}
                    value={mediaForm.default_image_model}
                    onChange={(e) => autoSaveMedia({ ...mediaForm, default_image_model: e.target.value })}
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
                    disabled={!!busy}
                    value={mediaForm.default_image_size}
                    onChange={(e) => autoSaveMedia({ ...mediaForm, default_image_size: e.target.value })}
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
                    disabled={!!busy}
                    value={mediaForm.default_image_quality}
                    onChange={(e) => autoSaveMedia({ ...mediaForm, default_image_quality: e.target.value })}
                  >
                    {["512", "1K", "2K", "4K"].map((q) => (
                      <option key={q} value={q}>
                        {q}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div style={{ fontSize: 12, color: "#047857" }}>
                ✅ 所有选项修改后会自动保存并同步到 Codex 技能包，无需再手动点保存！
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
                  onClick={() => autoSaveMedia({ ...mediaForm, video_mode: "ask" })}
                >
                  <div className="radio-card-title">每次做视频前先问我用哪个模型（推荐）</div>
                  <div className="radio-card-desc">视频费用相对高，先列出当前视频分组可用模型和参数让你确认最稳妥</div>
                </div>
                <div
                  className={`radio-card ${mediaForm.video_mode === "default" ? "selected" : ""}`}
                  onClick={() => autoSaveMedia({ ...mediaForm, video_mode: "default" })}
                >
                  <div className="radio-card-title">直接使用下方默认视频模型</div>
                  <div className="radio-card-desc">直接按你定好的默认视频模型、画幅、清晰度和秒数发起生成</div>
                </div>
              </div>

              <div className="grid-2">
                <div className="field">
                  <label>默认视频模型（来自视频分组实时清单）</label>
                  <select
                    className="select"
                    disabled={!!busy}
                    value={mediaForm.default_video_model}
                    onChange={(e) => autoSaveMedia({ ...mediaForm, default_video_model: e.target.value })}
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
                      onBlur={() => {
                        if (mediaForm.output_dir !== cfg.media.output_dir) {
                          autoSaveMedia(mediaForm);
                        }
                      }}
                    />
                    <button
                      className="btn"
                      onClick={async () => {
                        const dir = await api.pickOutputDirectory();
                        if (dir) autoSaveMedia({ ...mediaForm, output_dir: dir });
                      }}
                    >
                      <FolderOpen size={15} /> 选择
                    </button>
                  </div>
                </div>
              </div>

              <div className="grid-3" style={{ marginBottom: 10 }}>
                <div className="field" style={{ marginBottom: 0 }}>
                  <label>默认视频画幅</label>
                  <select
                    className="select"
                    disabled={!!busy}
                    value={mediaForm.default_video_aspect}
                    onChange={(e) => autoSaveMedia({ ...mediaForm, default_video_aspect: e.target.value })}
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
                    disabled={!!busy}
                    value={mediaForm.default_video_resolution}
                    onChange={(e) => autoSaveMedia({ ...mediaForm, default_video_resolution: e.target.value })}
                  >
                    {["480p", "720p", "768p", "1080p"].map((r) => (
                      <option key={r} value={r}>
                        {r}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field" style={{ marginBottom: 0 }}>
                  <label>默认时长（秒，自动按模型规范校正）</label>
                  <input
                    type="number"
                    min={4}
                    max={30}
                    className="input"
                    value={mediaForm.default_video_seconds}
                    onChange={(e) =>
                      setMediaForm({ ...mediaForm, default_video_seconds: Number(e.target.value) || 5 })
                    }
                    onBlur={() => {
                      if (mediaForm.default_video_seconds !== cfg.media.default_video_seconds) {
                        autoSaveMedia(mediaForm);
                      }
                    }}
                  />
                </div>
              </div>

              <div style={{ fontSize: 12, color: "#047857" }}>
                ✅ 修改下拉框、卡片或目录后即自动保存生效（无需再点击保存）。
              </div>
            </div>
          </>
        )}

        {/* ==================== 线路与基础设置 ==================== */}
        {tab === "settings" && (
          <>
            {/* Codex 客户端管理：下载安装包 / 关闭 / 重启 / 彻底卸载 */}
            <div className="card">
              <div className="row" style={{ justifyContent: "space-between", marginBottom: 6 }}>
                <div className="card-title" style={{ margin: 0 }}>
                  <Package size={17} color="#2563eb" /> Codex 客户端管理（下载、关闭与卸载）
                </div>
                <div className="row" style={{ gap: 6 }}>
                  <span className={`badge ${codex.installed ? "ok" : "warn"}`}>
                    {codex.installed ? `已安装 v${codex.version || "官方版"}` : "尚未安装"}
                  </span>
                  {codex.installed && codexUpdate?.up_to_date && (
                    <span className="badge ok">已是最新版</span>
                  )}
                  {codex.installed && codexUpdate?.has_update && (
                    <span className="badge warn">可升级 v{codexUpdate.latest_version}</span>
                  )}
                  <span className={`badge ${codex.running ? "warn" : "muted"}`}>
                    {codex.running ? "运行中" : "未运行"}
                  </span>
                  {(codex.other_versions_count || 0) > 0 && (
                    <span className="badge warn">
                      含 {codex.other_versions_count} 个其他版本/运行库
                    </span>
                  )}
                </div>
              </div>
              <p className="card-sub">
                集中管理官方原版 Codex 的版本检查、正常关闭/重启进程，以及一键彻底卸载其他或第三方版本。
              </p>
              <div className="row">
                <button
                  className={`btn ${!codex.installed || codexUpdate?.has_update ? "btn-primary" : ""}`}
                  disabled={!!busy}
                  onClick={openVersionCenter}
                >
                  <Download size={15} />{" "}
                  {!codex.installed
                    ? "下载并安装 Codex"
                    : codexUpdate?.has_update
                    ? `升级到新版 v${codexUpdate.latest_version}`
                    : "安装包与版本中心"}
                </button>
                <button
                  className="btn btn-danger"
                  disabled={!!busy || !codex.running}
                  onClick={() =>
                    run("正在正常关闭 Codex（不再重启）...", async () => {
                      const res = await api.stopCodex();
                      applyDashboard(res.dashboard);
                      notify("ok", res.message);
                    })
                  }
                >
                  关闭 Codex
                </button>
                <button
                  className="btn"
                  disabled={!!busy || !codex.installed}
                  onClick={handleRestartCodex}
                >
                  <RotateCw size={14} /> 重启 Codex
                </button>
                <button
                  className="btn"
                  style={{ color: "#b91c1c", borderColor: "#fecaca" }}
                  disabled={!!busy}
                  onClick={openUninstallModal}
                >
                  <Trash2 size={14} /> 彻底卸载 Codex
                </button>
              </div>

              <div className="toggle-row" style={{ marginTop: 12, marginBottom: 0 }}>
                <div>
                  <div style={{ fontWeight: 700, fontSize: 13.5, display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                    <Languages size={15} color="#2563eb" /> 安装/启用后自动将 Codex 界面设为简体中文（zh-CN）
                    {lock.chinese_ui_enabled && <span className="badge ok">已生效</span>}
                  </div>
                  <div style={{ fontSize: 12, color: "#64748b", marginTop: 2 }}>
                    默认开启：在安装 Codex、应用配置或启动 Codex 时自动写入 <span className="mono">[desktop] localeOverride = &quot;zh-CN&quot;</span>，打开就是全中文菜单与设置页（小白不用自己找英文语言设置）。关闭后恢复系统默认语言。
                  </div>
                </div>
                <button
                  className={`btn btn-sm ${forceChineseUI ? "btn-primary" : ""}`}
                  style={{ flexShrink: 0 }}
                  disabled={!!busy}
                  onClick={() => handleToggleForceChineseUI(!forceChineseUI)}
                >
                  {forceChineseUI ? "已开启（简体中文）" : "已关闭"}
                </button>
              </div>
            </div>

            <div className="card">
              <div className="card-title">{brand} 专线线路切换</div>
              <p className="card-sub">点击即可在 {brand} 官方提供的线路间切换（自动从站点同步）。</p>
              <div className="radio-group">
                {site.routes.map((r) => (
                  <div
                    key={r.id}
                    className={`radio-card ${cfg.route === r.id ? "selected" : ""}`}
                    onClick={() =>
                      run("正在切换线路...", async () => {
                        const res = await api.setRoute(r.id);
                        applyDashboard(res.dashboard);
                        notify("ok", res.message);
                      })
                    }
                  >
                    <div className="radio-card-title">{r.name}</div>
                    <div className="radio-card-desc">{r.url}/v1</div>
                  </div>
                ))}
              </div>
            </div>

            {/* 窗口收起托盘 + 开机自启 */}
            <div className="card">
              <div className="card-title">软件运行与开机自启</div>
              <p className="card-sub">
                {isMacOS
                  ? "默认点左上角红叉关闭窗口时隐藏到后台（点击程序坞 Dock 图标随时恢复），开机自动启动也默认处于开启状态。"
                  : "默认点击右上角关闭按钮时收起到桌面右下角系统托盘，开机自动启动也默认处于开启状态。"}
              </p>

              <div className="toggle-row">
                <div>
                  <div style={{ fontWeight: 700, fontSize: 13.5 }}>
                    {isMacOS
                      ? "关闭窗口时隐藏到后台（不退出进程）"
                      : "关闭窗口时收起到右下角系统托盘（不关闭进程）"}
                  </div>
                  <div style={{ fontSize: 12, color: "#64748b" }}>
                    {isMacOS
                      ? "开启后关闭主窗口不会中断进程，点击底部程序坞（Dock）图标即可随时恢复；需要彻底退出请按 ⌘Q 或在菜单栏选退出。"
                      : "开启后点右上角 × 会隐藏到桌面右下角系统托盘（不占下方任务栏）；点击托盘图标可随时恢复，右键托盘图标可退出程序。"}
                  </div>
                </div>
                <button
                  className={`btn btn-sm ${minimizeOnClose ? "btn-primary" : ""}`}
                  disabled={!!busy}
                  onClick={() =>
                    run("正在保存关闭行为...", async () => {
                      const res = await api.setMinimizeOnClose(!minimizeOnClose);
                      applyDashboard(res.dashboard);
                      notify("ok", res.message);
                    })
                  }
                >
                  {minimizeOnClose ? "已开启" : "已关闭"}
                </button>
              </div>

              <div className="toggle-row">
                <div>
                  <div style={{ fontWeight: 700, fontSize: 13.5 }}>开机自动启动（默认开启）</div>
                  <div style={{ fontSize: 12, color: "#64748b" }}>
                    {isMacOS
                      ? "Mac 开机登录后自动静默启动并保持后台待命（免管理员密码），随时点击程序坞图标打开。"
                      : "电脑开机后自动静默启动并收起到桌面右下角系统托盘，不占任务栏也不打扰使用（无需管理员权限）。"}
                  </div>
                </div>
                <button
                  className={`btn btn-sm ${dash.auto_start_enabled ? "btn-primary" : ""}`}
                  disabled={!!busy}
                  onClick={() =>
                    run("正在更新开机自启...", async () => {
                      const res = await api.setAutoStart(!dash.auto_start_enabled);
                      applyDashboard(res.dashboard);
                      notify("ok", res.message);
                    })
                  }
                >
                  {dash.auto_start_enabled ? "已开启" : "未开启"}
                </button>
              </div>

              <div className="toggle-row" style={{ marginBottom: 0 }}>
                <div>
                  <div style={{ fontWeight: 700, fontSize: 13.5 }}>
                    启动时自动检查软件更新（当前版本 v{dash.app_version || "1.0.4"}）
                  </div>
                  <div style={{ fontSize: 12, color: "#64748b" }}>
                    优先从 R2 加速节点检测新版并弹窗提醒，一键下载后自动替换重启（所有密钥和 site.json 均完整保留）。
                  </div>
                </div>
                <div className="row" style={{ gap: 8, flexShrink: 0 }}>
                  <button
                    className="btn btn-sm"
                    disabled={!!busy || checkingUpdate}
                    onClick={handleManualCheckUpdate}
                  >
                    <RefreshCw size={13} /> {checkingUpdate ? "检查中..." : "立即检查更新"}
                  </button>
                  <button
                    className={`btn btn-sm ${autoCheckUpdate ? "btn-primary" : ""}`}
                    disabled={!!busy}
                    onClick={() =>
                      run("正在保存更新设置...", async () => {
                        const res = await api.setAutoCheckUpdate(!autoCheckUpdate);
                        applyDashboard(res.dashboard);
                        notify("ok", res.message);
                      })
                    }
                  >
                    {autoCheckUpdate ? "自动提醒已开" : "自动提醒已关"}
                  </button>
                </div>
              </div>
            </div>

            <div className="card">
              <div className="card-title">默认对话模型与自动同步</div>
              <div className="grid-2">
                <div className="field">
                  <label>默认对话模型</label>
                  <select
                    className="select"
                    disabled={!!busy}
                    value={defaultChatModel}
                    onChange={(e) => autoSaveBasic(e.target.value, defaultReasoning, autoSyncModels)}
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
                    disabled={!!busy}
                    value={defaultReasoning}
                    onChange={(e) => autoSaveBasic(defaultChatModel, e.target.value, autoSyncModels)}
                  >
                    <option value="low">低（最快响应）</option>
                    <option value="medium">中（日常写代码推荐）</option>
                    <option value="high">高（复杂难题深度思考）</option>
                    <option value="xhigh">超高（极限深度推理）</option>
                  </select>
                </div>
              </div>

              <div className="field" style={{ marginBottom: 8 }}>
                <label style={{ display: "flex", alignItems: "center", gap: 8, cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    disabled={!!busy}
                    checked={autoSyncModels}
                    onChange={(e) => autoSaveBasic(defaultChatModel, defaultReasoning, e.target.checked)}
                  />
                  每次点「启动 / 重启 Codex」时，自动按对话分组密钥同步最新模型列表
                </label>
              </div>
              <div style={{ fontSize: 12, color: "#047857" }}>
                ✅ 更改上述选项后会自动保存生效（无需额外点击保存）。
              </div>
            </div>

            {/* 仅管理员账号登录时显示以下高级区域 */}
            {isAdmin && (
              <>
                <div className="card card-root">
                  <div className="card-title" style={{ color: "#92400e" }}>
                    <Crown size={17} color="#d97706" /> {adminBadgeLabel}：官方包版本清单与后台配置
                  </div>
                  <p className="card-sub">
                    此区域仅登录 {adminBadgeLabel} 账号可见，普通用户端彻底隐藏。
                  </p>

                  {isLauncherEdition && (
                    <div className="field">
                      <label>当前站点配置文件路径（只需填 domain 字段）</label>
                      <div className="mono" style={{ padding: "8px 10px" }}>
                        {site.agent_config_path || "site.json"} → {site.site_url}
                      </div>
                    </div>
                  )}

                  <div className="field">
                    <label>Codex 官方包版本清单 JSON 地址（留空默认优先读 R2 加速桶，连不上自动切服务器）</label>
                    <input
                      className="input"
                      placeholder="默认 https://dl.6606.ai/codex/codex-manifest.json"
                      value={manifestURL}
                      onChange={(e) => setManifestURL(e.target.value)}
                    />
                  </div>

                  <div className="field">
                    <label>服务器兜底离线包下载地址（R2 无法下载时自动切换到此地址）</label>
                    <input
                      className="input"
                      placeholder={
                        isMacOS
                          ? `例如 ${site.site_url}/downloads/codex/Codex-arm64.dmg`
                          : `例如 ${site.site_url}/downloads/codex/ChatGPT-x64.msix`
                      }
                      value={offlineDownloadURL}
                      onChange={(e) => setOfflineDownloadURL(e.target.value)}
                    />
                  </div>

                  <div className="field">
                    <label>后台统一模型目录接口（可选预留，留空则按分组密钥自动合成）</label>
                    <input
                      className="input"
                      placeholder="留空则默认按分组密钥实时拉取并套用官方最新模板"
                      value={remoteCatalogURL}
                      onChange={(e) => setRemoteCatalogURL(e.target.value)}
                    />
                  </div>

                  <div className="field">
                    <label>本地手动指定离线包路径（仅管理员测试用）</label>
                    <div className="row">
                      <input
                        className="input"
                        style={{ flex: 1 }}
                        placeholder="自动检测当前目录 ChatGPT-x64.msix / Codex.dmg"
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

                  <button
                    className="btn btn-primary"
                    disabled={!!busy}
                    onClick={() =>
                      run("正在保存管理员高级配置...", async () => {
                        const res = await api.saveRootSettings(
                          remoteCatalogURL,
                          offlineDownloadURL,
                          manifestURL
                        );
                        applyDashboard(res.dashboard);
                        notify("ok", res.message);
                      })
                    }
                  >
                    保存管理员高级配置
                  </button>
                </div>

                <div className="card" style={{ borderColor: "#fecaca" }}>
                  <div className="card-title" style={{ color: "#991b1b" }}>
                    <ShieldAlert size={17} /> 【{adminBadgeLabel}专属】解除系统级锁定（测试/卸载用）
                  </div>
                  <p className="card-sub">
                    系统锁定规则文件位于 <span className="mono">{lock.requirements_path}</span>。普通用户看不到此按钮；仅管理员可点此安全解除锁定（原文件留存备份）。
                  </p>
                  <button className="btn btn-danger" disabled={!!busy || !lock.system_locked} onClick={handleUnlock}>
                    <Unlock size={15} /> 解除系统级锁定
                  </button>
                </div>
              </>
            )}
          </>
        )}
      </main>

      {/* ==================== 悬浮交互式一步步新手引导 ==================== */}
      <TourOverlay
        active={tourOpen}
        steps={tourSteps}
        stepIndex={tourIndex}
        onStepChange={setTourIndex}
        onSwitchTab={(t) => setTab(t)}
        onClose={handleCloseTour}
        onNeverShow={handleNeverShowTour}
        onFinish={handleFinishTour}
      />

      {/* ==================== Codex 官方安装包与版本选择弹窗 ==================== */}
      {versionModalOpen && (() => {
        const hasNewerInManifest =
          !!manifest &&
          manifest.packages.some((pkg) =>
            !codex.installed || !codex.version ? true : compareVersionNums(pkg.version, codex.version) > 0
          );
        const modalIsUpToDate =
          codex.installed && !!codex.version && !loadingManifest && !hasNewerInManifest;
        return (
        <div className="modal-mask" onClick={() => setVersionModalOpen(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="row" style={{ justifyContent: "space-between", marginBottom: 10 }}>
              <div className="card-title" style={{ margin: 0, fontSize: 17 }}>
                <Package size={19} color="#2563eb" /> Codex 官方安装包与版本中心
              </div>
              <button className="btn btn-sm" onClick={() => setVersionModalOpen(false)}>
                <X size={14} /> 关闭
              </button>
            </div>

            <div
              style={{
                background: modalIsUpToDate ? "#f0fdf4" : "#f8fafc",
                border: `1px solid ${modalIsUpToDate ? "#bbf7d0" : "#e2e8f0"}`,
                borderRadius: 10,
                padding: "10px 12px",
                marginBottom: 14,
                fontSize: 13,
                color: modalIsUpToDate ? "#166534" : "#0f172a",
              }}
            >
              {modalIsUpToDate ? (
                <>
                  <strong>✅ 本机已安装官方原版 v{codex.version}，当前已是最新版，无需更新！</strong>
                  <span style={{ color: "#15803d", marginLeft: 6 }}>
                    （系统：{platformName}）
                  </span>
                </>
              ) : (
                <>
                  本机当前状态：
                  <strong>
                    {codex.installed ? `已安装官方原版 v${codex.version}` : "尚未安装 Codex"}
                  </strong>
                  <span style={{ color: "#64748b", marginLeft: 8 }}>
                    （系统：{platformName} · 优先 R2 加速下载，异常自动切服务器，下完自动打开安装）
                  </span>
                </>
              )}
            </div>

            <div className="row" style={{ marginBottom: 14 }}>
              {!modalIsUpToDate && (
                <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={handleOfficialInstantInstall}>
                  <Download size={14} />
                  {dash.platform === "darwin" ? "直下 OpenAI 官方最新 .dmg" : "用微软商店(winget)一键装/更最新版"}
                </button>
              )}
              <button
                className="btn btn-sm"
                disabled={!!busy}
                onClick={() => run("正在打开官方商店/下载页...", () => api.openOfficialDownload())}
              >
                <ExternalLink size={14} /> 打开官方商店/官网页面
              </button>
              <button className="btn btn-sm" disabled={loadingManifest} onClick={openVersionCenter}>
                <RefreshCw size={13} /> 刷新版本列表
              </button>
              <button
                className="btn btn-sm"
                style={{ color: "#b91c1c", borderColor: "#fecaca" }}
                disabled={!!busy}
                onClick={() => {
                  setVersionModalOpen(false);
                  openUninstallModal();
                }}
              >
                <Trash2 size={13} /> 卸载旧版/其他版本 Codex
              </button>
            </div>

            <div style={{ fontWeight: 700, fontSize: 13.5, marginBottom: 8 }}>
              {modalIsUpToDate
                ? "云端已同步的官方离线安装包清单（本机已是最新，仅在需要降级时下载旧版）："
                : "可选官方离线安装包版本（下载到当前目录后自动打开安装）："}
            </div>

            {loadingManifest ? (
              <div style={{ padding: 20, textAlign: "center", color: "#64748b" }}>
                正在获取最新官方版本列表...
              </div>
            ) : !manifest || manifest.packages.length === 0 ? (
              <div style={{ padding: 16, color: "#64748b", fontSize: 13 }}>
                暂未获取到离线镜像版本，请点击上方官方按钮直接安装。
              </div>
            ) : (
              manifest.packages.map((pkg, idx) => {
                const cmp = codex.installed && codex.version ? compareVersionNums(pkg.version, codex.version) : 1;
                const isNewer = !codex.installed || cmp > 0;
                const isSame = codex.installed && !!codex.version && cmp === 0;
                const isOlder = codex.installed && !!codex.version && cmp < 0;
                return (
                  <div className="ver-row" key={`${pkg.version}-${pkg.filename}-${idx}`}>
                    <div style={{ minWidth: 0 }}>
                      <div className="row" style={{ gap: 6, marginBottom: 3 }}>
                        <strong>{pkg.version}</strong>
                        {!codex.installed && pkg.is_latest && <span className="badge ok">官方最新版</span>}
                        {codex.installed && isNewer && <span className="badge ok">可升级新版</span>}
                        {isSame && <span className="badge ok">已是最新版</span>}
                        {isOlder && <span className="badge muted">低于本机版本（仅降级用）</span>}
                        {pkg.source_tag && <span className="badge info">{pkg.source_tag}</span>}
                        {pkg.size_mb && pkg.size_mb > 0 && (
                          <span className="badge muted">{pkg.size_mb.toFixed(0)} MB</span>
                        )}
                      </div>
                      <div style={{ fontSize: 12, color: "#64748b" }}>
                        文件：<span className="mono">{pkg.filename}</span>
                        {pkg.released_at ? ` · 同步于 ${pkg.released_at}` : ""}
                      </div>
                      {pkg.notes && (
                        <div style={{ fontSize: 12, color: "#475569", marginTop: 3 }}>{pkg.notes}</div>
                      )}
                    </div>
                    {isSame ? (
                      <span
                        className="badge ok"
                        style={{ flexShrink: 0, padding: "6px 12px", fontSize: 12.5 }}
                      >
                        <Check size={13} style={{ verticalAlign: "-2px", marginRight: 4 }} />
                        当前已是最新版
                      </span>
                    ) : (
                      <button
                        className={`btn btn-sm ${isNewer ? "btn-primary" : ""}`}
                        style={{ flexShrink: 0 }}
                        disabled={!!busy}
                        onClick={() => handleDownloadVersion(pkg.url, pkg.filename)}
                      >
                        <Download size={13} />
                        {pkg.url.startsWith("local://")
                          ? "打开安装"
                          : isOlder
                          ? "降级下载此旧版"
                          : codex.installed
                          ? "下载并升级"
                          : "下载并安装"}
                      </button>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </div>
        );
      })()}
      {/* ==================== 彻底卸载全部版本 Codex 弹窗 ==================== */}
      {uninstallModalOpen && (
        <div className="modal-mask" onClick={() => !busy && setUninstallModalOpen(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="row" style={{ justifyContent: "space-between", marginBottom: 10 }}>
              <div className="card-title" style={{ margin: 0, fontSize: 17, color: "#991b1b" }}>
                <Trash2 size={19} color="#dc2626" /> 彻底卸载 Codex（支持清理其他/第三方版本）
              </div>
              <button className="btn btn-sm" disabled={!!busy} onClick={() => setUninstallModalOpen(false)}>
                <X size={14} /> 关闭
              </button>
            </div>

            <p className="card-sub" style={{ marginBottom: 12 }}>
              如果电脑装过其他渠道的魔改版、自签名版或残留了多个 Codex 运行库导致安装冲突，点下方按钮可以一键全部卸载干净，然后再干净安装官方原版。
            </p>

            <div style={{ fontWeight: 700, fontSize: 13.5, marginBottom: 8 }}>
              本机扫描到的全部 Codex 安装项（共 {scannedCodex.length} 项）：
            </div>

            {scanningCodex ? (
              <div style={{ padding: 16, textAlign: "center", color: "#64748b" }}>正在全面扫描电脑上的全部 Codex 版本...</div>
            ) : scannedCodex.length === 0 ? (
              <div
                style={{
                  background: "#f0fdf4",
                  border: "1px solid #bbf7d0",
                  borderRadius: 10,
                  padding: "10px 12px",
                  marginBottom: 14,
                  fontSize: 13,
                  color: "#166534",
                }}
              >
                ✅ 当前电脑已干干净净，没有检测到任何已安装的 Codex 或冲突运行库。
              </div>
            ) : (
              <div style={{ marginBottom: 14 }}>
                {scannedCodex.map((it, idx) => (
                  <div className="ver-row" key={`${it.identifier}-${idx}`} style={{ padding: "8px 12px" }}>
                    <div style={{ minWidth: 0 }}>
                      <div className="row" style={{ gap: 6, marginBottom: 2 }}>
                        <strong style={{ fontSize: 13 }}>{it.name}</strong>
                        {it.version && <span className="badge muted">v{it.version}</span>}
                        <span className={`badge ${it.is_official ? "ok" : "warn"}`}>{it.kind}</span>
                      </div>
                      {it.location && (
                        <div style={{ fontSize: 11.5, color: "#64748b", wordBreak: "break-all" }}>
                          路径：<span className="mono">{it.location}</span>
                        </div>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}

            <div style={{ fontWeight: 700, fontSize: 13.5, marginBottom: 8 }}>选择卸载范围：</div>
            <div className="radio-group" style={{ marginBottom: 14 }}>
              <div
                className={`radio-card ${!uninstallDeepClean ? "selected" : ""}`}
                onClick={() => setUninstallDeepClean(false)}
              >
                <div className="radio-card-title">标准彻底卸载（推荐）</div>
                <div className="radio-card-desc">
                  卸载上面全部版本 Codex 程序、第三方运行库、全局 CLI 与应用缓存；<strong>保留你的 {brand} 加密密钥与历史对话记录</strong>，重装官方版秒恢复。
                </div>
              </div>
              <div
                className={`radio-card ${uninstallDeepClean ? "selected" : ""}`}
                onClick={() => setUninstallDeepClean(true)}
              >
                <div className="radio-card-title">深度清空重置（含旧配置与第三方锁）</div>
                <div className="radio-card-desc">
                  卸干净全部版本的同时，备份并清空 <span className="mono">~/.codex</span> 旧配置缓存及第三方留下的系统锁（仍保留你在本软件保存的密钥）。
                </div>
              </div>
            </div>

            {uninstallReport && (
              <div
                style={{
                  background: uninstallReport.remaining.length === 0 ? "#f0fdf4" : "#fffbeb",
                  border: `1px solid ${uninstallReport.remaining.length === 0 ? "#bbf7d0" : "#fde68a"}`,
                  borderRadius: 10,
                  padding: "10px 12px",
                  marginBottom: 14,
                  fontSize: 12.5,
                }}
              >
                <div style={{ fontWeight: 700, marginBottom: 4 }}>
                  {uninstallReport.remaining.length === 0
                    ? "✅ 卸载完成！已全部清理干净："
                    : `⚠ 已清理部分项目，仍有 ${uninstallReport.remaining.length} 项残留：`}
                </div>
                {uninstallReport.removed_items.map((line, i) => (
                  <div key={`r-${i}`} style={{ color: "#166534" }}>
                    • {line}
                  </div>
                ))}
                {uninstallReport.warnings.map((w, i) => (
                  <div key={`w-${i}`} style={{ color: "#b45309", marginTop: 2 }}>
                    ! {w}
                  </div>
                ))}
              </div>
            )}

            <div className="row" style={{ justifyContent: "space-between" }}>
              <button className="btn btn-sm" disabled={!!busy || scanningCodex} onClick={openUninstallModal}>
                <RefreshCw size={13} /> 重新扫描
              </button>
              <div className="row" style={{ gap: 8 }}>
                {uninstallReport && uninstallReport.remaining.length === 0 && (
                  <button
                    className="btn btn-sm btn-primary"
                    onClick={() => {
                      setUninstallModalOpen(false);
                      openVersionCenter();
                    }}
                  >
                    <Package size={13} /> 立即安装官方原版 Codex
                  </button>
                )}
                <button
                  className="btn btn-danger"
                  disabled={!!busy || (scannedCodex.length === 0 && !uninstallDeepClean)}
                  onClick={handleUninstallCodex}
                >
                  <Trash2 size={14} /> 确认彻底卸载全部 Codex
                </button>
              </div>
            </div>
          </div>
        </div>
      )}
      {/* ==================== 配置生效 / 切换分组后提示重启 Codex 弹窗 ==================== */}
      {restartPrompt && (
        <div
          className="modal-mask"
          onClick={() => {
            if (!busy) setRestartPrompt(null);
          }}
        >
          <div className="modal-card" style={{ maxWidth: 480 }} onClick={(e) => e.stopPropagation()}>
            <div className="row" style={{ justifyContent: "space-between", marginBottom: 10 }}>
              <div className="card-title" style={{ margin: 0, fontSize: 17.5 }}>
                <RotateCw size={19} color="#2563eb" />{" "}
                {restartPrompt.codexRunning ? "配置已更新，是否现在重启 Codex？" : "配置已就绪，是否现在启动 Codex？"}
              </div>
              <button className="btn btn-sm" disabled={!!busy} onClick={() => setRestartPrompt(null)}>
                <X size={14} /> 关闭
              </button>
            </div>
            <p style={{ fontSize: 13.5, lineHeight: 1.65, color: "#334155", marginBottom: 16 }}>
              {restartPrompt.reason}
            </p>
            <div className="row" style={{ justifyContent: "flex-end", gap: 10 }}>
              <button className="btn" disabled={!!busy} onClick={() => setRestartPrompt(null)}>
                稍后再说
              </button>
              <button
                className="btn btn-success"
                disabled={!!busy}
                onClick={() => {
                  const wasRunning = restartPrompt.codexRunning;
                  setRestartPrompt(null);
                  if (wasRunning) {
                    handleRestartCodex();
                  } else {
                    handleLaunch();
                  }
                }}
              >
                {restartPrompt.codexRunning ? (
                  <>
                    <RotateCw size={15} /> 立即重启 Codex
                  </>
                ) : (
                  <>
                    <Play size={15} /> 立即启动 Codex
                  </>
                )}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ==================== 在线充值（支付宝扫码 / 兑换码）弹窗 ==================== */}
      <TopUpModal
        open={topUpModalOpen}
        site={site}
        balance={dash.balance}
        onClose={() => setTopUpModalOpen(false)}
        onDashboardUpdate={applyDashboard}
        onNotify={(kind, text) => notify(kind, text)}
      />

      {/* ==================== 发现软件新版本自动更新弹窗 ==================== */}
      {updateModalOpen && updateInfo && updateInfo.has_update && (
        <div
          className="modal-mask"
          onClick={() => {
            if (!busy && !updateInfo.force) setUpdateModalOpen(false);
          }}
        >
          <div className="modal-card" style={{ maxWidth: 540 }} onClick={(e) => e.stopPropagation()}>
            <div className="row" style={{ justifyContent: "space-between", marginBottom: 10 }}>
              <div className="card-title" style={{ margin: 0, fontSize: 18 }}>
                <Sparkles size={20} color="#2563eb" /> 发现新版本 v{updateInfo.latest_version}！
              </div>
              {!updateInfo.force && (
                <button className="btn btn-sm" disabled={!!busy} onClick={() => setUpdateModalOpen(false)}>
                  <X size={14} /> 稍后提醒
                </button>
              )}
            </div>

            <div className="row" style={{ gap: 8, marginBottom: 12 }}>
              <span className="badge muted">当前 v{updateInfo.current_version}</span>
              <span style={{ color: "#64748b", fontSize: 12 }}>→</span>
              <span className="badge ok">最新 v{updateInfo.latest_version}</span>
              {updateInfo.source_label && <span className="badge info">{updateInfo.source_label}</span>}
              {updateInfo.size_mb > 0 && <span className="badge muted">{updateInfo.size_mb.toFixed(1)} MB</span>}
            </div>

            <div
              style={{
                background: "#f8fafc",
                border: "1px solid #e2e8f0",
                borderRadius: 10,
                padding: "12px 14px",
                marginBottom: 14,
                fontSize: 13,
                lineHeight: 1.65,
                color: "#334155",
                whiteSpace: "pre-wrap",
                maxHeight: 220,
                overflowY: "auto",
              }}
            >
              {updateInfo.notes || "优化体验并修复已知问题，建议立即更新到最新版本。"}
            </div>

            {updateProgress && (
              <div
                className="download-box"
                style={{
                  marginBottom: 14,
                  background: updateProgress.status === "done" ? "#f0fdf4" : undefined,
                  borderColor: updateProgress.status === "done" ? "#86efac" : undefined,
                }}
              >
                <div className="row" style={{ justifyContent: "space-between", gap: 8 }}>
                  <strong
                    style={{
                      color: updateProgress.status === "done" ? "#166534" : "#1d4ed8",
                      fontSize: 13.5,
                    }}
                  >
                    {updateProgress.message}
                  </strong>
                  <span
                    style={{
                      fontSize: 12,
                      color: updateProgress.status === "done" ? "#15803d" : "#1e40af",
                      fontWeight: 700,
                      flexShrink: 0,
                    }}
                  >
                    {updateProgress.status === "done" ||
                    updateProgress.status === "verifying" ||
                    updateProgress.status === "applying"
                      ? "100%"
                      : updateProgress.percent > 0
                      ? `${updateProgress.percent.toFixed(1)}%`
                      : "连接中..."}
                    {updateProgress.total_mb > 0
                      ? `（${updateProgress.downloaded_mb.toFixed(1)} / ${updateProgress.total_mb.toFixed(1)} MB`
                      : updateProgress.downloaded_mb > 0
                      ? `（${updateProgress.downloaded_mb.toFixed(1)} MB`
                      : ""}
                    {updateProgress.speed_mb > 0
                      ? ` · ${updateProgress.speed_mb.toFixed(1)} MB/s）`
                      : updateProgress.downloaded_mb > 0
                      ? "）"
                      : ""}
                  </span>
                </div>
                <div className="progress-track">
                  <div
                    className="progress-fill"
                    style={{
                      width: `${
                        updateProgress.status === "done" ||
                        updateProgress.status === "verifying" ||
                        updateProgress.status === "applying"
                          ? 100
                          : Math.max(5, updateProgress.percent)
                      }%`,
                    }}
                  />
                </div>
              </div>
            )}

            <div style={{ fontSize: 12, color: "#64748b", marginBottom: 14 }}>
              💡 自动更新优先走 R2 加速下载（异常自动切服务器），只替换主程序文件，你的加密密钥、模型设置与{" "}
              <span className="mono">site.json</span> 全部完整保留。
            </div>

            <div className="row" style={{ justifyContent: "space-between" }}>
              <div>
                {!updateInfo.force && (
                  <button className="btn btn-sm" disabled={!!busy} onClick={handleSkipUpdate}>
                    跳过此版本
                  </button>
                )}
              </div>
              <div className="row" style={{ gap: 8 }}>
                {!updateInfo.force && (
                  <button className="btn" disabled={!!busy} onClick={() => setUpdateModalOpen(false)}>
                    稍后提醒
                  </button>
                )}
                <button className="btn btn-primary" disabled={!!busy} onClick={handleDownloadAndInstallUpdate}>
                  <Download size={15} /> 立即下载并自动更新
                </button>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
