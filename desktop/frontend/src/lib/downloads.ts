// Download screen state (C6 Task 6, adapted from Antra-GO's lib/downloads.ts to the free queue): polls the persisted Go
// queue (internal/queue, DownloadStatus) every 500 ms while it has work and every 5 s otherwise (C6 polling rule).
// Pure of window.go: the bindings are passed in. Copy goes through t(); raw error text (RowView.err) is never shown.
import { writable, get } from 'svelte/store';
import { t } from './i18n';

export type RowState = 'queued' | 'running' | 'done' | 'skipped' | 'failed';
export interface Row { id: string; title: string; artist: string; state: RowState; kind: string; err: string; notes: string[] | null; tried?: string[] | null;
  done: number; total: number; quality: string; source: string; file: string }
export interface Counts { done: number; skipped: number; failed: number; total: number }
export interface Summary { Done: number; Skipped: number; Failed: number; DailyLimit: number; Cancelled: boolean; SignedOut: boolean;
  Reset?: string | null; Notes: string[] | null; Orphans: string[] | null; Pruned: string[] | null }
export type JobState = 'queued' | 'running' | 'done' | 'stopped';
export interface Job { id: string; name: string; art: string; kind: string; state: JobState; counts: Counts; rows: Row[]; more_rows: number;
  summary: Summary | null; orphan_set: string; sources: Record<string, number> }
export interface Snapshot { paused: boolean; reason: string; reset_at: string | null; jobs: Job[] }

export const POLL_ACTIVE_MS = 500;
export const POLL_IDLE_MS = 5000;
export const EXPORT_FORMATS = ['csv', 'txt', 'm3u8', 'xspf', 'json'] as const;
const EMPTY: Snapshot = { paused: false, reason: '', reset_at: null, jobs: [] };
const clamp01 = (x: number) => (x > 1 ? 1 : x > 0 ? x : 0);
const arr = <T>(x: unknown): T[] => (Array.isArray(x) ? (x as T[]) : []);
const num = (x: unknown) => (Number.isFinite(Number(x)) ? Number(x) : 0);

/** Go's snapshot with nulls made into arrays and numbers; junk is the empty queue. */
export function snapshotOf(s: any): Snapshot {
  if (!s || typeof s !== 'object' || !Array.isArray(s.jobs)) return EMPTY;
  return {
    paused: s.paused === true, reason: typeof s.reason === 'string' ? s.reason : '', reset_at: typeof s.reset_at === 'string' ? s.reset_at : null,
    jobs: s.jobs.filter((j: any) => j && typeof j.id === 'string').map((j: any): Job => ({
      id: j.id, name: String(j.name ?? ''), art: String(j.art ?? ''), kind: String(j.kind ?? ''), state: j.state, more_rows: num(j.more_rows),
      counts: { done: num(j.counts?.done), skipped: num(j.counts?.skipped), failed: num(j.counts?.failed), total: num(j.counts?.total) },
      rows: arr<any>(j.rows), summary: j.summary && typeof j.summary === 'object' ? j.summary : null, orphan_set: String(j.orphan_set ?? ''),
      sources: j.sources && typeof j.sources === 'object' ? j.sources : {},
    })),
  };
}

export const finished = (j: Job): boolean => j.state === 'done' || j.state === 'stopped';
/** Something will move without a click: a job runs, or one waits in an unpaused queue. */
export const working = (s: Snapshot): boolean => s.jobs.some((j) => j.state === 'running' || (j.state === 'queued' && !s.paused));
export const pollDelay = (s: Snapshot): number => (working(s) ? POLL_ACTIVE_MS : POLL_IDLE_MS);

/** A row's byte share 0..1; undefined while the size is unknown. */
export const rowShare = (r: Row): number | undefined => (num(r.total) > 0 ? clamp01(num(r.done) / num(r.total)) : undefined);

/** Counts of one job (Go counts every row, also those past the first 50 of a waiting job). */
export function jobCounts(j: Job) {
  const c = j.counts, saved = c.done + c.skipped;
  return { total: c.total, saved, failed: c.failed, left: Math.max(0, c.total - saved - c.failed), running: j.rows.find((r) => r.state === 'running') };
}

/** How developed a job's cover is, 0..1: finished rows plus the running row's byte share. */
export function jobProgress(j: Job): number {
  const c = jobCounts(j);
  if (!(c.total > 0)) return 0;
  return clamp01((c.saved + (c.running ? rowShare(c.running) ?? 0 : 0)) / c.total);
}

export const FAIL_KINDS = ['daily_limit', 'signed_out', 'no_ffmpeg', 'no_source', 'cancelled', 'needs_spotify', 'too_large'] as const;
/** Plain copy for a failure kind; anything else is the generic sentence. */
export const failCopy = (kind?: string): string =>
  t(kind && (FAIL_KINDS as readonly string[]).includes(kind) ? `downloads.fail.${kind}` : 'downloads.fail.unknown');

export function rowState(r: Row, jobState = ''): string {
  if (r.state === 'queued' && jobState === 'stopped') return t('downloads.row.stopped');
  if (r.state === 'running') { const p = rowShare(r); return p !== undefined ? t('downloads.row.running_pct', { pct: Math.round(p * 100) }) : t('downloads.row.running'); }
  return t(`downloads.row.${['queued', 'done', 'skipped', 'failed'].includes(r.state) ? r.state : 'queued'}`);
}

export const SOURCE_NAME: Record<string, string> = { deezer: 'Deezer', tidal: 'TIDAL', amazon: 'Amazon Music', qobuz: 'Qobuz', apple: 'Apple Music',
  youtube: 'YouTube Music', jiosaavn: 'JioSaavn', netease: 'NetEase', netease_flac: 'NetEase', spotify: 'Spotify', soundcloud: 'SoundCloud', podcast: 'Podcast feed' };
/** A service id as a name, or '' for an unknown id (never shown raw). */
export const serviceName = (id: string): string => (Object.hasOwn(SOURCE_NAME, id) ? SOURCE_NAME[id] : '');
/** "Deezer 7 · TIDAL 2": the service that served each saved track, largest first. Old ids like tidal_mirror fold in. */
export function sourcesLine(src: Record<string, number> | null | undefined): string {
  const m = new Map<string, number>();
  for (const [id, c] of Object.entries(src || {})) {
    if (!(typeof c === 'number' && c > 0)) continue;
    const base = id.replace(/_mirror$/, '');
    const name = serviceName(base) || id;
    m.set(name, (m.get(name) || 0) + c);
  }
  return [...m].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([k, v]) => `${k} ${v}`).join(' · ');
}
// Go's per-source answers ("amazon:lossless: not available") as copy keys; the raw text itself is never shown.
const WHY_RULES: [RegExp, string][] = [
  [/^not available$/, 'not_available'], [/^format not offered$/, 'format'], [/^no ISRC$/, 'no_isrc'], [/^no match$/, 'no_match'],
  [/FFmpeg/, 'needs_ffmpeg'], [/daily limit/, 'daily_limit'], [/temporarily unavailable|timed out|rate limited/, 'busy'],
  [/wrong song/, 'wrong_song'], [/preview or cut-off/, 'preview'], [/only 16-bit|bit depth/, 'quality'],
  [/refused|unreadable|not audio/, 'bad_file'],
];
/** "Amazon Music: not available for this track", one line per source (a source's steps that answered alike once).
 *  An unknown service is left out; an unknown answer reads as the generic "didn't work". */
export function triedCopy(tried: string[] | null | undefined): string[] {
  const out: string[] = [];
  for (const line of arr<string>(tried)) {
    const m = /^([a-z_]+)(?::[a-z0-9_]*)?: (.*)$/.exec(String(line));
    const source = m ? serviceName(m[1]) : '';
    if (!m || !source) continue;
    const hit = WHY_RULES.find(([re]) => re.test(m[2]));
    const s = t(`downloads.why.${hit ? hit[1] : 'failed'}`, { source });
    if (!out.includes(s)) out.push(s);
  }
  return out;
}
/** The row's second line: why it failed (what each source answered when that is known, else the kind's copy), or the
 *  artist plus what served it and any after-save notes. */
export function rowSub(r: Row): string {
  if (r.state === 'failed') { const why = r.kind === 'no_source' ? triedCopy(r.tried) : []; return why.length ? why.join(' · ') : failCopy(r.kind); }
  const parts = [r.artist];
  if (r.state === 'done') parts.push(r.quality, Object.hasOwn(SOURCE_NAME, r.source) ? SOURCE_NAME[r.source] : '');
  const s = parts.filter(Boolean).join(' · ');
  const notes = arr<string>(r.notes).join('. ');
  return notes ? [s, t('downloads.row.saved_note', { notes })].filter(Boolean).join(' · ') : s;
}

const LINK_RULES: [RegExp, string][] = [
  [/^cancelled$/, 'cancelled'], [/private|must be public/i, 'private'], [/unsupported link/i, 'unsupported'], [/quota|rate.?limit/i, 'busy'],
  [/larger than/i, 'file_big'], [/no tracks found in that file/i, 'file_empty'], [/not found|no data|no tracks|has no songs|no track in/i, 'not_found'],
];
/** A preview error (Go's raw text) as plain copy; the raw text itself is never shown. */
/** Pasted artist links (C7-R15). Alone (no release, no error), the first artist opens and `skipped` counts what was not
 *  opened (the other artists and the lines that were not links); with releases or errors, the first is only offered and
 *  `count` says how many were pasted. null: no artist. */
export function artistPaste(r: { Artists?: string[] | null; Releases?: unknown[] | null; Errors?: unknown[] | null; Junk?: string[] | null }):
  { open: string | null; offer: string | null; skipped: number; count: number } | null {
  const a = r.Artists ?? [];
  if (!a.length) return null;
  if (!(r.Releases ?? []).length && !(r.Errors ?? []).length) return { open: a[0], offer: null, skipped: a.length - 1 + (r.Junk ?? []).length, count: a.length };
  return { open: null, offer: a[0], skipped: 0, count: a.length };
}

export function linkErrorCopy(msg: string): string {
  const hit = LINK_RULES.find(([re]) => re.test(msg || ''));
  return t(`downloads.link.${hit ? hit[1] : 'other'}`);
}

/** "13:05" in the local clock; '' for a bad time. */
export function clockTime(iso: string | null | undefined, now: Date = new Date()): string {
  const d = new Date(iso || '');
  if (isNaN(+d)) return '';
  const time = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
  // the daily reset is the next UTC midnight: outside UTC+0 that is often tomorrow's clock, which alone reads as the past
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const ahead = Math.round((day(d) - day(now)) / 86400000);
  if (ahead === 0) return time;
  if (ahead === 1) return t('downloads.time_tomorrow', { time });
  return `${d.toLocaleDateString([], { weekday: 'short', day: 'numeric', month: 'short' })} ${time}`;
}

export type Banner = { reason: string; text: string; action?: 'resume'; warn: boolean } | null;
/** Why the queue does not move. Unknown reasons read as the plain user pause. */
export function banner(s: Snapshot): Banner {
  if (!s.paused) return null;
  switch (s.reason) {
    case 'restored': return { reason: 'restored', text: t('downloads.banner.restored'), action: 'resume', warn: false };
    case 'sign_in': return { reason: 'sign_in', text: t('downloads.banner.sign_in'), action: 'resume', warn: true };
    case 'daily_limit': {
      const time = clockTime(s.reset_at);
      return { reason: 'daily_limit', text: time ? t('downloads.banner.daily_limit', { time }) : t('downloads.banner.daily_limit_unknown'), action: 'resume', warn: true };
    }
    case 'unreadable': return { reason: 'unreadable', text: t('downloads.banner.unreadable'), warn: true };
    case 'no_library': return { reason: 'no_library', text: t('downloads.banner.no_library'), action: 'resume', warn: true };
  }
  return { reason: 'user', text: t('downloads.banner.user'), action: 'resume', warn: false };
}

/** Bytes per second per running row (EMA), measured from the polls; nothing until RATE_MIN_MS of a transfer. */
export const RATE_MIN_MS = 3000;
export function createRates() {
  const seen = new Map<string, { b: number; at: number; rate: number; t0: number }>();
  return {
    observe(rows: Row[], now: number) {
      const live = new Set<string>();
      for (const r of rows) {
        if (r.state !== 'running') continue;
        live.add(r.id);
        const b = num(r.done), p = seen.get(r.id);
        if (!p || b < p.b) { seen.set(r.id, { b, at: now, rate: 0, t0: now }); continue; }
        const dt = (now - p.at) / 1000;
        if (dt < 0.2 || b === p.b) continue;
        const x = (b - p.b) / dt;
        seen.set(r.id, { b, at: now, rate: p.rate ? p.rate * 0.6 + x * 0.4 : x, t0: p.t0 });
      }
      for (const id of [...seen.keys()]) if (!live.has(id)) seen.delete(id);
    },
    rate: (id: string) => { const p = seen.get(id); return p && p.at - p.t0 >= RATE_MIN_MS ? p.rate : 0; },
  };
}

export function bytes(n: number): string {
  if (n < 1024) return `${Math.round(n)} B`;
  const u = ['KB', 'MB', 'GB', 'TB'];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
  return `${n.toFixed(1)} ${u[i]}`;
}
const secs = (s: number) => (s < 60 ? `${Math.max(1, Math.round(s))} s` : `${Math.round(s / 60)} min`);
/** The running row's line: "12.3 MB of 40.1 MB · 2.1 MB/s · 13 s left" (parts only when known). */
export function transferText(r: Row, rate = 0): string {
  const b = num(r.done), tot = num(r.total);
  const parts = [tot > 0 ? t('downloads.rate.of', { a: bytes(b), b: bytes(tot) }) : b > 0 ? bytes(b) : ''];
  if (rate > 0) parts.push(t('downloads.rate.speed', { a: bytes(rate) }));
  if (rate > 0 && tot > b) parts.push(t('downloads.rate.left', { s: secs((tot - b) / rate) }));
  return parts.filter(Boolean).join(' · ');
}

/** Milliseconds per finished track (EMA), measured only while the queue runs. Feed it the finished count each poll. */
export function createPace() {
  let ms = 0, at: number | null = null, seen = -1;
  return {
    observe(count: number, running: boolean, now: number) {
      if (!running || at === null || count < seen) { at = running ? now : null; seen = count; return; }
      if (count > seen) { const s = (now - at) / (count - seen); ms = ms ? ms * 0.7 + s * 0.3 : s; at = now; seen = count; }
    },
    get ms() { return ms; },
    since: (now: number) => (at === null ? 0 : Math.max(0, now - at)),
  };
}

export function etaText(ms: number): string {
  if (!(ms > 0)) return '';
  if (ms < 60000) return t('downloads.eta.minute');
  return ms < 90 * 60000 ? t('downloads.eta.min', { n: Math.round(ms / 60000) }) : t('downloads.eta.hour', { n: Math.round(ms / 3600000) });
}

/** The run summary in words: counts, sentences (daily limit, reset, signed out), Go's notes, orphan and pruned names. */
export function summaryLines(s: Summary | null) {
  const lines: string[] = [];
  if (s?.DailyLimit) lines.push(t('downloads.summary.daily', { count: s.DailyLimit }));
  const time = clockTime(s?.Reset);
  if (time) lines.push(t('downloads.summary.reset', { time }));
  if (s?.SignedOut) lines.push(t('downloads.summary.signed_out'));
  return {
    counts: { saved: num(s?.Done), skipped: num(s?.Skipped), failed: num(s?.Failed) },
    lines, notes: arr<string>(s?.Notes), orphans: arr<string>(s?.Orphans), pruned: arr<string>(s?.Pruned),
  };
}

/** Jobs that finished since the last snapshot; only jobs seen unfinished count, once (a restored done job says nothing). */
export function endWatcher() {
  const open = new Set<string>();
  let seen: Set<string> | null = null; // every id met since the first poll; null until then (restored jobs are not new)
  return (jobs: Job[]): Job[] => {
    const ended: Job[] = [];
    for (const j of jobs) {
      // a job that began and finished between two polls (every track skipped) is never seen running: it still ends
      const fresh = seen !== null && !seen.has(j.id);
      if (!finished(j)) open.add(j.id);
      else if (open.delete(j.id) || fresh) ended.push(j);
    }
    seen = new Set([...(seen ?? []), ...jobs.map((j) => j.id)]);
    const ids = new Set(jobs.map((j) => j.id));
    for (const id of [...open]) if (!ids.has(id)) open.delete(id); // cancelled and cleared
    return ended;
  };
}

/** The summary to show: the opened job if it has one, else the first unseen job with a summary (gone or summary-less ids never block). */
export function nextSummary(jobs: Job[], opened: string, unseen: string[]): Job | null {
  for (const id of [opened, ...unseen]) { const j = id && jobs.find((x) => x.id === id && x.summary); if (j) return j; }
  return null;
}
/** Unseen ids whose job still exists and has a summary. */
export const pruneUnseen = (unseen: string[], jobs: Job[]) => unseen.filter((id) => jobs.some((j) => j.id === id && j.summary));
/** Unseen ids left after a summary closes. Closing one that opened by itself marks every ended job seen (a queue of
 *  albums was one dialog per album), except jobs still waiting for an orphan decision: only their summary offers it.
 *  Each job card keeps its own Summary button. */
export const afterClose = (unseen: string[], id: string | undefined, opened: boolean, jobs: Job[]) => {
  const left = pruneUnseen(unseen.filter((x) => x !== id), jobs);
  return opened ? left : left.filter((x) => jobs.some((j) => j.id === x && j.orphan_set && j.summary?.Orphans?.length));
};

/** Toast for a DeleteOrphans result. Go rejects a partial delete with "N file(s) could not be removed" and drops its count, so the
 *  deleted count is the set size minus N. Never shows the raw error. */
export function deleteOutcome(total: number, deleted: number, err: unknown): { text: string; error: boolean } {
  if (!err) return { text: t('downloads.summary.deleted', { count: deleted }), error: false };
  const m = /^(\d+) file\(s\) could not be removed/.exec(String((err as Error)?.message ?? err));
  if (!m) return { text: t('downloads.summary.delete_failed'), error: true };
  const failed = Math.min(Number(m[1]), total);
  return { text: t('downloads.summary.delete_partial', { done: total - failed, failed }), error: true };
}

export interface DownloadDeps {
  status(): Promise<unknown>;
  sleep(ms: number, signal: AbortSignal): Promise<void>;
  pause(): Promise<void>; resume(): Promise<void>; cancel(jobID: string): Promise<void>; cancelAll(): Promise<void>;
  clearFinished(): Promise<void>; retry(rowID: string): Promise<void>; retryFailed(jobID: string): Promise<void>; dismiss(rowID: string): Promise<void>;
}

export function createDownloads(deps: DownloadDeps) {
  const queue = writable<Snapshot>(EMPTY);
  const listeners = new Set<(jobs: Job[]) => void>();
  const watch = endWatcher();
  let last = '', running = false, wake: (() => void) | null = null;

  // the same answer twice (most polls) keeps the same snapshot, so nothing downstream re-renders; a failed poll keeps the last
  async function refresh(): Promise<Snapshot> {
    let raw: unknown;
    try { raw = await deps.status(); } catch { return get(queue); }
    const s = snapshotOf(raw), key = JSON.stringify(s);
    if (key !== last) { last = key; queue.set(s); }
    // only jobs that carry a summary end (a waiting job cancelled before it started has none); one batch per poll = one sound
    const ended = watch(s.jobs).filter((j) => j.summary);
    if (ended.length) for (const f of listeners) f(ended);
    return s;
  }
  const nap = (ms: number) => new Promise<void>((r) => {
    const c = new AbortController();
    wake = () => { c.abort(); r(); };
    void deps.sleep(ms, c.signal).then(r);
  });

  async function loop() {
    for (;;) { const s = await refresh(); await nap(pollDelay(s)); }
  }
  /** A queue action, then at once the new state, and the poll loop woken (an idle 5 s nap ends). */
  const act = <A extends unknown[]>(f: (...a: A) => Promise<void>) => async (...a: A) => {
    await f(...a).catch(() => {});
    await refresh();
    const w = wake; wake = null; w?.();
  };

  return {
    queue,
    /** Starts the one poll loop (later calls do nothing). */
    start() { if (!running) { running = true; void loop(); } },
    refresh: act(async () => {}),
    /** Called once per poll with the jobs that ended in it (each with a summary). */
    onEnd(f: (jobs: Job[]) => void) { listeners.add(f); return () => { listeners.delete(f); }; },
    pause: act(() => deps.pause()), resume: act(() => deps.resume()), cancel: act((id: string) => deps.cancel(id)),
    cancelAll: act(() => deps.cancelAll()), clearFinished: act(() => deps.clearFinished()), retry: act((id: string) => deps.retry(id)),
    retryFailed: act((id: string) => deps.retryFailed(id)), dismiss: act((id: string) => deps.dismiss(id)),
  };
}

/** Copy for a failed enqueue: Go answers exactly "no_library" when there is no music folder (offer the picker);
 *  anything else is the generic line, never the raw text. */
export function queueErrorCopy(err: unknown): { text: string; folder: boolean } {
  const m = typeof err === 'string' ? err : typeof (err as { message?: unknown })?.message === 'string' ? (err as { message: string }).message : '';
  return m === 'no_library' ? { text: t('downloads.preview.no_library'), folder: true } : { text: t('downloads.preview.queue_failed'), folder: false };
}

/** A job counts toward the sponsor toast only if it ended normally and saved something. */
export const sponsorWorthy = (j: Job): boolean => j.state === 'done' && j.counts.done + j.counts.skipped > 0;
