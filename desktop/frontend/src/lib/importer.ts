// Import from the old Antra (C7-R12): what the one-time prompt decides, and how the old look (Go returns it as
// AppPrefs) lands in this app's localStorage. The old files are never touched; Go copies settings, history,
// tracked playlists and the two My Library credentials.

export type Offer = { Available: boolean; HasSettings: boolean; HasHistory: boolean; HasTracked: boolean; HasAccounts: boolean; Already: boolean };
export type AppPrefs = { theme?: string; mode?: string; font?: string; custom_base?: string; custom_accent?: string; notify_sound?: string; notify_volume?: number | null; preview_volume?: number | null };
export type Report = { Settings: number; History: number; Tracked: number; Accounts: string[] | null; AppPrefs: AppPrefs | null; Err: string };
type Store = { getItem(k: string): string | null; setItem(k: string, v: string): void };

/** Set once the prompt has been shown by itself, so it never comes back unasked (Settings > About still offers it). */
export const OFFERED_KEY = 'antra.free.importoffered';

/** Show the prompt by itself only when there is something to import, it was never imported, and never offered. */
export function shouldOffer(o: Offer | null, s: Store | null): boolean {
  if (!o || !o.Available || o.Already) return false;
  try { return s?.getItem(OFFERED_KEY) !== '1'; } catch { return true; }
}
/** Opened on request (Settings > About), the prompt asks Go once per opening: a failed read waits for "Try again"
 *  instead of asking again by itself (the effect that calls this would otherwise loop on a failure). */
export const needsCheck = (s: { open: boolean; auto: boolean; checked: boolean; checking: boolean }) => s.open && !s.auto && !s.checked && !s.checking;
export function markOffered(s: Store | null): void { try { s?.setItem(OFFERED_KEY, '1'); } catch { /* this session only */ } }

// The old app's fixed colour themes. This app has one fixed look plus the Artwork theme, so any of these maps to
// "Artwork theme off", "artwork" maps to on, and a name not listed is ignored.
const OLD_FIXED = ['antra', 'graphite', 'ocean', 'ember', 'sunset', 'linen', 'spotify', 'apple-music', 'tidal', 'qobuz', 'deezer', 'amazon-music', 'custom'];
const FONTS = ['geist', 'system', 'nunito', 'opendyslexic'];
const SOUNDS = ['off', 'crystal', 'pluck', 'blip'];

export type Look = { theme?: 'dark' | 'light' | 'system'; artwork?: boolean; font?: string; sound?: string; soundvol?: number };

/** Old look -> this app's choices; values with no counterpart are left out. */
export function mapAppPrefs(p: AppPrefs | null | undefined): Look {
  const o: Look = {};
  if (!p) return o;
  const mode = String(p.mode ?? '').toLowerCase();
  if (mode === 'dark' || mode === 'light') o.theme = mode;
  else if (mode === '' || mode === 'system') { if (p.mode !== undefined) o.theme = 'system'; }
  const th = String(p.theme ?? '').toLowerCase();
  if (th === 'artwork') o.artwork = true;
  else if (OLD_FIXED.includes(th)) o.artwork = false;
  const f = String(p.font ?? '').toLowerCase().replace(/[\s_-]/g, '');
  if (FONTS.includes(f)) o.font = f;
  const s = String(p.notify_sound ?? '').toLowerCase();
  if (SOUNDS.includes(s)) o.sound = s;
  if (typeof p.notify_volume === 'number' && Number.isFinite(p.notify_volume)) o.soundvol = Math.max(0, Math.min(100, Math.round(p.notify_volume)));
  return o;
}

/** The antra.free.* keys the look is kept under (the same keys theme.ts, artworkTheme.ts, fonts.ts and palette.ts read). */
export function writeLook(l: Look, s: Store): Record<string, string> {
  const w: Record<string, string> = {};
  if (l.theme) w['antra.free.theme'] = l.theme;
  if (l.artwork !== undefined) w['antra.free.artworktheme'] = l.artwork ? 'on' : 'off';
  if (l.font) w['antra.free.font'] = l.font;
  if (l.sound) w['antra.free.sound'] = l.sound;
  if (l.soundvol !== undefined) w['antra.free.soundvol'] = String(l.soundvol);
  for (const [k, v] of Object.entries(w)) { try { s.setItem(k, v); } catch { /* this session only */ } }
  return w;
}
