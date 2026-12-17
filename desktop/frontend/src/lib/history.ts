// History (C7 Task 10, C7-R11): the logic behind views/History. One entry per finished queue job, newest first, from Go.
// Re-queue opens the entry's link in Preview (openLink), it never downloads blindly; Clear asks first.
import { writable, get } from 'svelte/store';
import { t } from './i18n';
import { failCopy, FAIL_KINDS, serviceName } from './downloads';

export { get };
/** One entry as Go sends it (internal/history Entry + id). */
export interface Entry {
  id: string; date: string; url: string; title?: string; artwork_url?: string;
  total: number; downloaded: number; failed: number; skipped: number; error?: string; sources?: Record<string, number> | null; origin?: string;
}

const n = (v: unknown) => (typeof v === 'number' && v > 0 ? v : 0);

/** "9 saved · 1 already in your library · 2 failed", each part separate so the failed one can be marked. */
export function countParts(e: Entry): { text: string; bad?: boolean }[] {
  const out: { text: string; bad?: boolean }[] = [];
  if (n(e.downloaded)) out.push({ text: t('history.saved', { count: n(e.downloaded) }) });
  if (n(e.skipped)) out.push({ text: t('history.skipped', { count: n(e.skipped) }) });
  if (n(e.failed)) out.push({ text: t('history.failed', { count: n(e.failed) }), bad: true });
  return out.length ? out : [{ text: t('history.nothing') }];
}

/** "Deezer 7 · TIDAL 2": the service that served each saved track, largest first. Old ids like tidal_mirror fold in. */
export function sourceLine(e: Entry): string {
  const m = new Map<string, number>();
  for (const [id, c] of Object.entries(e.sources || {})) {
    if (!n(c)) continue;
    const base = id.replace(/_mirror$/, '');
    const name = serviceName(base) || id;
    m.set(name, (m.get(name) || 0) + c);
  }
  return [...m].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([k, v]) => `${k} ${v}`).join(' · ');
}

const ERR_MAX = 140;
/** The first error: a known failure kind gets its sentence, other text is shown as written, cut short. */
export function errorLine(e: Entry): string {
  const s = (e.error || '').trim();
  if (!s) return '';
  if ((FAIL_KINDS as readonly string[]).includes(s)) return failCopy(s);
  return s.length > ERR_MAX ? s.slice(0, ERR_MAX).trimEnd() + '…' : s;
}

export const originBadge = (e: Entry): string => (e.origin === 'autosync' ? t('history.autosync') : '');
export const titleOf = (e: Entry): string => (e.title || '').trim() || (e.url || '').replace(/^[a-z]+:\/\//i, '') || t('history.untitled');

const dayKey = (d: Date) => `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
/** Today, Yesterday, "3 December", or "2 May 2025" in another year. */
export function dayLabel(d: Date, now = new Date()): string {
  if (dayKey(d) === dayKey(now)) return t('history.today');
  const y = new Date(now); y.setDate(now.getDate() - 1);
  if (dayKey(d) === dayKey(y)) return t('history.yesterday');
  return d.toLocaleDateString('en-GB', d.getFullYear() === now.getFullYear() ? { day: 'numeric', month: 'long' } : { day: 'numeric', month: 'long', year: 'numeric' });
}
const parse = (s: string) => { const d = new Date(s); return Number.isNaN(d.getTime()) ? null : d; };
export const timeOf = (s: string): string => { const d = parse(s); return d ? d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' }) : ''; };

/** Entries under their day, in the order Go gave (newest first); undated ones last under "Earlier". */
export function groupByDay(list: Entry[], now = new Date()): { label: string; items: Entry[] }[] {
  const out: { label: string; items: Entry[] }[] = [];
  const later: Entry[] = [];
  for (const e of list) {
    const d = parse(e.date);
    if (!d) { later.push(e); continue; }
    const label = dayLabel(d, now);
    const last = out[out.length - 1];
    if (last && last.label === label) last.items.push(e); else out.push({ label, items: [e] });
  }
  if (later.length) out.push({ label: t('history.earlier'), items: later });
  return out;
}
export const totalLine = (list: Entry[]) => t('history.total', { count: list.length });

/** Re-queue: Go returns the link, which opens in Preview. Errors are told, nothing is opened. */
export async function requeue(id: string, deps: { requeue: (id: string) => Promise<string>; open: (link: string) => void; fail: (msg: string) => void }) {
  let link = '';
  try { link = await deps.requeue(id); } catch { /* told below */ }
  if (link) deps.open(link); else deps.fail(t('history.requeue_failed'));
}

/** Clear asks first: ask() raises the question, confirm() clears, cancel() leaves it. */
export function createClear(deps: { clear: () => Promise<void> }) {
  const asking = writable(false);
  return {
    asking,
    ask: () => asking.set(true),
    cancel: () => asking.set(false),
    async confirm(): Promise<boolean> {
      if (!get(asking)) return false;
      asking.set(false);
      try { await deps.clear(); return true; } catch { return false; }
    },
  };
}
