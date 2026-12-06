// Settings > Appearance "Custom colours": the user's own values for the ui.css :root tokens. Only `--token: value;`
// declarations are accepted, for tokens ui.css defines, with a colour (#hex, rgb()/hsl()/oklch()/oklab() of numbers)
// or, for the radius tokens, a length. Anything else (url(, @rules, expression, </style, backslashes, braces, other
// properties) refuses the whole text, so nothing but those tokens can ever reach the page. Applied as one <style>.

/** The ui.css `:root` tokens a user may set (test_usertheme.cjs checks each still exists there). */
export const COLOR_TOKENS = ['--ground', '--surface', '--raised', '--hover', '--rule', '--control', '--ink', '--ink-2', '--ink-3', '--nav',
  '--invert-bg', '--invert-ink', '--negative', '--scrim'] as const;
export const RADIUS_TOKENS = ['--r-cover-s', '--r-cover-m', '--r-cover-l', '--r-input', '--r-pill'] as const;
const COLOR = new Set<string>(COLOR_TOKENS), RADIUS = new Set<string>(RADIUS_TOKENS);

export const THEME_KEY = 'antra.free.usertheme';
export const STYLE_ID = 'user-theme-style';
export const MAX_LEN = 8192;

const N = String.raw`[+-]?(?:\d+\.?\d*|\.\d+)(?:%|deg|turn|rad)?`;
const FN = new RegExp(String.raw`^(?:rgba?|hsla?|oklch|oklab)\(\s*${N}(?:\s*[,\s]\s*${N}){2}(?:\s*[,/]\s*${N})?\s*\)$`, 'i');
const HEX = /^#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i;
const LEN = /^(?:0|(?:\d+\.?\d*|\.\d+)(?:px|rem|em|%))$/;
const BANNED = /url\s*\(|@|expression|<\/?style|\\|[{}<>"'`]|!important|\/\*|\*\//i;

export const isColor = (v: string) => HEX.test(v) || FN.test(v);
export const isLength = (v: string) => LEN.test(v) && parseFloat(v) <= 999;

export interface Parsed { decls: [string, string][]; errors: string[] }

/** Strict parse. A `:root { ... }` wrapper (an exported file) is unwrapped first. Any error = nothing applies. */
export function parseTheme(text: string): Parsed {
  const errors: string[] = [];
  if (text.length > MAX_LEN) return { decls: [], errors: [`Too long (at most ${MAX_LEN} characters).`] };
  let body = text;
  const wrap = /^\s*:root\s*\{([^{}]*)\}\s*$/.exec(text);
  if (wrap) body = wrap[1];
  if (BANNED.test(body)) return { decls: [], errors: ['Only --token: value; lines are allowed (no url(), @, comments, quotes, braces or backslashes).'] };
  const decls: [string, string][] = [];
  const seen = new Set<string>();
  const parts = body.split(';');
  const last = parts.pop()!.trim(); // after the final ; there must be nothing
  if (last) errors.push(`"${last.slice(0, 40)}" needs a ; at the end.`);
  for (const raw of parts) {
    const d = raw.trim();
    const m = /^(--[a-z0-9-]+)\s*:\s*(.+)$/i.exec(d);
    if (!m) { errors.push(`"${d.slice(0, 40)}" is not a --token: value; line.`); continue; }
    const [, name, v] = m, value = v.trim();
    if (!COLOR.has(name) && !RADIUS.has(name)) { errors.push(`${name} is not a token you can set.`); continue; }
    if (COLOR.has(name) ? !isColor(value) : !isLength(value)) { errors.push(`${name}: ${COLOR.has(name) ? 'needs a colour (#hex, rgb(), hsl(), oklch())' : 'needs a length (px, rem, em, %)'}.`); continue; }
    if (seen.has(name)) { errors.push(`${name} is set twice.`); continue; }
    seen.add(name);
    decls.push([name, value]);
  }
  return errors.length ? { decls: [], errors } : { decls, errors };
}

/** The <style> text: beats ui.css's light-theme rules (:root[data-theme=...]) by specificity, in either theme. */
export const cssOf = (decls: [string, string][]) => (decls.length ? `:root:root:root{${decls.map(([k, v]) => `${k}:${v};`).join('')}}` : '');
/** The exported file. */
export const fileOf = (decls: [string, string][]) => `:root {\n${decls.map(([k, v]) => `  ${k}: ${v};`).join('\n')}\n}\n`;

type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;
const store = (): Store | null => { try { return localStorage; } catch { return null; } };

/** Put the decls on the page (or take them off). */
export function applyCss(decls: [string, string][], doc: Document = document): void {
  let el = doc.getElementById(STYLE_ID) as HTMLStyleElement | null;
  const css = cssOf(decls);
  if (!css) { el?.remove(); return; }
  if (!el) { el = doc.createElement('style'); el.id = STYLE_ID; doc.head.appendChild(el); }
  el.textContent = css; // text, never markup
}

/** Startup: the saved text, applied only when it still parses clean. */
export function applyUserTheme(s: Store | null = store(), doc?: Document): void {
  applyCss(parseTheme(s?.getItem(THEME_KEY) || '').decls, doc); // any error = no decls
}

/** Save + apply. Returns the errors (nothing changes when there are any). */
export function saveUserTheme(text: string, s: Store | null = store(), doc?: Document): string[] {
  const p = parseTheme(text);
  if (p.errors.length) return p.errors;
  try { if (p.decls.length) s?.setItem(THEME_KEY, text); else s?.removeItem(THEME_KEY); } catch { /* this session only */ }
  applyCss(p.decls, doc);
  return [];
}

export function resetUserTheme(s: Store | null = store(), doc?: Document): void {
  try { s?.removeItem(THEME_KEY); } catch { /* blocked */ }
  applyCss([], doc);
}
