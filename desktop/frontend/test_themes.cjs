/* Named themes (src/styles/themes.css + THEMES in src/lib/theme.ts) and the built-in Dark/Light (src/styles/ui.css):
   every theme is a complete token set and passes WCAG AA, computed here from the CSS itself:
   - text 4.5:1: --ink/--ink-2/--ink-3/--nav on --ground/--surface/--raised/--hover; --invert-ink on --invert-bg;
     --negative/--positive on --ground/--surface/--raised; --ink on --control (menu hover) and on --light-dim (selection).
   - controls 3:1: the focus ring/accent --light on --ground/--surface/--raised; --caution (status dots/icons) on
     --ground/--surface; the primary pill --invert-bg on --ground/--surface.
   Prints each theme's lowest ratios. `--report` prints every pair. Run: node test_themes.cjs (from frontend).
   ANTRA_SRC points at another src tree (test_themes_negctl.cjs). */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.ANTRA_SRC || path.join(__dirname, 'src');
const css = fs.readFileSync(path.join(SRC, 'styles/themes.css'), 'utf8');
const ui = fs.readFileSync(path.join(SRC, 'styles/ui.css'), 'utf8');
const load = (f) => { const box = { module: { exports: {} }, console }; vm.runInNewContext(esbuild.buildSync({ entryPoints: [path.join(SRC, f)], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text, box); return box.module.exports; };
const { THEMES } = load('lib/theme.ts');
const { COLOR_TOKENS } = load('lib/usertheme.ts');
const results = [];
const expect = (name, cond) => results.push([name, !!cond]);
const REPORT = process.argv.includes('--report');

/* ── colour maths: sRGB hex/rgb(), oklch, oklab mix, WCAG luminance ─────────────────────────────────────────────── */
const lin = (c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
const gam = (c) => (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055);
const clamp = (x) => Math.min(1, Math.max(0, x));
function parse(v) { // -> [r,g,b] 0..1 (sRGB, gamma)
  v = v.trim();
  let m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(v);
  if (m) { const h = m[1].length === 3 ? [...m[1]].map((c) => c + c).join('') : m[1]; return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16) / 255); }
  m = /^rgb\(\s*([\d.]+)\s+([\d.]+)\s+([\d.]+)/i.exec(v);
  if (m) return [m[1], m[2], m[3]].map((x) => Number(x) / 255);
  throw new Error('cannot read colour ' + v);
}
function toLab([r, g, b]) {
  [r, g, b] = [r, g, b].map(lin);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b), m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b), s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s];
}
function fromLab([L, a, b]) {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3, m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3, s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s].map((x) => clamp(gam(x)));
}
const oklch = (L, C, H) => fromLab([L, C * Math.cos((H * Math.PI) / 180), C * Math.sin((H * Math.PI) / 180)]);
const mix = (a, b, p) => { const A = toLab(a), B = toLab(b); return fromLab(A.map((x, i) => x * (1 - p) + B[i] * p)); };
const lum = (c) => { const [r, g, b] = c.map(lin); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
const ratio = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
const hex = (c) => '#' + c.map((x) => Math.round(x * 255).toString(16).padStart(2, '0')).join('');
expect('maths: white on black is 21:1', Math.abs(ratio([1, 1, 1], [0, 0, 0]) - 21) < 1e-9);
expect('maths: #777 on #fff is 4.48:1', Math.abs(ratio(parse('#777'), parse('#fff')) - 4.48) < 0.01);
expect('maths: oklch(1 0 0) is white', hex(oklch(1, 0, 0)) === '#ffffff');

/* ── the blocks ──────────────────────────────────────────────────────────────────────────────────────────────────── */
const decls = (body) => Object.fromEntries([...body.matchAll(/(--[a-z0-9-]+|color-scheme)\s*:\s*([^;]+);/g)].map((m) => [m[1], m[2].trim()]));
function block(id) {
  const m = new RegExp(String.raw`:root\[data-palette='${id}'\][^{]*\{([^}]*)\}`).exec(css);
  return m ? decls(m[1]) : null;
}
const NEEDED = [...COLOR_TOKENS, '--positive', '--caution', '--light-l', '--light-c', '--light-h', '--light-h2', 'color-scheme'];

/** Every pair of one token set; true when all pass. `accent` is the resolved --light, `dim` the selection colour. */
function evaluate(name, t, accent, dim) {
  const c = (k) => parse(t[k]);
  const pairs = [];
  const P = (need, fg, bg, what) => pairs.push({ need, r: ratio(fg, bg), what });
  const SURF = ['--ground', '--surface', '--raised', '--hover'];
  for (const f of ['--ink', '--ink-2', '--ink-3', '--nav']) for (const b of SURF) P(4.5, c(f), c(b), `${f} on ${b}`);
  P(4.5, c('--invert-ink'), c('--invert-bg'), '--invert-ink on --invert-bg');
  for (const f of ['--negative', '--positive']) for (const b of ['--ground', '--surface', '--raised']) P(4.5, c(f), c(b), `${f} on ${b}`);
  P(4.5, c('--ink'), c('--control'), '--ink on --control');
  P(4.5, c('--ink'), dim, '--ink on the selection');
  for (const b of ['--ground', '--surface', '--raised']) P(3, accent, c(b), `focus/accent on ${b}`);
  for (const b of ['--ground', '--surface']) P(3, c('--caution'), c(b), `--caution on ${b}`);
  for (const b of ['--ground', '--surface']) P(3, c('--invert-bg'), c(b), `--invert-bg on ${b}`);
  const fails = pairs.filter((p) => p.r < p.need);
  const low = (need) => pairs.filter((p) => p.need === need).reduce((a, p) => (p.r < a.r ? p : a));
  const t1 = low(4.5), t2 = low(3);
  console.log(`  ${name.padEnd(10)} text >= ${t1.r.toFixed(2)}:1 (${t1.what}), controls >= ${t2.r.toFixed(2)}:1 (${t2.what}), accent ${hex(accent)}`);
  if (REPORT) pairs.forEach((p) => console.log(`      ${p.r.toFixed(2).padStart(5)}  ${p.r >= p.need ? 'ok  ' : 'FAIL'} ${p.what}`));
  fails.forEach((p) => console.log(`      FAIL ${p.what}: ${p.r.toFixed(2)} < ${p.need}`));
  return fails.length === 0;
}

console.log('named themes:');
expect('at least six named themes', THEMES.length >= 6);
expect('both schemes offered', THEMES.some((x) => x.scheme === 'light') && THEMES.some((x) => x.scheme === 'dark'));
expect('ids are unique', new Set(THEMES.map((x) => x.id)).size === THEMES.length);
expect('no id collides with a built-in choice', THEMES.every((x) => !['dark', 'light', 'system'].includes(x.id)));
for (const th of THEMES) {
  const t = block(th.id);
  expect(`${th.id}: has a :root[data-palette] block`, t);
  if (!t) continue;
  expect(`${th.id}: the swatch tile shares the block`, new RegExp(String.raw`:root\[data-palette='${th.id}'\], \[data-swatch='${th.id}'\]`).test(css));
  const missing = NEEDED.filter((k) => !(k in t));
  expect(`${th.id}: sets every token (missing ${missing.join(' ')})`, missing.length === 0);
  if (missing.length) continue;
  expect(`${th.id}: color-scheme is its scheme`, t['color-scheme'] === th.scheme);
  const n = (k) => Number(t[k]);
  const accent = th.scheme === 'dark' ? oklch(n('--light-l'), n('--light-c'), n('--light-h')) : oklch(0.46, n('--light-c'), n('--light-h'));
  expect(`${th.id}: WCAG AA`, evaluate(th.id, t, accent, mix(parse(t['--ground']), accent, 0.3)));
}
const blocks = [...css.matchAll(/:root\[data-palette='([a-z]+)'\]/g)].map((m) => m[1]);
expect('every CSS block is a listed theme', blocks.every((b) => THEMES.some((x) => x.id === b)));
expect('tints are made from the ground (the 30% selection checked above)', /:root\[data-palette\], :root\[data-palette\] \[data-light\] \{[^}]*--light-dim: color-mix\(in oklab, var\(--ground\), var\(--light\) 30%\)/.test(css));

console.log('built-in themes:');
const dark = decls(/:root\s*\{([^}]*)\}/.exec(ui)[1]);
const lightBody = /:root\[data-theme='light'\]\s*\{([^}]*)\}/.exec(ui)[1];
expect('Dark: WCAG AA', evaluate('Dark', dark, oklch(0.9, 0, 250), oklch(0.32, 0, 250)));
expect('Light: WCAG AA', evaluate('Light', { ...dark, ...decls(lightBody) }, oklch(0.46, 0, 250), oklch(0.86, 0, 250)));
const sysBody = /prefers-color-scheme: light\)\s*\{\s*:root\[data-theme='system'\]\s*\{([^}]*)\}/.exec(ui)[1];
expect('System (light) is the same as Light', JSON.stringify(decls(sysBody)) === JSON.stringify(decls(lightBody)));

const bad = results.filter(([, p]) => !p);
bad.forEach(([n]) => console.log('FAIL', n));
console.log(bad.length ? `themes: ${bad.length} of ${results.length} FAILED` : `themes: ${results.length}/${results.length} ok`);
process.exit(bad.length ? 1 : 0);
