// My Library (C7-R4, C7-R7, C7-R13): pure logic behind the view, the connect dialog and Settings > Sources & sync.
// The bindings live in lib/api; this module takes them as arguments so test_mylibrary.cjs can drive it offline.

export type Service = 'spotify' | 'apple';
export type ConnState = { Connected: boolean; Name: string; Err: string; Code?: string };
export type LoginState = { Service: string; Stage: string; Browser: string; Message: string; Conn?: ConnState | null };
export type LibPlaylist = { ID: string; Name: string; URL: string; ImageURL: string; Owner: string; Description: string; TrackCount: number; Algorithmic: boolean };
export type LibAlbum = { ID: string; Name: string; URL: string; ImageURL: string; Artists: string; Year: number };
export type LibArtist = { ID: string; Name: string; URL: string; ImageURL: string };
export type SpotifyLib = { LikedCount: number; Playlists: LibPlaylist[] | null; Albums: LibAlbum[] | null; Artists: LibArtist[] | null };
export type AppleLib = { SongsCount: number; Playlists: LibPlaylist[] | null };
export type Tracked = { URL: string; Name: string; Count: number; LastSyncTS: number; SyncEnabled: boolean };
export type SyncResult = { At: string; Playlists: { Name: string; New: number; Err: string }[] | null; Skipped: string; Scheduled?: boolean };

export const SERVICES: { id: Service; name: string }[] = [
  { id: 'spotify', name: 'Spotify' },
  { id: 'apple', name: 'Apple Music' },
];
export const serviceName = (s: Service) => SERVICES.find((x) => x.id === s)?.name ?? s;

/** Library sections per service, in tab order. */
export const SECTIONS: Record<Service, string[]> = {
  spotify: ['liked', 'playlists', 'albums', 'artists'],
  apple: ['songs', 'playlists'],
};

/** The links Go's parser reads as the whole-library collections (internal/links Liked, LibrarySongs). */
export const LIKED_URL = 'https://open.spotify.com/collection/tracks';
export const APPLE_SONGS_URL = 'https://music.apple.com/library/songs';

/** The artist route id (C7-R14: service:artistId). */
export const artistRoute = (s: Service, id: string) => `${s}:${id}`;

/* ── paste ───────────────────────────────────────────────────────────────────────────────────────────────────── */
export type ShapeError = 'empty' | 'long' | 'chars' | 'prefix';
/** Checks a pasted value before Go sees it: the same shape Go's credShapeOK accepts, plus sp_dc's "AQ" start.
 *  White space around it (a copied newline) is trimmed; white space inside is refused. */
export function credShape(s: Service, raw: string): { ok: true; value: string } | { ok: false; reason: ShapeError } {
  const v = String(raw ?? '').trim();
  if (!v) return { ok: false, reason: 'empty' };
  if (v.length > 8192) return { ok: false, reason: 'long' };
  if (/[\s;"']/.test(v)) return { ok: false, reason: 'chars' };
  if (s === 'spotify' && !v.startsWith('AQ')) return { ok: false, reason: 'prefix' };
  return { ok: true, value: v };
}

/* ── browser login ───────────────────────────────────────────────────────────────────────────────────────────── */
export const TERMINAL = ['idle', 'done', 'failed', 'cancelled'];
/** Go answers `idle` when no login is running (it ended or was never started): after a start that is a failure. */
export const endState = (s: LoginState): LoginState => (s.Stage === 'idle' ? { ...s, Stage: 'failed', Message: IDLE } : s);
const IDLE = 'idle'; // marks a failure made from `idle`: not a missing browser
export type LoginDeps = {
  start: (s: Service) => Promise<LoginState>;
  status: () => Promise<LoginState>;
  cancel: () => Promise<void>;
  every: (f: () => void, ms: number) => unknown;
  stopEvery: (h: unknown) => void;
};

/** One browser login: start, then poll the status once a second until it ends. `cancel` stops polling and tells Go;
 *  the dialog calls it on Cancel and when it closes, so nothing polls while the dialog is shut. */
export function loginFlow(service: Service, deps: LoginDeps, onState: (s: LoginState) => void) {
  let h: unknown = null;
  let live = false;
  const stop = () => { if (h !== null) { deps.stopEvery(h); h = null; } };
  async function start(): Promise<LoginState> {
    live = true;
    const s = await deps.start(service);
    if (!live) return s; // cancelled while starting
    onState(endState(s));
    if (TERMINAL.includes(s.Stage)) { live = false; return endState(s); }
    h = deps.every(async () => {
      const x = await deps.status().catch(() => null);
      if (!live || !x) return;
      onState(endState(x));
      if (TERMINAL.includes(x.Stage)) { stop(); live = false; }
    }, 1000);
    return s;
  }
  async function cancel(): Promise<void> {
    const was = live;
    stop();
    live = false;
    if (was) await deps.cancel().catch(() => {});
  }
  return { start, cancel, running: () => live };
}

/** A failed login that found no browser: the dialog switches to the paste form. */
export const wantsPaste = (s: LoginState) => s.Stage === 'failed' && !s.Browser && s.Message !== IDLE;

/* ── fixed copy for Go's answers ─────────────────────────────────────────────────────────────────────────────── */
// Users never see Go's or a service's own error text: each answer picks a fixed sentence from mylibrary.json.
/** A refused connect (paste or browser): Go's Code is "failed" when the network, the service or the disk failed, and
 *  "refused" when the value itself was turned down. Returns a mylibrary.* key. */
export const connErrKey = (c: { Code?: string } | null | undefined) => (c?.Code === 'failed' ? 'connect_failed' : 'refused');
/** The sentence under a browser login that did not end connected. Returns a mylibrary.* key. */
export function loginErrKey(s: LoginState): string {
  if (wantsPaste(s)) return 'no_browser';
  if (s.Stage === 'cancelled') return 'login_cancelled';
  if (s.Conn && !s.Conn.Connected && (s.Conn.Err || s.Conn.Code)) return connErrKey(s.Conn);
  return 'login_failed';
}
/* ── auto-sync toast (the shell asks Go on the C6 status cadence) ────────────────────────────────────────────────── */
export const SYNC_POLL_MS = 30_000;
/** Tracks a scheduled run queued since the last answer `seenAt` (null = no answer yet: that one is the baseline). */
export function syncAdded(r: SyncResult | null | undefined, seenAt: string | null): number {
  if (!r?.At || seenAt === null || r.At === seenAt || !r.Scheduled) return 0;
  return (r.Playlists ?? []).reduce((n, p) => n + (p.Err ? 0 : Math.max(0, p.New || 0)), 0);
}
/** Why an auto-sync run was skipped (Go's code) as a settings.* key. */
export const skipKey = (code: string) => (code === 'sign_in' ? 'skip_sign_in' : 'skip_other');

/* ── auto-sync per playlist ──────────────────────────────────────────────────────────────────────────────────── */
/** A playlist's identity across the library URL and the stored tracked link: the last path segment, no query. */
export const playlistKey = (u: string) => String(u || '').split(/[?#]/)[0].replace(/\/+$/, '').split('/').pop() ?? ''; // Spotify ids are case-sensitive base62
export const trackedFor = (url: string, list: Tracked[]) => list.find((t) => playlistKey(t.URL) === playlistKey(url));

/** Switching auto-sync on for a new playlist tracks it (Go loads it once and remembers its tracks); otherwise it
 *  flips the stored switch. Switching off an untracked playlist does nothing. */
export async function setSync(url: string, on: boolean, list: Tracked[], api: { track: (u: string) => Promise<unknown>; setEnabled: (u: string, on: boolean) => Promise<unknown> }) {
  const t = trackedFor(url, list);
  if (!t) { if (on) await api.track(url); return; }
  await api.setEnabled(t.URL, on);
}

/** Generated playlists (Discover Weekly, Release Radar…) are replaced wholesale each week, so auto-sync would fetch a
 *  whole new playlist every run: the switch is not offered, except to switch off one already synced (an import). */
export const canSync = (p: { Algorithmic?: boolean }, tr?: Tracked) => !p.Algorithmic || !!tr?.SyncEnabled;

/* ── Sources & sync settings ─────────────────────────────────────────────────────────────────────────────────── */
export const SOURCE_LABELS: Record<string, string> = {
  deezer: 'Deezer', tidal: 'TIDAL', amazon: 'Amazon Music', qobuz: 'Qobuz', apple: 'Apple Music', youtube: 'YouTube Music',
  jiosaavn: 'JioSaavn', netease: 'NetEase Cloud Music', netease_flac: 'NetEase FLAC',
};
/** The source switches show "in use"; the stored list is what is skipped. The last source in use cannot be switched off. */
export function toggleSource(all: string[], disabled: string[], id: string, use: boolean): string[] {
  const off = new Set(disabled);
  if (use) off.delete(id); else off.add(id);
  if (all.every((x) => off.has(x))) return disabled.slice();
  return all.filter((x) => off.has(x));
}

// Day names come from Intl (English, as the rest of the app); 2024-01-01 was a Monday.
const dayName = (i: number, weekday: 'short' | 'long') => new Intl.DateTimeFormat('en', { weekday, timeZone: 'UTC' }).format(new Date(Date.UTC(2024, 0, 1 + i)));
export const DAYS = Array.from({ length: 7 }, (_, i) => dayName(i, 'short'));
export const DAY_NAMES = Array.from({ length: 7 }, (_, i) => dayName(i, 'long'));
/** Days are Go's bitmask: Monday = bit 0 ... Sunday = bit 6. At least one day stays on. */
export const hasDay = (mask: number, i: number) => ((mask >> i) & 1) === 1;
export function toggleDay(mask: number, i: number): number { const m = (mask ^ (1 << i)) & 127; return m === 0 ? mask : m; }

export const timeValue = (h: number, m: number) => `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`;
export function parseTime(v: string): { h: number; m: number } | null {
  const r = /^(\d{1,2}):(\d{2})/.exec(String(v || ''));
  if (!r) return null;
  const h = +r[1], m = +r[2];
  return h <= 23 && m <= 59 ? { h, m } : null;
}

/** Common Apple Music storefronts; Go accepts any two-letter code, so a stored one not listed is shown too.
 *  Names come from Intl.DisplayNames (English); a code it does not know shows as itself.
 *  storefronts() returns them sorted alphabetically by that name. */
export const STOREFRONT_CODES = ['us', 'gb', 'ca', 'au', 'nz', 'ie', 'de', 'fr', 'es', 'it', 'nl', 'be', 'ch', 'at', 'se', 'no', 'dk', 'fi', 'pl', 'pt',
  'br', 'mx', 'ar', 'cl', 'co', 'in', 'jp', 'kr', 'tw', 'hk', 'sg', 'ph', 'id', 'tr', 'za', 'ae', 'sa', 'il'];
export function countryName(code: string): string {
  try { return new Intl.DisplayNames(['en'], { type: 'region' }).of(code.toUpperCase()) ?? code.toUpperCase(); } catch { return code.toUpperCase(); }
}
export function storefronts(cur: string): [string, string][] {
  const c = String(cur || '').toLowerCase();
  const codes = /^[a-z]{2}$/.test(c) && !STOREFRONT_CODES.includes(c) ? [...STOREFRONT_CODES, c] : STOREFRONT_CODES;
  return codes.map((k): [string, string] => [k, countryName(k)]).sort((a, b) => a[1].localeCompare(b[1], 'en'));
}
