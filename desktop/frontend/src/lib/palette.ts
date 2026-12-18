// The command palette's logic (C6-R4): link detection, fuzzy ranking, the keyboard model, the command list, and the
// small app-only preferences it edits (sound). Pure apart from localStorage and the two hand-over stores below.
import { writable } from 'svelte/store';
import { AREAS, type SettingRow } from './settingsCatalog';
import type { RName } from './route';
import { FONTS } from './fonts';
import { THEMES, type ThemePref } from './theme';

/** Hand-over to the Downloads view: "Preview this link" writes the link here and goes to the download route; the view
 *  reads it, previews it and sets it back to null. */
export const pendingLink = writable<string | null>(null);
/** The palette is on screen: views hold dialogs that would open over it and eat its typing. */
export const paletteShown = writable(false);
/** Hand-over to the Settings view: a "jump" command writes the catalog key here; the view scrolls to it, flashes it and
 *  sets it back to null. */
export const flashSetting = writable<string | null>(null);
/** Hand-over to the Downloads view for commands that live there ('open-log' | 'export'); the view runs it and sets null. */
export const pendingCmd = writable<'open-log' | 'export' | null>(null);
/** Hand-over to My Library (open the connect dialog for a service) and History (ask to clear); the view runs it and sets null. */
export type ViewCmd = 'connect:spotify' | 'connect:apple' | 'clear-history';
export const pendingView = writable<ViewCmd | null>(null);

/* ── sound preferences (read by Downloads when a whole job ends) ─────────────────────────────────────────────────── */
export type SoundName = 'off' | 'crystal' | 'pluck' | 'blip';
export const SOUNDS: SoundName[] = ['off', 'crystal', 'pluck', 'blip'];
export const SOUND_KEY = 'antra.free.sound', VOLUME_KEY = 'antra.free.soundvol';
const get = (k: string): string | null => { try { return localStorage.getItem(k); } catch { return null; } };
const put = (k: string, v: string) => { try { localStorage.setItem(k, v); } catch { /* this session only */ } };
export const getSound = (): SoundName => { const v = get(SOUND_KEY) as SoundName; return SOUNDS.includes(v) ? v : 'crystal'; };
export const setSound = (n: string): SoundName => { const v = SOUNDS.includes(n as SoundName) ? (n as SoundName) : 'crystal'; put(SOUND_KEY, v); return v; };
export function getSoundVol(): number { const n = Number(get(VOLUME_KEY)); return get(VOLUME_KEY) !== null && Number.isFinite(n) ? Math.max(0, Math.min(100, Math.round(n))) : 70; }
export function setSoundVol(n: number): number { const v = Math.max(0, Math.min(100, Math.round(Number(n) || 0))); put(VOLUME_KEY, String(v)); return v; }

/* ── links ───────────────────────────────────────────────────────────────────────────────────────────────────────── */
// The exact hosts of desktop/internal/links (the Go parser): keep the two lists identical.
const AMAZON_TLDS = ['com', 'co.uk', 'de', 'fr', 'it', 'es', 'co.jp', 'com.au', 'ca', 'in', 'com.br', 'com.mx'];
const HOSTS = new Set([
  'open.spotify.com', 'spotify.link', 'music.apple.com',
  'tidal.com', 'www.tidal.com', 'listen.tidal.com', 'play.tidal.com', 'tidal.link',
  'open.qobuz.com', 'play.qobuz.com', 'www.qobuz.com', 'qobuz.com',
  'deezer.com', 'www.deezer.com', 'link.deezer.com', 'deezer.page.link',
  'soundcloud.com', 'www.soundcloud.com', 'm.soundcloud.com', 'on.soundcloud.com', 'music.youtube.com',
  ...AMAZON_TLDS.map((t) => 'music.amazon.' + t),
]);
/** The text as a link the engine can read, or null. Only https (or a spotify: uri), a known music host, no credentials. */
export function asLink(text: string): string | null {
  const s = String(text || '').trim();
  if (!s || /\s/.test(s) || s.length > 2048) return null;
  if (/^spotify:(album|playlist|track|artist):[A-Za-z0-9]{22}$/.test(s)) return s;
  try {
    const u = new URL(s);
    return u.protocol === 'https:' && !u.username && !u.password && HOSTS.has(u.hostname.toLowerCase()) ? s : null;
  } catch { return null; }
}

/* ── fuzzy ranking ───────────────────────────────────────────────────────────────────────────────────────────────── */
/** -1 = no match. Higher is better: a substring beats a word-start run beats scattered letters; shorter text wins ties. */
export function fuzzy(query: string, text: string): number {
  const q = query.trim().toLowerCase(), s = text.toLowerCase();
  if (!q) return 0;
  const at = s.indexOf(q);
  if (at >= 0) return 1000 - at * 2 - (s.length - q.length) * 0.1 + (at === 0 || /\W/.test(s[at - 1]) ? 60 : 0);
  let i = 0, score = 0, prev = -2;
  for (const ch of q) {
    if (ch === ' ') continue;
    const j = s.indexOf(ch, i);
    if (j < 0) return -1;
    score += (j === prev + 1 ? 8 : 1) + (j === 0 || /\W/.test(s[j - 1]) ? 6 : 0);
    prev = j; i = j + 1;
  }
  return 100 + score - (s.length - q.length) * 0.1;
}

export interface Command { key: string; group: string; title: string; sub?: string; icon?: 'search' | 'link' | 'history'; run: () => void }
/** Commands matching the query, best first (all of them, in list order, for an empty query), at most `max`. */
export function rank(cmds: Command[], query: string, max = 12): Command[] {
  if (!query.trim()) return cmds.slice(0, max);
  return cmds.map((c, i) => ({ c, i, s: fuzzy(query, `${c.title} ${c.group} ${c.sub ?? ''}`) })).filter((x) => x.s >= 0)
    .sort((a, b) => b.s - a.s || a.i - b.i).slice(0, max).map((x) => x.c);
}

/* ── keyboard ────────────────────────────────────────────────────────────────────────────────────────────────────── */
export type PKey = 'up' | 'down' | 'first' | 'last' | 'run' | 'close' | null;
export function paletteKey(e: { key: string; ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean; altKey?: boolean; isComposing?: boolean }): PKey {
  if (e.isComposing || e.altKey) return null;
  const mod = !!(e.ctrlKey || e.metaKey);
  switch (e.key) {
    case 'ArrowDown': return mod ? 'last' : 'down';
    case 'ArrowUp': return mod ? 'first' : 'up';
    case 'Enter': return e.shiftKey ? null : 'run';
    case 'Escape': return 'close';
  }
  return null;
}
/** Next selection in a list of n (-1 = none): wraps both ways. */
export function move(sel: number, key: PKey, n: number): number {
  if (n <= 0) return -1;
  if (key === 'first') return 0;
  if (key === 'last') return n - 1;
  if (key === 'down') return sel < 0 || sel >= n - 1 ? 0 : sel + 1;
  if (key === 'up') return sel <= 0 ? n - 1 : sel - 1;
  return Math.min(sel, n - 1);
}
/** What Enter runs: the highlighted option; with none highlighted only a pasted link (its one option) runs. */
export const runIndex = (sel: number, opts: Command[]): number => (sel >= 0 && sel < opts.length ? sel : opts.length && opts[0].key === 'link' ? 0 : -1);
/** Highlight after the text changes: typing marks the first row (Enter runs it); empty text marks nothing. */
export const firstSel = (text: string, n: number): number => (text.trim() && n > 0 ? 0 : -1);
export const target = (sel: number, n: number): number => (n <= 0 ? -1 : sel >= 0 && sel < n ? sel : 0);

/* ── the command list ────────────────────────────────────────────────────────────────────────────────────────────── */
export interface Acts {
  go: (name: RName, id?: string) => void;
  setTheme: (id: ThemePref) => void;
  setFont: (id: string) => void;
  setMotion: (id: 'auto' | 'full' | 'calm' | 'still') => void;
  setArtwork: (on: boolean) => void;
  setSound: (id: SoundName) => void;   // also plays it, so the choice is heard
  setVolume: (v: number) => void;      // also plays it
  setFormat: (id: string) => void;
  signOut: () => void;
  event: (cmd: 'open-log' | 'export') => void;
  jump: (row: SettingRow) => void;
  view: (cmd: ViewCmd) => void;    // a hand-over to My Library or History
  syncNow: () => void;              // auto-sync every tracked playlist now
}
export interface Labels { [k: string]: string }

/** Every command the palette offers. `L` supplies the words (locales/en/palette.json), `formats` is [id, label][]. */
export function buildCommands(a: Acts, L: (k: string, v?: Record<string, unknown>) => string, rows: SettingRow[], formats: [string, string][], signedIn = true): Command[] {
  const out: Command[] = [];
  const add = (key: string, group: string, title: string, run: () => void, sub?: string, icon?: Command['icon']) => out.push({ key, group: L('palette.g.' + group), title, run, sub, icon });
  add('go:download', 'go', L('palette.go_download'), () => a.go('download'));
  add('go:settings', 'go', L('palette.go_settings'), () => a.go('settings'));
  add('go:start', 'go', L('palette.go_start'), () => a.go('start'));
  add('go:account', 'go', L('palette.go_account'), () => a.go('settings', 'account'));
  add('go:about', 'go', L('palette.go_about'), () => a.go('settings', 'about'));
  add('go:search', 'go', L('palette.go_search'), () => a.go('search'));
  add('go:discover', 'go', L('palette.go_discover'), () => a.go('discover'));
  add('go:mylibrary', 'go', L('palette.go_mylibrary'), () => a.go('mylibrary'));
  add('go:local', 'go', L('palette.go_local'), () => a.go('local'));
  add('go:history', 'go', L('palette.go_history'), () => a.go('history'));
  add('go:analyzer', 'go', L('palette.go_analyzer'), () => a.go('tools', 'analyzer'));
  add('go:availability', 'go', L('palette.go_availability'), () => a.go('tools', 'availability'));
  add('connect:spotify', 'app', L('palette.connect_spotify'), () => a.view('connect:spotify'));
  add('connect:apple', 'app', L('palette.connect_apple'), () => a.view('connect:apple'));
  add('syncnow', 'app', L('palette.sync_now'), () => a.syncNow());
  add('history:clear', 'app', L('palette.clear_history'), () => a.view('clear-history'));
  for (const [id, label] of formats) add('format:' + id, 'format', L('palette.format', { name: label }), () => a.setFormat(id));
  for (const id of ['dark', 'light', 'system'] as const) add('theme:' + id, 'theme', L('palette.theme_' + id), () => a.setTheme(id));
  for (const th of THEMES) add('theme:' + th.id, 'theme', L('palette.theme_named', { name: th.label }), () => a.setTheme(th.id));
  add('art:on', 'theme', L('palette.artwork_on'), () => a.setArtwork(true));
  add('art:off', 'theme', L('palette.artwork_off'), () => a.setArtwork(false));
  for (const f of FONTS) add('font:' + f.id, 'font', L('palette.font', { name: f.label }), () => a.setFont(f.id));
  for (const id of ['auto', 'full', 'calm', 'still'] as const) add('motion:' + id, 'motion', L('palette.motion_' + id), () => a.setMotion(id));
  for (const id of SOUNDS) add('sound:' + id, 'sound', L('palette.sound_' + id), () => a.setSound(id));
  for (const v of [25, 50, 75, 100]) add('vol:' + v, 'sound', L('palette.volume', { value: v }), () => a.setVolume(v));
  add('log', 'app', L('palette.open_log'), () => a.event('open-log'), undefined, 'history');
  add('export', 'app', L('palette.export'), () => a.event('export'));
  if (signedIn) add('signout', 'app', L('palette.sign_out'), () => a.signOut());
  for (const r of rows) add('set:' + r.key, 'setting', r.label, () => a.jump(r), AREAS.find((x) => x.id === r.area)?.label ?? r.area);
  return out;
}

/** What Enter does with the text: a link previews, otherwise the best command. The list shown for the text. */
export function optionsFor(cmds: Command[], text: string, preview: (link: string) => void, L: (k: string) => string): Command[] {
  const link = asLink(text);
  if (link) return [{ key: 'link', group: '', title: L('palette.preview_link'), sub: link.length > 80 ? link.slice(0, 77) + '...' : link, icon: 'link', run: () => preview(link) }];
  return rank(cmds, text);
}
