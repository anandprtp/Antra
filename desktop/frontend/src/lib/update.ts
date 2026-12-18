// In-app updates (desktop/app_update.go, docs/UPDATES.md). Go checks GitHub Releases itself (at start, then every
// few hours while Settings > About "Check for updates" is on) and verifies everything; the UI polls UpdateStatus,
// shows the update bar, and turns problem codes into plain copy (never error text).
import { writable } from 'svelte/store';
import { UpdateStatus, CheckForUpdate, InstallUpdate, RestartToUpdate } from './api';

export type UpdateInfo = {
  state: string; kind: string; problem: string; current: string; latest: string; notesUrl: string;
  done: number; total: number; checked: number;
};
export type UpdateAction = 'notes' | 'update' | 'download' | 'restart' | 'retry' | 'dismiss';
export type Banner = { tone: 'info' | 'error'; text: string; detail?: string; progress?: number; actions: UpdateAction[] };

export const DISMISS_KEY = 'antra.free.update.dismissed';
const PROBLEMS = ['manual', 'offline', 'busy', 'rate_limited', 'untrusted', 'not_writable', 'no_file', 'start_failed', 'failed'];

export function percent(i: UpdateInfo): number {
  return i.total > 0 ? Math.max(0, Math.min(100, Math.floor((i.done * 100) / i.total))) : 0;
}

/** Copy key for a problem code; an unknown code reads as the generic one. */
export function problemKey(p: string): string {
  return 'update.problem.' + (PROBLEMS.includes(p) ? p : 'failed');
}

/** The update bar for this status, or null. `dismissed` is the version the user said Not now to; `busy`: a download job runs. */
export function banner(i: UpdateInfo | null, dismissed: string, busy: boolean): Banner | null {
  if (!i) return null;
  switch (i.state) {
    case 'available':
      if (dismissed === i.latest) return null;
      return i.problem === 'manual'
        ? { tone: 'info', text: 'update.available', detail: 'update.available_manual', actions: ['download', 'dismiss'] }
        : { tone: 'info', text: 'update.available', actions: ['notes', 'update', 'dismiss'] };
    case 'downloading':
      return { tone: 'info', text: 'update.downloading', progress: percent(i), actions: [] };
    case 'ready':
      return busy || i.problem === 'busy'
        ? { tone: 'info', text: 'update.ready', detail: 'update.ready_busy', actions: busy ? ['notes'] : ['notes', 'restart'] }
        : { tone: 'info', text: 'update.ready', actions: ['notes', 'restart'] };
    case 'error':
      // only an update that was on offer gets a bar; a failed background check stays in Settings > About
      if (!i.latest || dismissed === i.latest || i.problem === 'rate_limited') return null;
      return { tone: 'error', text: 'update.failed', detail: problemKey(i.problem),
        actions: i.problem === 'start_failed' || i.problem === 'not_writable' ? ['notes', 'dismiss'] : ['notes', 'retry', 'dismiss'] };
  }
  return null;
}

/** Settings > About's status line: a copy key and its values. */
export function aboutLine(i: UpdateInfo | null, now: number): { key: string; vars?: Record<string, unknown> } {
  if (!i) return { key: 'update.about_idle' };
  switch (i.state) {
    case 'off': return { key: i.kind === 'flatpak' ? 'update.about_flatpak' : 'update.about_off' };
    case 'checking': return { key: 'update.about_checking' };
    case 'current': return { key: 'update.about_current', vars: { when: ago(i.checked, now) } };
    case 'available': return { key: 'update.about_available', vars: { version: i.latest } };
    case 'downloading': return { key: 'update.about_downloading', vars: { version: i.latest, pct: percent(i) } };
    case 'ready': return { key: 'update.about_ready', vars: { version: i.latest } };
    case 'error': return { key: problemKey(i.problem) };
  }
  return { key: 'update.about_idle' };
}

function ago(ms: number, now: number): string {
  const m = Math.max(0, Math.round((now - ms) / 60000));
  if (!ms || m < 1) return 'just now';
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  return h < 48 ? `${h} h ago` : `${Math.round(h / 24)} days ago`;
}

type Store = Pick<Storage, 'getItem' | 'setItem'>;
function storage(): Store | undefined { try { return localStorage; } catch { return undefined; } }
export function dismissedVersion(st: Store | undefined = storage()): string {
  try { return st?.getItem(DISMISS_KEY) ?? ''; } catch { return ''; }
}
export const dismissed = writable<string>(dismissedVersion());
export function dismiss(version: string, st: Store | undefined = storage()): void {
  try { st?.setItem(DISMISS_KEY, version); } catch { /* private mode */ }
  dismissed.set(version);
}

export const update = writable<UpdateInfo | null>(null);

/** Poll delay: quick while something moves, slow otherwise (Go does the checking itself). */
export function pollDelay(i: UpdateInfo | null): number {
  if (!i || i.state === 'idle') return 5000; // the first check runs soon after start: show its result soon
  return i.state === 'downloading' || i.state === 'checking' ? 700 : 30000;
}

let timer: ReturnType<typeof setTimeout> | undefined;
async function tick() {
  clearTimeout(timer);
  let next = 30000;
  try { const i = (await UpdateStatus()) as UpdateInfo; update.set(i); next = pollDelay(i); } catch { /* keep the last status */ }
  timer = setTimeout(tick, next);
}
/** Starts the shell's status poll; returns the stop. */
export function startUpdatePoll(): () => void { void tick(); return () => clearTimeout(timer); }

const run = (f: () => Promise<unknown>) => async () => {
  try { update.set((await f()) as UpdateInfo); } catch { /* the next poll shows the state */ }
  void tick();
};
export const checkNow = run(CheckForUpdate);
export const installUpdate = run(InstallUpdate);
export const restartToUpdate = run(RestartToUpdate);
