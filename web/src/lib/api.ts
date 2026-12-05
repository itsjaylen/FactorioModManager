import type {
  BisectStatusResponse,
  DepGraphResponse,
  DiagnoseReport,
  DiffReport,
  FactorioSaveOption,
  JobState,
  OverviewResponse,
  PackDetailResponse,
  PackLogContentResponse,
  PackLogInfo,
  PackManifest,
  PortalModDetailResponse,
  PortalModSummary,
  SaveDetail,
  ShortcutResult,
  UpdateStatus,
  WebSettings,
  WhyResponse,
} from './types';

interface WailsDesktopAPI {
  APIRequest?: (
    method: string,
    urlPath: string,
    bodyJSON: string
  ) => Promise<{ status: number; body: string }>;
}

async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
  const desktopApp = (window as unknown as { go?: { main?: { DesktopApp?: WailsDesktopAPI } } })
    .go?.main?.DesktopApp;

  if (desktopApp?.APIRequest) {
    const payload = body !== undefined ? JSON.stringify(body) : '';
    const res = await desktopApp.APIRequest(method, url, payload);
    const data = res.body ? JSON.parse(res.body) : {};
    if (res.status < 200 || res.status >= 300) {
      throw new Error((data as { error?: string }).error || `HTTP ${res.status}`);
    }
    return data as T;
  }

  const init: RequestInit = { method, headers: {} };
  if (body !== undefined) {
    (init.headers as Record<string, string>)['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }
  const res = await fetch(url, init);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error((data as { error?: string }).error || `HTTP ${res.status}`);
  }
  return data as T;
}

export const api = {
  overview: () => request<OverviewResponse>('GET', '/api/overview'),

  createPack: (payload: {
    name: string;
    factorio_version: string;
    description: string;
    space_age: boolean;
    isolated_saves: boolean;
  }) => request<PackManifest>('POST', '/api/packs', payload),

  getPack: (id: string) => request<PackDetailResponse>('GET', `/api/packs/${encodeURIComponent(id)}`),
  deletePack: (id: string) => request<{ deleted: string }>('DELETE', `/api/packs/${encodeURIComponent(id)}`),
  activatePack: (id: string) => request<{ active_pack: string }>('POST', `/api/packs/${encodeURIComponent(id)}/activate`),
  launchPack: (id: string, via?: string, loadGame?: string) => {
    const body: Record<string, string> = {};
    if (via) body.via = via;
    if (loadGame) body.load_game = loadGame;
    return request<{ pid: number; via?: string }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/launch`,
      Object.keys(body).length > 0 ? body : undefined
    );
  },
  killPack: (id: string) =>
    request<{ killed: string }>('POST', `/api/packs/${encodeURIComponent(id)}/kill`),
  createShortcut: (id: string, target: 'applications' | 'desktop' = 'applications') =>
    request<ShortcutResult>('POST', `/api/packs/${encodeURIComponent(id)}/shortcut`, { target }),
  inspectPackSaves: (id: string) =>
    request<{ saves: SaveDetail[]; saves_dir: string; isolated_saves: boolean }>(
      'GET',
      `/api/packs/${encodeURIComponent(id)}/saves`
    ),
  backupPackSave: (id: string, name: string) =>
    request<{ backup_path: string; backup_name: string }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/saves/backup`,
      { name }
    ),
  deletePackSave: (id: string, name: string) =>
    request<{ deleted: string }>('POST', `/api/packs/${encodeURIComponent(id)}/saves/delete`, { name }),
  clonePack: (id: string, name: string) =>
    request<{ started: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/clone`, { name }),
  setIsolatedSaves: (id: string, enabled: boolean) =>
    request<{ isolated_saves: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/isolated-saves`, { enabled }),
  setPackIcon: (id: string, data_url: string) =>
    request<{ has_icon: boolean; icon_updated_at: number }>('POST', `/api/packs/${encodeURIComponent(id)}/icon`, {
      data_url,
    }),
  deletePackIcon: (id: string) =>
    request<{ has_icon: boolean }>('DELETE', `/api/packs/${encodeURIComponent(id)}/icon`),
  updatePackMeta: (
    id: string,
    payload: {
      group?: string;
      notes?: string;
      description?: string;
      factorio_version?: string;
      factorio_binary?: string;
      launch_wrapper?: string;
      launch_args?: string;
    }
  ) =>
    request<{
      id: string;
      group: string;
      notes: string;
      description: string;
      factorio_version: string;
      factorio_binary: string;
      launch_wrapper: string;
      launch_args: string;
    }>('POST', `/api/packs/${encodeURIComponent(id)}/meta`, payload),
  listPackLogs: (id: string) =>
    request<{ logs: PackLogInfo[]; logs_dir: string }>('GET', `/api/packs/${encodeURIComponent(id)}/logs`),
  readPackLog: (id: string, file?: string) => {
    const q = file ? `?file=${encodeURIComponent(file)}` : '';
    return request<PackLogContentResponse>('GET', `/api/packs/${encodeURIComponent(id)}/logs/content${q}`);
  },
  clearPackLogs: (id: string) =>
    request<{ removed: number }>('DELETE', `/api/packs/${encodeURIComponent(id)}/logs`),
  openPackFolder: (id: string, target: 'pack' | 'mods' | 'logs' | 'saves' = 'pack') =>
    request<{ opened: string }>('POST', `/api/packs/${encodeURIComponent(id)}/open-folder`, { target }),
  openGlobalFolder: (target: 'data' | 'pool' | 'packs' | 'factorio' | 'thumbnails') =>
    request<{ opened: string }>('POST', '/api/open-folder', { target }),
  exportPack: (
    id: string,
    payload: { format: 'json' | 'bundle'; include_local?: boolean; out_path?: string }
  ) =>
    request<{ path: string; filename: string; size: number; format: string }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/export`,
      payload
    ),
  importPack: (payload: {
    mode: 'file' | 'dir';
    src_path?: string;
    file_name?: string;
    file_base64?: string;
    pack_name?: string;
    factorio_version?: string;
    download_portal?: boolean;
  }) => request<{ started: boolean }>('POST', '/api/packs/import', payload),
  listFactorioSaves: (packId?: string) => {
    const q = packId ? `?pack=${encodeURIComponent(packId)}` : '';
    return request<{ saves: FactorioSaveOption[] }>('GET', `/api/factorio/saves${q}`);
  },
  syncSave: (
    id: string,
    payload: {
      save_path?: string;
      file_name?: string;
      file_base64?: string;
      exact_versions?: boolean;
      download_missing?: boolean;
      pin_matched?: boolean;
    }
  ) => request<{ started: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/sync-save`, payload),
  bisectStatus: (id: string) =>
    request<BisectStatusResponse>('GET', `/api/packs/${encodeURIComponent(id)}/bisect`),
  bisectStart: (id: string, keep_mods?: string[]) =>
    request<BisectStatusResponse>('POST', `/api/packs/${encodeURIComponent(id)}/bisect/start`, {
      keep_mods: keep_mods || [],
    }),
  bisectStep: (id: string, verdict: 'good' | 'bad') =>
    request<BisectStatusResponse>('POST', `/api/packs/${encodeURIComponent(id)}/bisect/step`, { verdict }),
  bisectReset: (id: string) =>
    request<{ active: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/bisect/reset`),
  diffPacks: (leftId: string, rightId: string) =>
    request<DiffReport>(
      'GET',
      `/api/packs/${encodeURIComponent(leftId)}/diff/${encodeURIComponent(rightId)}`
    ),

  fixDeps: (id: string) => request<{ started: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/fix-deps`),
  checkUpdates: (id: string) =>
    request<{ statuses: UpdateStatus[] }>('GET', `/api/packs/${encodeURIComponent(id)}/updates`),
  applyUpdates: (id: string) =>
    request<{ started: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/updates/apply`),
  diagnose: (id: string) => request<DiagnoseReport>('GET', `/api/packs/${encodeURIComponent(id)}/diagnose`),
  depGraph: (id: string) => request<DepGraphResponse>('GET', `/api/packs/${encodeURIComponent(id)}/depgraph`),

  installMods: (id: string, mods: string[], noDeps = false) =>
    request<{ started: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/mods/install`, {
      mods,
      no_deps: noDeps,
    }),
  addLocalMod: (
    id: string,
    payload: { path?: string; symlink?: boolean; file_name?: string; file_base64?: string }
  ) => request<{ mod: { name: string; version: string } }>('POST', `/api/packs/${encodeURIComponent(id)}/mods/local`, payload),
  bulkMods: (id: string, action: 'enable' | 'disable' | 'pin' | 'unpin' | 'remove', mods: string[]) =>
    request<{ action: string; changed: string[] }>('POST', `/api/packs/${encodeURIComponent(id)}/mods/bulk`, {
      action,
      mods,
    }),
  toggleMod: (id: string, mod: string, cascade = false) =>
    request<{ enabled: boolean; cascade?: { Requested?: string[]; CascadeDependents?: string[]; OrphanedLibs?: string[] } }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/mods/${encodeURIComponent(mod)}/toggle`,
      cascade ? { cascade: true, with_orphans: true } : {}
    ),
  pinMod: (id: string, mod: string) =>
    request<{ mod: string; pinned: boolean }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/mods/${encodeURIComponent(mod)}/pin`
    ),
  removeMod: (id: string, mod: string) =>
    request<{ removed: string }>(
      'DELETE',
      `/api/packs/${encodeURIComponent(id)}/mods/${encodeURIComponent(mod)}`
    ),
  whyMod: (id: string, mod: string) =>
    request<WhyResponse>('GET', `/api/packs/${encodeURIComponent(id)}/mods/${encodeURIComponent(mod)}/why`),
  rollbackMod: (id: string, mod: string, version: string) =>
    request<{ mod: string; from: string; to: string }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/mods/${encodeURIComponent(mod)}/rollback`,
      { version }
    ),
  pruneOrphans: (id: string, remove = false) =>
    request<{ orphans: string[] }>('POST', `/api/packs/${encodeURIComponent(id)}/mods/prune-orphans`, { remove }),

  createSnapshot: (id: string, label: string) =>
    request<{ started: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/snapshots`, { label }),
  restoreSnapshot: (id: string, snap: string) =>
    request<{ started: boolean }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/snapshots/${encodeURIComponent(snap)}/restore`
    ),
  diffSnapshot: (id: string, snap: string) =>
    request<DiffReport>('GET', `/api/packs/${encodeURIComponent(id)}/snapshots/${encodeURIComponent(snap)}/diff`),
  deleteSnapshot: (id: string, snap: string) =>
    request<{ deleted: string }>(
      'DELETE',
      `/api/packs/${encodeURIComponent(id)}/snapshots/${encodeURIComponent(snap)}`
    ),

  savePreset: (id: string, name: string, description: string) =>
    request<unknown>('POST', `/api/packs/${encodeURIComponent(id)}/presets`, { name, description }),
  applyPreset: (id: string, name: string) =>
    request<{ enabled: string[]; disabled: string[] }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/presets/${encodeURIComponent(name)}/apply`
    ),
  deletePreset: (id: string, name: string) =>
    request<{ deleted: string }>(
      'DELETE',
      `/api/packs/${encodeURIComponent(id)}/presets/${encodeURIComponent(name)}`
    ),

  setSetting: (id: string, scope: string, name: string, value: string, type: string) =>
    request<{ saved: string }>('POST', `/api/packs/${encodeURIComponent(id)}/settings`, {
      scope,
      name,
      value,
      type,
    }),
  deleteSetting: (id: string, scope: string, name: string) =>
    request<{ deleted: string }>('DELETE', `/api/packs/${encodeURIComponent(id)}/settings`, { scope, name }),

  portalSearch: (opts: { q?: string; sort?: string; version?: string; category?: string; tag?: string }) => {
    const params = new URLSearchParams();
    if (opts.q) params.set('q', opts.q);
    if (opts.sort) params.set('sort', opts.sort);
    if (opts.version) params.set('version', opts.version);
    if (opts.category) params.set('category', opts.category);
    if (opts.tag) params.set('tag', opts.tag);
    return request<{ mods: PortalModSummary[]; total: number }>('GET', `/api/portal/search?${params.toString()}`);
  },
  portalSync: (version: string) =>
    request<{ started: boolean }>('POST', '/api/portal/sync', { version, force: true }),
  portalModDetail: (mod: string, opts?: { cacheOnly?: boolean; refresh?: boolean }) => {
    const params = new URLSearchParams();
    if (opts?.cacheOnly) params.set('cache_only', 'true');
    if (opts?.refresh) params.set('refresh', 'true');
    const qs = params.toString() ? `?${params.toString()}` : '';
    return request<PortalModDetailResponse>('GET', `/api/portal/mods/${encodeURIComponent(mod)}${qs}`);
  },

  clearThumbnails: () => request<{ removed: number; freed_bytes: number }>('POST', '/api/thumbnails/clear'),
  clearAPICache: () => request<{ cleared: boolean }>('POST', '/api/cache/clear'),
  prefetchThumbnails: (id: string) =>
    request<{ started: boolean; total?: number; message?: string }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/thumbnails/prefetch`
    ),
  updateWebConfig: (payload: {
    launch_wrapper?: string;
    auto_sync_catalog?: boolean;
    auto_sync_interval_hours?: number;
    cache_ttl_hours?: number;
    cache_thumbnails?: boolean;
    show_thumbnails?: boolean;
    thumbnail_cache_mb?: number;
    compact?: boolean;
    ui_scale?: number;
    theme?: string;
    theme_colors?: Record<string, string>;
    desktop_width?: number;
    desktop_height?: number;
    desktop_start_state?: string;
    desktop_frameless?: boolean;
    disable_dmabuf_renderer?: boolean;
    clear_wayland_hints?: boolean;
    debug_inspector?: boolean;
  }) => request<Partial<WebSettings>>('POST', '/api/config/web', payload),
  saveTheme: (theme: string, theme_colors: Record<string, string>) =>
    request<{ theme: string; theme_colors?: Record<string, string> }>('POST', '/api/config/theme', {
      theme,
      theme_colors,
    }),

  optimizePool: () => request<{ started: boolean }>('POST', '/api/pool/optimize'),
  prunePool: (force = false) => request<{ started: boolean }>('POST', '/api/pool/prune', { force }),
};

export function packIconUrl(packId: string | undefined | null, updatedAt?: number): string {
  if (!packId) return '';
  const q = updatedAt ? `?v=${updatedAt}` : '';
  return `/api/packs/${encodeURIComponent(packId)}/icon${q}`;
}

export function thumbnailUrl(relPath: string | undefined, webCfg: WebSettings | undefined): string {
  if (!relPath || relPath === '/assets/.thumb.png') return '';
  if (webCfg?.show_thumbnails === false) return '';
  if (webCfg?.cache_thumbnails === false) {
    return `https://assets-mod.factorio.com${relPath}`;
  }
  return `/api/portal/thumbnail?path=${encodeURIComponent(relPath)}`;
}

export function modThumbnailUrl(
  modName: string,
  packId: string | null | undefined,
  relPath: string | undefined,
  webCfg: WebSettings | undefined,
  isBuiltin = false
): string {
  if (!modName || isBuiltin || webCfg?.show_thumbnails === false) return '';
  if (relPath && relPath !== '/assets/.thumb.png') {
    return thumbnailUrl(relPath, webCfg);
  }
  const qs = packId ? `?pack=${encodeURIComponent(packId)}` : '';
  return `/api/mods/${encodeURIComponent(modName)}/thumbnail${qs}`;
}

interface WailsRuntime {
  EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => () => void;
}

export function subscribeEvents(onJob: (job: JobState) => void): () => void {
  const wailsRT = (window as unknown as { runtime?: WailsRuntime }).runtime;
  if (wailsRT?.EventsOn) {
    return wailsRT.EventsOn('fmm:job', (data: unknown) => {
      if (data && typeof data === 'object') {
        onJob(data as JobState);
      }
    });
  }

  let closed = false;
  let es: EventSource | null = null;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;

  const connect = () => {
    if (closed) return;
    es = new EventSource('/api/events');
    es.onmessage = (ev) => {
      try {
        onJob(JSON.parse(ev.data) as JobState);
      } catch {
        // ignore malformed keepalive
      }
    };
    es.onerror = () => {
      es?.close();
      if (!closed) {
        retryTimer = setTimeout(connect, 3000);
      }
    };
  };

  connect();
  return () => {
    closed = true;
    es?.close();
    if (retryTimer) clearTimeout(retryTimer);
  };
}
