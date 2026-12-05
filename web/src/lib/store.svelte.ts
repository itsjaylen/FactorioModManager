import { api, subscribeEvents } from './api';
import type {
  DiffReport,
  JobState,
  ModView,
  NavSection,
  OverviewResponse,
  PackDetailResponse,
  PackTab,
  PortalModSummary,
  ToastLevel,
  UpdateStatus,
} from './types';

export interface ToastItem {
  id: number;
  message: string;
  level: ToastLevel;
}

export interface InspectorTarget {
  modName: string;
  source: 'installed' | 'portal';
  installedMod?: ModView;
  portalSummary?: PortalModSummary;
}

export type ActiveModal =
  | null
  | { type: 'create-pack' }
  | { type: 'create-snapshot' }
  | { type: 'clone-pack' }
  | { type: 'change-group' }
  | { type: 'export-pack' }
  | { type: 'sync-save' }
  | { type: 'pack-diff'; otherPackId: string; loading: boolean; report?: DiffReport; error?: string }
  | { type: 'save-preset' }
  | { type: 'updates'; loading: boolean; statuses: UpdateStatus[]; error?: string }
  | { type: 'snapshot-diff'; snapId: string; loading: boolean; report?: DiffReport; error?: string }
  | { type: 'add-setting' };

class AppStore {
  overview = $state<OverviewResponse | null>(null);
  selectedPackId = $state<string | null>(null);
  pack = $state<PackDetailResponse | null>(null);
  loadingPack = $state(false);

  section = $state<NavSection>('instances');
  packTab = $state<PackTab>('mods');
  inspector = $state<InspectorTarget | null>(null);
  modal = $state<ActiveModal>(null);
  themeOverride = $state<{ theme: string; colors: Record<string, string> } | null>(null);

  job = $state<JobState>({
    busy: false,
    label: '',
    done: 0,
    total: 0,
    item: '',
    message: '',
    level: 'info',
    seq: 0,
  });

  toasts = $state<ToastItem[]>([]);
  private nextToastId = 1;
  private lastBusy = false;

  notify(message: string, level: ToastLevel = 'info') {
    const id = this.nextToastId++;
    this.toasts = [...this.toasts, { id, message, level }];
    setTimeout(() => {
      this.toasts = this.toasts.filter((t) => t.id !== id);
    }, 4400);
  }

  dismissToast(id: number) {
    this.toasts = this.toasts.filter((t) => t.id !== id);
  }

  startSSE(): () => void {
    return subscribeEvents((nextJob) => {
      this.job = nextJob;
      if (nextJob.busy) {
        this.lastBusy = true;
      } else if (this.lastBusy) {
        this.lastBusy = false;
        if (nextJob.message) {
          this.notify(nextJob.message, nextJob.level || 'info');
        }
        void this.refreshAll();
      }
    });
  }

  async refreshOverview() {
    try {
      const ov = await api.overview();
      this.overview = ov;
      const packs = ov.packs || [];
      if (!this.selectedPackId || !packs.some((p) => p.ID === this.selectedPackId)) {
        if (ov.active_pack && packs.some((p) => p.ID === ov.active_pack)) {
          this.selectedPackId = ov.active_pack;
        } else {
          this.selectedPackId = packs[0]?.ID ?? null;
        }
      }
    } catch (e) {
      this.notify(`Overview failed: ${(e as Error).message}`, 'error');
    }
  }

  async refreshPack() {
    if (!this.selectedPackId) {
      this.pack = null;
      return;
    }
    this.loadingPack = true;
    try {
      const data = await api.getPack(this.selectedPackId);
      this.pack = data;
      // Keep inspector synced with latest installedMod metadata if open
      if (this.inspector) {
        const updated = (data.mods || []).find((m) => m.name === this.inspector!.modName);
        this.inspector = {
          ...this.inspector,
          installedMod: updated,
        };
      }
    } catch (e) {
      this.notify(`Load pack failed: ${(e as Error).message}`, 'error');
    } finally {
      this.loadingPack = false;
    }
  }

  async refreshAll() {
    await this.refreshOverview();
    await this.refreshPack();
  }

  async highlightPack(id: string) {
    this.selectedPackId = id;
    await this.refreshPack();
  }

  async openPackEditor(id: string, tab: PackTab = 'mods') {
    this.selectedPackId = id;
    this.packTab = tab;
    this.section = 'edit';
    this.inspector = null;
    await this.refreshPack();
  }

  async selectPack(id: string) {
    await this.openPackEditor(id, 'mods');
  }

  inspectInstalled(mod: ModView) {
    this.inspector = {
      modName: mod.name,
      source: 'installed',
      installedMod: mod,
    };
  }

  inspectPortal(mod: PortalModSummary) {
    const installedMod = (this.pack?.mods || []).find((m) => m.name === mod.name);
    this.inspector = {
      modName: mod.name,
      source: 'portal',
      portalSummary: mod,
      installedMod,
    };
  }

  inspectByName(modName: string) {
    const installedMod = (this.pack?.mods || []).find((m) => m.name === modName);
    this.inspector = {
      modName,
      source: installedMod ? 'installed' : 'portal',
      installedMod,
    };
  }

  closeInspector() {
    this.inspector = null;
  }

  async openUpdatesModal() {
    if (!this.selectedPackId) return;
    this.modal = { type: 'updates', loading: true, statuses: [] };
    try {
      const res = await api.checkUpdates(this.selectedPackId);
      this.modal = { type: 'updates', loading: false, statuses: res.statuses || [] };
    } catch (e) {
      this.modal = { type: 'updates', loading: false, statuses: [], error: (e as Error).message };
    }
  }

  async openSnapshotDiffModal(snapId: string) {
    if (!this.selectedPackId) return;
    this.modal = { type: 'snapshot-diff', snapId, loading: true };
    try {
      const report = await api.diffSnapshot(this.selectedPackId, snapId);
      this.modal = { type: 'snapshot-diff', snapId, loading: false, report };
    } catch (e) {
      this.modal = { type: 'snapshot-diff', snapId, loading: false, error: (e as Error).message };
    }
  }

  async openPackDiffModal(otherPackId?: string) {
    if (!this.selectedPackId) return;
    const candidates = (this.overview?.packs || []).filter((p) => p.ID !== this.selectedPackId);
    const target = otherPackId || candidates[0]?.ID || '';
    if (!target) {
      this.notify('Create at least two modpacks to compare.', 'warn');
      return;
    }
    this.modal = { type: 'pack-diff', otherPackId: target, loading: true };
    try {
      const report = await api.diffPacks(this.selectedPackId, target);
      this.modal = { type: 'pack-diff', otherPackId: target, loading: false, report };
    } catch (e) {
      this.modal = { type: 'pack-diff', otherPackId: target, loading: false, error: (e as Error).message };
    }
  }
}

export const store = new AppStore();
