export interface APIRouteOption {
  id: string;
  name: string;
  url: string;
  description: string;
}

export interface SiteView {
  edition: "main" | "agent";
  agent_configured: boolean;
  agent_config_path: string;
  agent_init_error: string;
  brand_name: string;
  short_badge: string;
  logo_url: string;
  site_url: string;
  docs_url: string;
  turnstile_check: boolean;
  geetest_check: boolean;
  geetest_captcha_id: string;
  browser_auth_ready: boolean;
  register_enabled: boolean;
  password_register_enabled: boolean;
  email_verification: boolean;
  invitation_code_required: boolean;
  currency_symbol: string;
  quota_display_type: string;
  routes: APIRouteOption[];
}

export interface CaptchaPayload {
  lot_number?: string;
  captcha_output?: string;
  pass_token?: string;
  gen_time?: string;
  turnstile?: string;
}

export interface AccountBalance {
  logged_in: boolean;
  user_id: number;
  username: string;
  display_name: string;
  email: string;
  group: string;
  quota: number;
  used_quota: number;
  request_count: number;
  balance_text: string;
  used_text: string;
  currency_symbol: string;
  quota_display_type: string;
  recharge_disabled: boolean;
  updated_at: string;
}

export interface TopUpLinkItem {
  name: string;
  url: string;
  description?: string;
}

export interface TopUpInfo {
  enable_huifu_topup: boolean;
  huifu_min_topup: number;
  enable_redemption: boolean;
  enable_online_topup: boolean;
  min_topup: number;
  amount_options: number[];
  discount?: Record<string, number>;
  topup_link?: string;
  topup_links?: TopUpLinkItem[];
  topup_notice_enabled?: boolean;
  topup_notice_text?: string;
  pay_methods?: Array<Record<string, string>>;
}

export interface HuifuOrder {
  trade_no: string;
  req_date: string;
  pay_amount: string;
  qr_code: string;
  qr_data_url: string;
}

export interface HuifuQueryResult {
  trade_no: string;
  status: string;
  paid: boolean;
  message: string;
  dashboard: DashboardState;
}

export interface CodexUpdateCheck {
  installed: boolean;
  installed_version: string;
  latest_version: string;
  has_update: boolean;
  up_to_date: boolean;
  latest_filename: string;
  latest_url: string;
  latest_size_mb: number;
  updated_at: string;
  source: string;
}

export interface RoleSlot {
  configured: boolean;
  masked_key: string;
  group_name: string;
  token_name: string;
  model_count: number;
  models: string[];
  updated_at: string;
}

export interface MediaSettings {
  image_mode: "ask" | "default";
  default_image_model: string;
  default_image_size: string;
  default_image_quality: string;
  video_mode: "ask" | "default";
  default_video_model: string;
  default_video_aspect: string;
  default_video_resolution: string;
  default_video_seconds: number;
  output_dir: string;
}

export interface AppConfig {
  version: number;
  edition: "main" | "agent";
  brand_name: string;
  site_url: string;
  route: string;
  active_api_base_url: string;
  allowed_api_base_urls: string[];
  username: string;
  user_id: number;
  remember_login?: boolean;
  default_chat_model: string;
  default_reasoning: string;
  auto_sync_models: boolean;
  minimize_on_close?: boolean;
  auto_check_update?: boolean;
  force_chinese_ui?: boolean;
  skipped_update_version?: string;
  guide_dismissed: boolean;
  tour_completed: boolean;
  tour_never_show?: boolean;
  remote_catalog_url: string;
  offline_download_url: string;
  manifest_url: string;
  chat: RoleSlot;
  image: RoleSlot;
  video: RoleSlot;
  media: MediaSettings;
  last_catalog_sync_at: string;
  last_catalog_source: string;
  last_catalog_model_count: number;
}

export interface InstalledCodexItem {
  name: string;
  version: string;
  kind: string;
  identifier: string;
  location: string;
  is_official: boolean;
}

export interface UninstallReport {
  removed_items: string[];
  warnings: string[];
  remaining: InstalledCodexItem[];
}

export interface UninstallActionResult {
  success: boolean;
  message: string;
  report: UninstallReport;
  dashboard: DashboardState;
}

export interface CodexStatus {
  installed: boolean;
  version: string;
  install_path: string;
  codex_cli_path: string;
  running: boolean;
  offline_package_path: string;
  platform: string;
  all_installations?: InstalledCodexItem[];
  other_versions_count?: number;
}

export interface CodexVersionItem {
  version: string;
  platform: string;
  arch: string;
  filename: string;
  url: string;
  fallback_url?: string;
  sha256?: string;
  size_mb?: number;
  released_at?: string;
  notes?: string;
  is_latest?: boolean;
  source_tag?: string;
}

export interface CodexManifest {
  updated_at: string;
  source: string;
  packages: CodexVersionItem[];
}

export interface LockStatus {
  system_locked: boolean;
  locked_base_url: string;
  auth_helper_ready: boolean;
  mcp_binary_ready: boolean;
  mcp_registered: boolean;
  skill_installed: boolean;
  skill_paths?: string[];
  mcp_binary_path?: string;
  catalog_exists: boolean;
  catalog_writable: boolean;
  user_config_tampered: boolean;
  user_config_provider: string;
  foreign_system_lock: boolean;
  chinese_ui_enabled?: boolean;
  requirements_path: string;
  catalog_path: string;
}

export interface DownloadProgress {
  status: "downloading" | "launching" | "done" | "error";
  percent: number;
  downloaded_mb: number;
  total_mb: number;
  speed_mb: number;
  file_path: string;
  message: string;
}

export interface UpdateCheckResult {
  current_version: string;
  latest_version: string;
  has_update: boolean;
  skipped: boolean;
  force: boolean;
  released_at: string;
  notes: string;
  filename: string;
  download_url: string;
  fallback_url: string;
  sha256: string;
  size_mb: number;
  source_label: string;
  error?: string;
}

export interface UpdateProgress {
  status: "downloading" | "verifying" | "applying" | "done" | "error";
  percent: number;
  downloaded_mb: number;
  total_mb: number;
  speed_mb: number;
  message: string;
}

export interface Announcement {
  enabled: boolean;
  level: "promo" | "info" | "warn" | "urgent" | string;
  badge: string;
  text: string;
  link_url: string;
  link_text: string;
  closable: boolean;
  updated_at?: string;
}

export interface CloudClientDefaults {
  chat_group: string;
  image_group: string;
  video_group: string;
  auto_provision_on_login: boolean;
  default_chat_model: string;
  default_reasoning: string;
  image_ask_before_gen: boolean;
  video_ask_before_gen: boolean;
  default_image_model: string;
  default_video_model: string;
  default_image_aspect: string;
  default_image_size: string;
  default_video_aspect: string;
  default_video_resolution: string;
  default_video_duration: number;
}

export interface DashboardState {
  site: SiteView;
  config: AppConfig;
  cloud_defaults?: CloudClientDefaults;
  balance?: AccountBalance;
  codex: CodexStatus;
  lock: LockStatus;
  setup_ready: boolean;
  logged_in: boolean;
  has_saved_account: boolean;
  is_root: boolean;
  user_role: number;
  auto_start_enabled: boolean;
  app_version: string;
  platform: string;
}

export interface ActionResult {
  success: boolean;
  message: string;
  need_restart_codex?: boolean;
  restart_reason?: string;
  dashboard: DashboardState;
}

export interface AutoLoginResult {
  logged_in: boolean;
  auto_restored: boolean;
  restored_keys?: string[];
  message?: string;
  need_restart_codex?: boolean;
  restart_reason?: string;
  groups?: GroupItem[];
  dashboard: DashboardState;
}

export interface AutoProvisionResult {
  success: boolean;
  provisioned?: string[];
  skipped?: string[];
  warnings?: string[];
  used_cloud_config: boolean;
  need_manual_login?: boolean;
  message: string;
  need_restart_codex?: boolean;
  restart_reason?: string;
  groups?: GroupItem[];
  dashboard: DashboardState;
}

export interface LoginResult {
  need_2fa: boolean;
  temp_token?: string;
  user: {
    id: number;
    username: string;
    display_name: string;
    role: number;
    group: string;
    is_agent?: boolean;
  };
}

export interface GroupItem {
  name: string;
  desc: string;
  ratio_text: string;
  ratio_num: number;
  has_numeric_ratio: boolean;
  billing_currency: string;
  recommended_chat: boolean;
}

declare global {
  interface Window {
    runtime?: {
      EventsOn(eventName: string, callback: (...data: any[]) => void): () => void;
    };
    go?: {
      main?: {
        App?: {
          GetDashboard(): Promise<DashboardState>;
          ConfigureAgentDomain(domain: string): Promise<ActionResult>;
          ReloadAgentSite(): Promise<ActionResult>;
          Login6606(username: string, password: string): Promise<LoginResult>;
          Login6606WithCaptcha(
            username: string,
            password: string,
            captcha: CaptchaPayload
          ): Promise<LoginResult>;
          Verify2FA6606(code: string): Promise<LoginResult>;
          LoginWithAccessToken(userID: number, accessToken: string): Promise<LoginResult>;
          StartBrowserAuth(): Promise<ActionResult>;
          TryAutoLogin(): Promise<AutoLoginResult>;
          SetRememberLogin(enabled: boolean): Promise<ActionResult>;
          Logout6606(): Promise<ActionResult>;
          FetchGroups6606(): Promise<GroupItem[]>;
          RefreshAccountBalance(): Promise<ActionResult>;
          SendRegisterEmailCode(email: string): Promise<ActionResult>;
          SendRegisterEmailCodeWithCaptcha(
            email: string,
            captcha: CaptchaPayload
          ): Promise<ActionResult>;
          RegisterAccount(
            username: string,
            password: string,
            email: string,
            verificationCode: string,
            affCode: string
          ): Promise<AutoProvisionResult>;
          RegisterAccountWithCaptcha(
            username: string,
            password: string,
            email: string,
            verificationCode: string,
            affCode: string,
            captcha: CaptchaPayload
          ): Promise<AutoProvisionResult>;
          GetTopUpInfo(): Promise<TopUpInfo>;
          PreviewHuifuAmount(amount: number): Promise<string>;
          CreateHuifuAlipayOrder(amount: number): Promise<HuifuOrder>;
          QueryHuifuOrder(tradeNo: string): Promise<HuifuQueryResult>;
          CloseHuifuOrder(tradeNo: string): Promise<void>;
          RedeemTopUpCode(code: string): Promise<ActionResult>;
          SetForceChineseUI(enabled: boolean): Promise<ActionResult>;
          AutoProvisionMissingKeys(): Promise<AutoProvisionResult>;
          AutoBindGroupKey(role: string, groupName: string): Promise<ActionResult>;
          SaveManualKey(role: string, rawKey: string, groupLabel: string): Promise<ActionResult>;
          ClearRoleKey(role: string): Promise<ActionResult>;
          SetRoute(route: string): Promise<ActionResult>;
          SetGuideDismissed(dismissed: boolean): Promise<ActionResult>;
          SetTourCompleted(done: boolean): Promise<ActionResult>;
          SetTourNeverShow(neverShow: boolean): Promise<ActionResult>;
          SetMinimizeOnClose(enabled: boolean): Promise<ActionResult>;
          SetAutoStart(enabled: boolean): Promise<ActionResult>;
          CheckAppUpdate(ignoreSkipped: boolean): Promise<UpdateCheckResult>;
          DownloadAndInstallAppUpdate(): Promise<ActionResult>;
          SkipAppUpdateVersion(version: string): Promise<ActionResult>;
          SetAutoCheckUpdate(enabled: boolean): Promise<ActionResult>;
          GetAnnouncement(): Promise<Announcement>;
          OpenNoticeLink(): Promise<void>;
          QuitApp(): Promise<void>;
          OpenExternalURL(rawURL: string): Promise<void>;
          SaveMediaPreferences(media: MediaSettings): Promise<ActionResult>;
          InstallMediaSkillNow(): Promise<ActionResult>;
          ScanInstalledCodex(): Promise<InstalledCodexItem[]>;
          UninstallCodex(deepClean: boolean): Promise<UninstallActionResult>;
          SaveBasicSettings(
            defaultChatModel: string,
            defaultReasoning: string,
            autoSync: boolean
          ): Promise<ActionResult>;
          SaveRootSettings(
            remoteCatalogURL: string,
            offlineDownloadURL: string,
            manifestURL: string
          ): Promise<ActionResult>;
          PickOfflinePackageFile(): Promise<string>;
          PickOutputDirectory(): Promise<string>;
          FetchCodexVersions(): Promise<CodexManifest>;
          CheckCodexUpdate(): Promise<CodexUpdateCheck>;
          DownloadCodexVersion(rawURL: string, filename: string): Promise<ActionResult>;
          DownloadAndOpenCodexInstaller(): Promise<ActionResult>;
          InstallCodexViaOfficialSource(): Promise<ActionResult>;
          OpenOfficialDownload(): Promise<void>;
          StopCodex(): Promise<ActionResult>;
          RestartCodex(): Promise<ActionResult>;
          SyncChatModelsNow(): Promise<ActionResult>;
          ApplyLockAndActivate(offlinePkgPath: string): Promise<ActionResult>;
          RepairUserMCP(): Promise<ActionResult>;
          UnlockSystemPolicy(): Promise<ActionResult>;
          LaunchCodex(): Promise<ActionResult>;
        };
      };
    };
  }
}

function backend() {
  const app = window.go?.main?.App;
  if (!app) {
    throw new Error("未连接到本地管家服务，请通过桌面程序打开。");
  }
  return app;
}

export const api = {
  getDashboard: () => backend().GetDashboard(),
  configureAgentDomain: (domain: string) => backend().ConfigureAgentDomain(domain),
  reloadAgentSite: () => backend().ReloadAgentSite(),
  login6606: (u: string, p: string) => backend().Login6606(u, p),
  login6606WithCaptcha: (u: string, p: string, captcha: CaptchaPayload) =>
    backend().Login6606WithCaptcha(u, p, captcha),
  verify2FA6606: (code: string) => backend().Verify2FA6606(code),
  loginWithAccessToken: (userID: number, accessToken: string) =>
    backend().LoginWithAccessToken(userID, accessToken),
  startBrowserAuth: () => backend().StartBrowserAuth(),
  tryAutoLogin: () => backend().TryAutoLogin(),
  setRememberLogin: (enabled: boolean) => backend().SetRememberLogin(enabled),
  logout6606: () => backend().Logout6606(),
  fetchGroups6606: () => backend().FetchGroups6606(),
  refreshAccountBalance: () => backend().RefreshAccountBalance(),
  sendRegisterEmailCode: (email: string) => backend().SendRegisterEmailCode(email),
  sendRegisterEmailCodeWithCaptcha: (email: string, captcha: CaptchaPayload) =>
    backend().SendRegisterEmailCodeWithCaptcha(email, captcha),
  registerAccount: (
    username: string,
    password: string,
    email: string,
    verificationCode: string,
    affCode: string
  ) => backend().RegisterAccount(username, password, email, verificationCode, affCode),
  registerAccountWithCaptcha: (
    username: string,
    password: string,
    email: string,
    verificationCode: string,
    affCode: string,
    captcha: CaptchaPayload
  ) => backend().RegisterAccountWithCaptcha(username, password, email, verificationCode, affCode, captcha),
  getTopUpInfo: () => backend().GetTopUpInfo(),
  previewHuifuAmount: (amount: number) => backend().PreviewHuifuAmount(amount),
  createHuifuAlipayOrder: (amount: number) => backend().CreateHuifuAlipayOrder(amount),
  queryHuifuOrder: (tradeNo: string) => backend().QueryHuifuOrder(tradeNo),
  closeHuifuOrder: (tradeNo: string) => backend().CloseHuifuOrder(tradeNo),
  redeemTopUpCode: (code: string) => backend().RedeemTopUpCode(code),
  setForceChineseUI: (enabled: boolean) => backend().SetForceChineseUI(enabled),
  autoProvisionMissingKeys: () => backend().AutoProvisionMissingKeys(),
  autoBindGroupKey: (role: string, groupName: string) => backend().AutoBindGroupKey(role, groupName),
  saveManualKey: (role: string, rawKey: string, label: string) => backend().SaveManualKey(role, rawKey, label),
  clearRoleKey: (role: string) => backend().ClearRoleKey(role),
  setRoute: (route: string) => backend().SetRoute(route),
  setGuideDismissed: (dismissed: boolean) => backend().SetGuideDismissed(dismissed),
  setTourCompleted: (done: boolean) => backend().SetTourCompleted(done),
  setTourNeverShow: (neverShow: boolean) => backend().SetTourNeverShow(neverShow),
  setMinimizeOnClose: (enabled: boolean) => backend().SetMinimizeOnClose(enabled),
  setAutoStart: (enabled: boolean) => backend().SetAutoStart(enabled),
  checkAppUpdate: (ignoreSkipped: boolean) => backend().CheckAppUpdate(ignoreSkipped),
  downloadAndInstallAppUpdate: () => backend().DownloadAndInstallAppUpdate(),
  skipAppUpdateVersion: (version: string) => backend().SkipAppUpdateVersion(version),
  setAutoCheckUpdate: (enabled: boolean) => backend().SetAutoCheckUpdate(enabled),
  getAnnouncement: () => backend().GetAnnouncement(),
  openNoticeLink: () => backend().OpenNoticeLink(),
  quitApp: () => backend().QuitApp(),
  openExternalURL: (url: string) => backend().OpenExternalURL(url),
  saveMediaPreferences: (media: MediaSettings) => backend().SaveMediaPreferences(media),
  installMediaSkillNow: () => backend().InstallMediaSkillNow(),
  scanInstalledCodex: () => backend().ScanInstalledCodex(),
  uninstallCodex: (deepClean: boolean) => backend().UninstallCodex(deepClean),
  saveBasicSettings: (defaultChatModel: string, defaultReasoning: string, autoSync: boolean) =>
    backend().SaveBasicSettings(defaultChatModel, defaultReasoning, autoSync),
  saveRootSettings: (remoteCatalogURL: string, offlineDownloadURL: string, manifestURL: string) =>
    backend().SaveRootSettings(remoteCatalogURL, offlineDownloadURL, manifestURL),
  pickOfflinePackageFile: () => backend().PickOfflinePackageFile(),
  pickOutputDirectory: () => backend().PickOutputDirectory(),
  fetchCodexVersions: () => backend().FetchCodexVersions(),
  checkCodexUpdate: () => backend().CheckCodexUpdate(),
  downloadCodexVersion: (url: string, filename: string) => backend().DownloadCodexVersion(url, filename),
  downloadAndOpenCodexInstaller: () => backend().DownloadAndOpenCodexInstaller(),
  installCodexViaOfficialSource: () => backend().InstallCodexViaOfficialSource(),
  openOfficialDownload: () => backend().OpenOfficialDownload(),
  stopCodex: () => backend().StopCodex(),
  restartCodex: () => backend().RestartCodex(),
  syncChatModelsNow: () => backend().SyncChatModelsNow(),
  applyLockAndActivate: (path: string) => backend().ApplyLockAndActivate(path),
  repairUserMCP: () => backend().RepairUserMCP(),
  unlockSystemPolicy: () => backend().UnlockSystemPolicy(),
  launchCodex: () => backend().LaunchCodex(),
  onDownloadProgress: (cb: (p: DownloadProgress) => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn("codex:download-progress", cb);
    }
    return () => {};
  },
  onAppUpdateProgress: (cb: (p: UpdateProgress) => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn("app:update-progress", cb);
    }
    return () => {};
  },
  onSiteProfileUpdated: (cb: (d: DashboardState) => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn("site:profile-updated", cb);
    }
    return () => {};
  },
  onBrowserAuthDone: (cb: (res: AutoLoginResult) => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn("auth:browser-done", cb);
    }
    return () => {};
  },
};
