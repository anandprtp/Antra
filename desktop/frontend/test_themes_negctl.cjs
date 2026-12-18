/* Negative controls for test_themes.cjs: each mutation of a COPY of the source (a bad palette, a missing token, a
   theme with no CSS) must make the test fail. A mutation whose anchor is gone is reported, never counted.
   Run: node test_themes_negctl.cjs (from frontend). */
const fs = require('fs'), os = require('os'), path = require('path'), cp = require('child_process');
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'themeneg-'));
['lib', 'styles'].forEach((d) => fs.cpSync(path.join(__dirname, 'src', d), path.join(tmp, 'src', d), { recursive: true }));
const MUT = [
  ['styles/themes.css', 'plum meta text as pale as its card (fails 4.5:1)', '--ink-3: #654f6b;', '--ink-3: #a89aa0;'],
  ['styles/themes.css', 'teal primary text the colour of the pill', '--invert-ink: #0c3239;', '--invert-ink: #d8cfbd;'],
  ['styles/themes.css', 'midnight focus ring too dim (fails 3:1)', '--light-l: .72; --light-c: .19;', '--light-l: .36; --light-c: .19;'],
  ['styles/themes.css', 'forest error text too dark', '--negative: #ffa49b;', '--negative: #8a3b33;'],
  ['styles/themes.css', 'cobalt loses a token', '--hover: #e5e1d7; ', ''],
  ['styles/themes.css', 'aubergine says it is light', "'aubergine'] {\n  color-scheme: dark;", "'aubergine'] {\n  color-scheme: light;"],
  ['styles/themes.css', 'bordeaux swatch no longer shares the block', ":root[data-palette='bordeaux'], [data-swatch='bordeaux']", ":root[data-palette='bordeaux']"],
  ['styles/themes.css', 'selection tint too strong for ink', 'var(--light) 30%);', 'var(--light) 80%);'],
  ['lib/theme.ts', 'a listed theme with no CSS', "{ id: 'forest', label: 'Forest', scheme: 'dark' },", "{ id: 'forest', label: 'Forest', scheme: 'dark' },\n  { id: 'ghost', label: 'Ghost', scheme: 'dark' },"],
  ['lib/theme.ts', 'a CSS block no longer listed', "  { id: 'midnight', label: 'Midnight', scheme: 'dark' },\n", ''],
  ['styles/ui.css', 'built-in Light meta text back below AA', '--ink-3: #616161;', '--ink-3: #6b6b6b;'],
  ['styles/ui.css', 'built-in Dark error text back below AA', '--negative: #ef6a80;', '--negative: #e5566f;'],
  ['lib/theme.ts', 'a named theme never sets data-palette', 'if (named(p)) d.palette = p; else delete d.palette;', 'delete d.palette;', 'test_theme.cjs'],
  ['lib/theme.ts', 'a named theme is not remembered', "return v === 'light' || v === 'system' || named(v) ?", "return v === 'light' || v === 'system' ?", 'test_theme.cjs'],
  ['lib/theme.ts', 'the scheme is not kept for the first paint', 'if (named(p)) write(SCHEME_KEY, t);', '', 'test_theme.cjs'],
  ['lib/theme.ts', 'a named theme shows its id as the scheme', 'if (n) return n.scheme;', '', 'test_theme.cjs'],
];
let caught = 0, total = 0, bad = 0;
for (const [file, name, from, to, test = 'test_themes.cjs'] of MUT) {
  total++;
  const f = path.join(tmp, 'src', file);
  const orig = fs.readFileSync(f, 'utf8');
  const norm = orig.replace(/\r\n/g, '\n'); // the sources are CRLF on Windows checkouts; the anchors are written with \n
  if (!norm.includes(from)) { console.log('NO-OP (anchor missing):', name); bad++; continue; }
  fs.writeFileSync(f, norm.replace(from, to));
  const r = cp.spawnSync('node', [path.join(__dirname, test)], { env: { ...process.env, ANTRA_SRC: path.join(tmp, 'src') }, encoding: 'utf8' });
  fs.writeFileSync(f, orig);
  if (r.status === 1) caught++; else { console.log('MISSED:', name, r.status === 0 ? '' : (r.stderr || '').split('\n')[0]); bad++; }
}
fs.rmSync(tmp, { recursive: true, force: true });
console.log(`themes negctl: ${caught}/${total} caught` + (bad ? `, ${bad} problem(s)` : ''));
process.exit(bad ? 1 : 0);
