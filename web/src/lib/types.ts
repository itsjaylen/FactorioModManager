export type NavSection = 'instances' | 'edit' | 'portal' | 'pool' | 'config';
export type PackTab = 'mods' | 'saves' | 'logs' | 'notes' | 'options' | 'deps' | 'snaps' | 'settings' | 'health';
export type ToastLevel = 'info' | 'success' | 'warn' | 'error';

export interface JobState {
  busy: boolean;
  label: string;
  done: number;
  total: number;
  item: string;
  message: string;
  level: ToastLevel;
  seq: number;
}

export interface PackSummary {
  ID: string;
  Name: string;
  Description: string;
  Group?: string;
  FactorioVersion: string;
  Dir: string;
  ModsDir: string;
  TotalMods: number;
  EnabledMods: number;
  LocalMods: number;
  HasSettings: boolean;
  SettingsSize: number;
  HasIcon?: boolean;
  IconUpdatedAt?: number;
  IsolatedSaves: boolean;
  IsActive: boolean;
  FactorioBinary?: string;
  LastPlayed?: string;
  PlaytimeSeconds?: number;
  Running?: boolean;
  RunningPID?: number;
  UpdatedAt: string;
}

export interface RunningInstance {
  pack_id: string;
  pid: number;
  started_at: string;
  via: string;
  log_path?: string;
}

export interface PoolStats {
  Dir: string;
  Count: number;
  ColdCount: number;
  RetainedCount: number;
  OptimizedCount: number;
  TotalBytes: number;
  BlobBytes: number;
  SavedBytes: number;
}

export interface CacheStats {
  CatalogCount: number;
  DetailCount: number;
  NotFoundCount: number;
  LastCatalogSync: string;
  CatalogVersion: string;
}

export interface ThumbnailCacheStats {
  dir: string;
  count: number;
  bytes: number;
}

export interface WebSettings {
  addr: string;
  open_browser: boolean;
  cache_thumbnails: boolean;
  show_thumbnails: boolean;
  thumbnail_cache_mb: number;
  compact: boolean;
  ui_scale: number;
  theme?: string;
  theme_colors?: Record<string, string>;
  nix_managed: boolean;
}

export interface DesktopSettings {
  width: number;
  height: number;
  start_state: 'normal' | 'maximised' | 'fullscreen';
  frameless: boolean;
  disable_dmabuf_renderer: boolean;
  clear_wayland_hints: boolean;
  debug_inspector: boolean;
}

export interface FullConfigSummary {
  config_path: string;
  state_path: string;
  data_dir: string;
  factorio_data_dir: string;
  factorio_binary: string;
  launch_wrapper?: string;
  factorio_version: string;
  cache_ttl_hours: number;
  auto_sync_catalog: boolean;
  auto_sync_interval_hours: number;
  link_mode: string;
  concurrency: number;
  auto_backup_on_activate: boolean;
  auto_sync_settings_back: boolean;
  default_space_age: boolean;
  default_isolated_saves: boolean;
  default_portal_sort: string;
  auto_resolve_deps: boolean;
  nix_managed: boolean;
  retention: {
    enabled: boolean;
    days: number;
    max_versions_per_mod: number;
    max_snapshots: number;
    auto_snapshot_on_update: boolean;
    auto_prune: boolean;
  };
  compression: {
    enabled: boolean;
    mode: string;
    level: number;
    min_size_mb: number;
    min_savings_percent: number;
    auto_optimize_on_ingest: boolean;
    cold_dedup: boolean;
    auto_cold_dedup: boolean;
  };
}

export interface OverviewResponse {
  active_pack: string;
  factorio_version: string;
  factorio_running: boolean;
  factorio_pid: number;
  running_packs?: Record<string, RunningInstance>;
  username: string;
  credentials_src: string;
  link_mode: string;
  compression_mode: string;
  compression_level: number;
  oxipng_available: boolean;
  oxipng_path: string;
  cold_dedup: boolean;
  web: WebSettings;
  desktop: DesktopSettings;
  config: FullConfigSummary;
  thumbnails: ThumbnailCacheStats;
  packs: PackSummary[];
  pool: PoolStats;
  cache: CacheStats;
  job: JobState;
}

export interface PackManifest {
  id: string;
  name: string;
  description?: string;
  group?: string;
  notes?: string;
  icon_file?: string;
  factorio_binary?: string;
  launch_wrapper?: string;
  launch_args?: string;
  factorio_version: string;
  isolated_saves?: boolean;
  last_played?: string;
  playtime_seconds?: number;
  created_at: string;
  updated_at: string;
}

export interface SaveCompat {
  parsed: boolean;
  parse_error?: string;
  factorio_version?: string;
  save_mod_count: number;
  compatible: boolean;
  missing?: string[];
  disabled?: string[];
  extra?: string[];
  version_mismatch?: string[];
}

export interface SaveDetail {
  name: string;
  path: string;
  source: 'isolated' | 'global';
  size: number;
  mod_time: string;
  compat: SaveCompat;
}

export interface ShortcutResult {
  path: string;
  target: string;
  platform: string;
}

export interface FactorioSaveOption {
  name: string;
  path: string;
  source: 'global' | 'isolated';
  size: number;
  mod_time: string;
}

export interface BisectState {
  pack_id: string;
  snapshot_id?: string;
  started_at: string;
  step: number;
  original_enabled: string[];
  keep_mods?: string[];
  suspects: string[];
  current_testing: string[];
  found_culprit?: string;
}

export interface BisectStatusResponse {
  active: boolean;
  state: BisectState | null;
  steps_remaining: number;
}

export interface PackLogInfo {
  id: string;
  name: string;
  source: 'pack' | 'instance' | 'global';
  path: string;
  size: number;
  mod_time: string;
}

export interface PackLogContentResponse {
  log: PackLogInfo;
  content: string;
  truncated: boolean;
}

export interface ModView {
  name: string;
  title?: string;
  author?: string;
  version?: string;
  factorio_version?: string;
  enabled: boolean;
  source: 'builtin' | 'portal' | 'local';
  file_name?: string;
  is_dir?: boolean;
  dependencies?: string[];
  missing_file?: boolean;
  pinned?: boolean;
  role: string;
  required_by_count: number;
  deps_count: number;
  thumbnail?: string;
  summary?: string;
  category?: string;
}

export interface HealthIssue {
  severity: 'error' | 'warning';
  kind: string;
  mod: string;
  target: string;
  constraint?: string;
  message: string;
}

export interface Snapshot {
  id: string;
  pack_id: string;
  label?: string;
  created_at: string;
  factorio_version: string;
  mod_count: number;
  enabled_count: number;
  has_settings: boolean;
  cow_files: number;
  regular_files: number;
}

export interface ModPreset {
  name: string;
  description?: string;
  updated_at: string;
  enabled: Record<string, boolean>;
}

export interface SettingEntry {
  scope: string;
  name: string;
  type: string;
  value: string;
  raw_value: unknown;
}

export interface SaveInfo {
  Name: string;
  Path: string;
  Size: number;
  ModTime: string;
}

export interface PackDetailResponse {
  manifest: PackManifest;
  is_active: boolean;
  running?: RunningInstance | null;
  has_icon?: boolean;
  icon_updated_at?: number;
  mods: ModView[];
  warnings?: string[];
  health: { issues: HealthIssue[] | null };
  dep_summary: {
    enabled: number;
    roots: number;
    standalone: number;
    stray: number;
    shared: number;
  };
  stray_libs: string[] | null;
  snapshots: Snapshot[] | null;
  presets: ModPreset[] | null;
  settings: SettingEntry[] | null;
  settings_version: string;
  isolated_saves: boolean;
  saves: SaveInfo[] | null;
}

export interface PortalRelease {
  version: string;
  released_at: string;
  file_name: string;
  info_json: {
    factorio_version: string;
    dependencies?: string[];
  };
}

export interface PortalModSummary {
  name: string;
  title: string;
  owner: string;
  summary: string;
  downloads_count: number;
  category: string;
  score: number;
  thumbnail?: string;
  latest_release?: PortalRelease;
}

export interface PortalModFull extends PortalModSummary {
  description?: string;
  changelog?: string;
  created_at?: string;
  updated_at?: string;
  source_url?: string;
  homepage?: string;
  github_path?: string;
  tags?: string[];
  license?: { name: string; title: string; url?: string };
  releases?: PortalRelease[];
}

export interface PortalModDetailResponse {
  mod: PortalModFull;
  cached: boolean;
  is_full: boolean;
  cached_at?: string;
}

export interface WhyResponse {
  why: {
    Mod: ModView;
    DependsOn: Array<{ Target: string; Raw: string; Optional: boolean }> | null;
    RequiredBy: string[] | null;
    OptionalBy: string[] | null;
    Chains: string[][] | null;
    IsRoot: boolean;
  };
  rollback: Array<{
    ModName: string;
    Version: string;
    FileName: string;
    ReplacedAt: string;
    RetainUntil: string;
    FromHistory: boolean;
  }> | null;
}

export interface UpdateStatus {
  ModName: string;
  Source: string;
  CurrentVersion: string;
  LatestVersion: string;
  HasUpdate: boolean;
  Pinned: boolean;
  Status: string;
  Message: string;
  Changelog: string;
}

export interface DiffReport {
  LeftLabel: string;
  RightLabel: string;
  ModDiffs: Array<{
    Name: string;
    Kind: string;
    LeftVersion: string;
    RightVersion: string;
    LeftEnabled: boolean;
    RightEnabled: boolean;
    LeftPinned: boolean;
    RightPinned: boolean;
  }> | null;
  SettingDiffs: Array<{
    Scope: string;
    Name: string;
    Kind: string;
    LeftValue: string;
    RightValue: string;
    TypeName: string;
  }> | null;
}

export interface DiagnoseReport {
  PackID: string;
  LogPath: string;
  FactorioHeader: string;
  CleanShutdown: boolean;
  ErrorSummary: string;
  ErrorLines: string[] | null;
  ModsToDisable: string[] | null;
  ImplicatedMods: Array<{
    Name: string;
    Version: string;
    Source: string;
    Enabled: boolean;
    InPack: boolean;
    CanRollback: boolean;
    RollbackVer: string;
    RequiredBy: string[] | null;
    Evidence: string[] | null;
  }> | null;
  Suggestions: string[] | null;
}

export interface DepGraphNode {
  id: string;
  title: string;
  version: string;
  role: string;
  pinned: boolean;
  reqBy: string[] | null;
  optBy: string[] | null;
  deps: string[] | null;
  optDeps: string[] | null;
}

export interface DepGraphEdge {
  from: string;
  to: string;
  optional?: boolean;
}

export interface DepGraphResponse {
  pack: string;
  nodes: DepGraphNode[];
  edges: DepGraphEdge[] | null;
}
