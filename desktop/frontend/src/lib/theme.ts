// Theme (HANDOFF_ui §5.1): dark is the product, light is secondary, system follows the OS; the named themes below are
// complete token sets (styles/themes.css, keyed on <html data-palette>). <html data-theme> is always the RESOLVED
// 'dark' | 'light' (ui.css and the components key on it), a named theme's own scheme included. The choice is kept per
// computer; the scheme of a named theme is kept too so index.html can set both before the first paint.
import { writable } from 'svelte/store';

/** The named themes, in picker order. Each id has a block in styles/themes.css (test_themes.cjs checks both). */
export const THEMES = [
  { id: 'plum', label: 'Oat & Plum', scheme: 'light' },
  { id: 'cobalt', label: 'Cobalt Paper', scheme: 'light' },
  { id: 'bordeaux', label: 'Bordeaux', scheme: 'light' },
  { id: 'teal', label: 'Teal & Coral', scheme: 'dark' },
  { id: 'forest', label: 'Forest', scheme: 'dark' },
  { id: 'midnight', label: 'Midnight', scheme: 'dark' },
  { id: 'aubergine', label: 'Aubergine', scheme: 'dark' },
] as const;
export type NamedTheme = (typeof THEMES)[number]['id'];
export type ThemePref = 'dark' | 'light' | 'system' | NamedTheme;
const KEY = 'antra.free.theme';
export const SCHEME_KEY = 'antra.free.theme.scheme';
const LIGHT_Q = '(prefers-color-scheme: light)';

const read = (k: string): string | null => { try { return localStorage.getItem(k); } catch { return null; } };
const write = (k: string, v: string) => { try { localStorage.setItem(k, v); } catch { /* private mode: lasts this session */ } };
const named = (v: string | null) => THEMES.find((x) => x.id === v);

export function getThemePref(): ThemePref {
  const v = read(KEY);
  return v === 'light' || v === 'system' || named(v) ? (v as ThemePref) : 'dark';
}

/** The scheme a preference shows: a named theme its own, system asks the OS (no matchMedia = dark). */
export function resolveTheme(p: ThemePref): 'dark' | 'light' {
  const n = named(p);
  if (n) return n.scheme;
  if (p !== 'system') return p as 'dark' | 'light';
  try { return matchMedia(LIGHT_Q).matches ? 'light' : 'dark'; } catch { return 'dark'; }
}

export const themePref = writable<ThemePref>('dark');
export const theme = writable<'dark' | 'light'>('dark');

function apply(p: ThemePref) {
  const t = resolveTheme(p);
  theme.set(t);
  if (named(p)) write(SCHEME_KEY, t);
  try {
    const d = document.documentElement.dataset;
    d.theme = t;
    if (named(p)) d.palette = p; else delete d.palette;
  } catch { /* no document */ }
}

export function setThemePref(p: ThemePref): void {
  write(KEY, p);
  themePref.set(p);
  apply(p);
}

/** Call once at startup: applies the stored choice and follows the OS while the choice is system. */
export function initTheme(): void {
  const p = getThemePref();
  themePref.set(p);
  apply(p);
  try { matchMedia(LIGHT_Q).addEventListener('change', () => { if (getThemePref() === 'system') apply('system'); }); } catch { /* no matchMedia */ }
}


/** The sidebar light/dark switch: the opposite of what shows now, as a plain dark or light choice (a named theme or
 *  system is left for the other scheme; Settings > Appearance picks them back). */
export function toggleScheme(): void {
  setThemePref(resolveTheme(getThemePref()) === 'dark' ? 'light' : 'dark');
}
