// Theme (HANDOFF_ui §5.1): dark is the product, light is secondary, system follows the OS. Sets
// <html data-theme> to the RESOLVED 'dark' | 'light' (ui.css keys on it); the choice is kept per computer.
import { writable } from 'svelte/store';

export type ThemePref = 'dark' | 'light' | 'system';
const KEY = 'antra.free.theme';
const LIGHT_Q = '(prefers-color-scheme: light)';

const read = (k: string): string | null => { try { return localStorage.getItem(k); } catch { return null; } };
const write = (k: string, v: string) => { try { localStorage.setItem(k, v); } catch { /* private mode: lasts this session */ } };

export function getThemePref(): ThemePref {
  const v = read(KEY);
  return v === 'light' || v === 'system' ? v : 'dark';
}

/** The theme a preference shows: system asks the OS (no matchMedia = dark). */
export function resolveTheme(p: ThemePref): 'dark' | 'light' {
  if (p !== 'system') return p;
  try { return matchMedia(LIGHT_Q).matches ? 'light' : 'dark'; } catch { return 'dark'; }
}

export const themePref = writable<ThemePref>('dark');
export const theme = writable<'dark' | 'light'>('dark');

function apply(p: ThemePref) {
  const t = resolveTheme(p);
  theme.set(t);
  try { document.documentElement.dataset.theme = t; } catch { /* no document */ }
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

