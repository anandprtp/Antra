// Search and the artist discography picker (C7 Task 9). Pure logic: the views pass in the Go bindings and navigation,
// so this file never imports wailsjs (tests run it with fakes).
import { t } from './i18n';

export const KINDS = ['song', 'album', 'artist'] as const;
export const SOURCES = ['spotify', 'apple'] as const;
export type Kind = (typeof KINDS)[number];
export type Source = (typeof SOURCES)[number];
export const SEARCH_DEBOUNCE_MS = 300;

export interface Row { Kind: string; ID: string; Title: string; Artist: string; Album: string; Year: string; ArtURL: string; URL: string; DurationMs: number; Explicit?: boolean }
export interface Answer { Rows: Row[] | null; Source: string; Note: string }
export interface Group { Kind: string; Releases: Row[] | null }

export interface SearchState {
  status: 'idle' | 'loading' | 'done' | 'error';
  q: string; kind: Kind; source: string; // source = the catalogue that answered (Spotify falls back to Apple)
  rows: Row[]; note: string;
}

type Timers = { setTimeout: (f: () => void, ms: number) => unknown; clearTimeout: (h: unknown) => void };

/** Debounced search: only the last text after SEARCH_DEBOUNCE_MS quiet is asked, and only the newest answer lands. */
export function createSearch(search: (q: string, kind: Kind, source: Source) => Promise<Answer>, onstate: (s: SearchState) => void,
  timers: Timers = { setTimeout: (f, ms) => setTimeout(f, ms), clearTimeout: (h) => clearTimeout(h as ReturnType<typeof setTimeout>) }) {
  let seq = 0, timer: unknown = null, last: { q: string; kind: Kind; source: Source } | null = null;
  async function run(q: string, kind: Kind, source: Source) {
    const mine = ++seq;
    onstate({ status: 'loading', q, kind, source, rows: [], note: '' });
    try {
      const a = await search(q, kind, source);
      if (mine !== seq) return;
      const rows = a?.Rows ?? [];
      const note = a?.Note ?? '';
      onstate({ status: !rows.length && note ? 'error' : 'done', q, kind, source: a?.Source || source, rows, note });
    } catch {
      if (mine === seq) onstate({ status: 'error', q, kind, source, rows: [], note: t('search.failed') });
    }
  }
  return {
    set(q: string, kind: Kind, source: Source) {
      if (timer !== null) timers.clearTimeout(timer);
      timer = null;
      const s = q.trim();
      if (!s) { seq++; last = null; onstate({ status: 'idle', q: '', kind, source, rows: [], note: '' }); return; }
      last = { q: s, kind, source };
      timer = timers.setTimeout(() => { timer = null; void run(s, kind, source); }, SEARCH_DEBOUNCE_MS);
    },
    retry() { if (last) void run(last.q, last.kind, last.source); },
    dispose() { if (timer !== null) timers.clearTimeout(timer); seq++; },
  };
}

const https = (u: string) => typeof u === 'string' && u.startsWith('https://');

/** An artist opens its discography picker; a song or release goes to the Download screen's preview. */
export function openRow(row: Row, source: string, nav: { go: (route: 'artist', id: string) => void; openLink: (url: string) => void }): void {
  if (row.Kind === 'artist') nav.go('artist', `${source}:${row.ID}`);
  else if (https(row.URL)) nav.openLink(row.URL);
}

type Store = Pick<Storage, 'getItem'> & Partial<Pick<Storage, 'setItem'>>;
const CHOICE = { kind: { key: 'antra.free.search.kind', ok: KINDS as readonly string[], def: 'song' }, source: { key: 'antra.free.search.source', ok: SOURCES as readonly string[], def: 'spotify' } };
export function loadChoice(st: Store | undefined, which: 'kind' | 'source'): string {
  const c = CHOICE[which];
  try { const v = st?.getItem(c.key); return v && c.ok.includes(v) ? v : c.def; } catch { return c.def; }
}
export function saveChoice(st: Store | undefined, which: 'kind' | 'source', v: string): void {
  try { st?.setItem?.(CHOICE[which].key, v); } catch { /* storage full or off: the choice lasts this run */ }
}

// ── the discography picker ──
export function parseArtistRoute(id: string | undefined): { service: Source; id: string } | null {
  const i = id ? id.indexOf(':') : -1;
  if (!id || i < 0) return null;
  const service = id.slice(0, i), rest = id.slice(i + 1);
  return (SOURCES as readonly string[]).includes(service) && rest ? { service: service as Source, id: rest } : null;
}
/** A release is picked by its link (the one thing previewed). */
export const pickKey = (r: Row) => r.URL;
const rel = (g: Group) => (g.Releases ?? []).filter((r) => https(r.URL));
export function groupState(g: Group, picked: Set<string>): 'all' | 'some' | 'none' {
  const rs = rel(g), n = rs.filter((r) => picked.has(pickKey(r))).length;
  return n === 0 ? 'none' : n === rs.length ? 'all' : 'some';
}
/** The Download screen takes at most links.MaxLinks (50) links at once, so the picker never holds more. */
export const MAX_PICK = 50;
/** Picks or unpicks rows; picking stops at MAX_PICK and says so (refused) when a row did not fit. */
export function togglePicks(picked: Set<string>, rows: Row[], on: boolean): { picked: Set<string>; refused: boolean } {
  const next = new Set(picked);
  let refused = false;
  for (const r of rows) {
    if (!https(r.URL)) continue;
    if (!on) next.delete(pickKey(r));
    else if (next.has(pickKey(r))) continue;
    else if (next.size >= MAX_PICK) refused = true;
    else next.add(pickKey(r));
  }
  return { picked: next, refused };
}
export const capNote = (count: number, total: number) => t('search.artist.cap', { max: MAX_PICK, count, total });
export const allReleases = (groups: Group[]) => groups.flatMap((g) => g.Releases ?? []);
export const selectable = (groups: Group[]) => groups.reduce((n, g) => n + rel(g).length, 0);
/** The picked links in page order, one per line: the Download screen previews them together (C4 multi-link). */
export function previewText(groups: Group[], picked: Set<string>): string {
  return groups.flatMap(rel).filter((r) => picked.has(pickKey(r))).map(pickKey).slice(0, MAX_PICK).join('\n');
}
