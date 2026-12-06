// Toasts (HANDOFF_ui §7.9): one line + at most one action, bottom-right
// (components/ui/Toast.svelte is the host, mounted once in App). Any screen may call toast(); the text is shown
// as given, so pass friendly copy only (never raw error or upstream text, never a key or credential).
import { writable } from 'svelte/store';

export interface ToastAction { label: string; run: () => void }
export interface ToastItem { id: number; text: string; action?: ToastAction; tone: 'info' | 'error' }

export const toasts = writable<ToastItem[]>([]);
const MAX = 3;
let next = 1;
const timers = new Map<number, ReturnType<typeof setTimeout>>();
const due = new Map<number, number>(); // when each timed toast leaves (Date.now() ms)
const held = new Map<number, number>(); // ms left on a toast the pointer or focus is holding

function clearTimer(id: number) { const t = timers.get(id); if (t) clearTimeout(t); timers.delete(id); }
function arm(id: number, ms: number) { clearTimer(id); due.set(id, Date.now() + ms); timers.set(id, setTimeout(() => dismiss(id), ms)); }

/** Hovering or focusing a toast stops its clock (HANDOFF_ux §4.2); leaving restarts it with what was left, at least 1.5 s. */
export function hold(id: number): void {
  const d = due.get(id);
  if (d === undefined || held.has(id)) return;
  clearTimer(id); held.set(id, Math.max(0, d - Date.now()));
}
export function release(id: number): void {
  const left = held.get(id);
  if (left === undefined) return;
  held.delete(id); arm(id, Math.max(1500, left));
}

/** Shows a toast, returns its id. `ms` 0 keeps it until dismissed; default 5 s, 8 s with an action. */
export function toast(text: string, opts: { action?: ToastAction; tone?: 'info' | 'error'; ms?: number } = {}): number {
  const id = next++;
  toasts.update((l) => {
    const all = [...l, { id, text, action: opts.action, tone: opts.tone ?? 'info' }];
    all.slice(0, -MAX).forEach((x) => clearTimer(x.id));
    return all.slice(-MAX);
  });
  const ms = opts.ms ?? (opts.action ? 8000 : 5000);
  if (ms > 0) arm(id, ms);
  return id;
}

export function dismiss(id: number): void {
  clearTimer(id); due.delete(id); held.delete(id);
  toasts.update((l) => l.filter((x) => x.id !== id));
}
