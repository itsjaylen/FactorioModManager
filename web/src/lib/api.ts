import type {
  DepGraphResponse,
  DiagnoseReport,
  DiffReport,
  JobState,
  OverviewResponse,
  PackDetailResponse,
  PackManifest,
  PortalModDetailResponse,
  PortalModSummary,
  UpdateStatus,
  WebSettings,
  WhyResponse,
} from './types';

async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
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
  launchPack: (id: string) => request<{ pid: number }>('POST', `/api/packs/${encodeURIComponent(id)}/launch`),
  clonePack: (id: string, name: string) =>
    request<{ started: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/clone`, { name }),
  setIsolatedSaves: (id: string, enabled: boolean) =>
    request<{ isolated_saves: boolean }>('POST', `/api/packs/${encodeURIComponent(id)}/isolated-saves`, { enabled }),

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

  portalSearch: (opts: { q?: string; sort?: string; version?: string; category?: string }) => {
    const params = new URLSearchParams();
    if (opts.q) params.set('q', opts.q);
    if (opts.sort) params.set('sort', opts.sort);
    if (opts.version) params.set('version', opts.version);
    if (opts.category) params.set('category', opts.category);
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
  prefetchThumbnails: (id: string) =>
    request<{ started: boolean; total?: number; message?: string }>(
      'POST',
      `/api/packs/${encodeURIComponent(id)}/thumbnails/prefetch`
    ),
  updateWebConfig: (payload: Partial<Pick<WebSettings, 'cache_thumbnails' | 'show_thumbnails' | 'thumbnail_cache_mb'>>) =>
    request<Partial<WebSettings>>('POST', '/api/config/web', payload),

  optimizePool: () => request<{ started: boolean }>('POST', '/api/pool/optimize'),
  prunePool: (force = false) => request<{ started: boolean }>('POST', '/api/pool/prune', { force }),
};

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

export function subscribeEvents(onJob: (job: JobState) => void): () => void {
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
