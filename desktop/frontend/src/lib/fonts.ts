// Fonts (C6-R6): Geist (default, shipped), System, Nunito and OpenDyslexic (C7-R13). The picker reads this list, so adding a face later is one row.
// The choice sets --font on <html> (ui.css defines the Geist stack); Geist removes the override.
import { writable } from 'svelte/store';

export type FontId = 'geist' | 'system' | 'nunito' | 'opendyslexic';
export const FONTS: { id: FontId; label: string; stack: string | null }[] = [
  { id: 'geist', label: 'Geist', stack: null },
  { id: 'system', label: 'System', stack: "system-ui, -apple-system, 'Segoe UI', sans-serif" },
  { id: 'nunito', label: 'Nunito', stack: "'Nunito', system-ui, sans-serif" },
  { id: 'opendyslexic', label: 'OpenDyslexic', stack: "'OpenDyslexic', system-ui, sans-serif" },
];
export const FONT_KEY = 'antra.free.font';

const read = (): string | null => { try { return localStorage.getItem(FONT_KEY); } catch { return null; } };
export const getFont = (): FontId => (FONTS.find((f) => f.id === read())?.id ?? 'geist');
export const fontPref = writable<FontId>('geist');

function apply(id: FontId) {
  fontPref.set(id);
  try {
    const st = document.documentElement.style, s = FONTS.find((f) => f.id === id)?.stack;
    if (s) st.setProperty('--font', s); else st.removeProperty('--font');
  } catch { /* no document */ }
}

export function setFont(id: string): void {
  const f = FONTS.find((x) => x.id === id) ?? FONTS[0];
  try { localStorage.setItem(FONT_KEY, f.id); } catch { /* private mode: lasts this session */ }
  apply(f.id);
}

/** Applies the stored font; safe to call more than once. */
export function initFont(): void { apply(getFont()); }
