/* Negative controls for the palette, fonts and artwork-theme tests: each mutation of a COPY of the source must make its
   test fail (a mutation that changes nothing is reported, never counted). Run: node test_palette_negctl.cjs (from frontend). */
const fs = require('fs'), os = require('os'), path = require('path'), cp = require('child_process');
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'palneg-'));
const copy = (rel) => fs.cpSync(path.join(__dirname, 'src', rel), path.join(tmp, 'src', rel), { recursive: true });
['lib', 'locales', 'components/palette'].forEach(copy);
const read = (f) => fs.readFileSync(path.join(tmp, 'src', f), 'utf8');
const MUT = [
  ['palette.ts', 'Enter with no highlight runs the first option', "opts.length && opts[0].key === 'link' ? 0 : -1", 'opts.length ? 0 : -1', 'test_palette.cjs'],
  ['palette.ts', 'amazon host regex wide again', "...AMAZON_TLDS.map((t) => 'music.amazon.' + t),", "'music.amazon.xyz',", 'test_palette.cjs'],
  ['palette.ts', 'a link no longer previews', 'if (link) return [{', 'if (false) return [{', 'test_palette.cjs'],
  ['palette.ts', 'any https host counts as a link', "&& HOSTS.has(u.hostname.toLowerCase())", "", 'test_palette.cjs'],
  ['palette.ts', 'credentials in a link accepted', '!u.username && !u.password && ', '', 'test_palette.cjs'],
  ['palette.ts', 'catalog rows are not jump commands', 'for (const r of rows) add(', 'for (const r of []) add(', 'test_palette.cjs'],
  ['palette.ts', 'no fuzzy ranking order', '.sort((a, b) => b.s - a.s || a.i - b.i)', '.sort((a, b) => a.i - b.i)', 'test_palette.cjs'],
  ['palette.ts', 'substring bonus gone', '1000 - at * 2', '10 - at * 2', 'test_palette.cjs'],
  ['palette.ts', 'down does not wrap', "if (key === 'down') return sel < 0 || sel >= n - 1 ? 0 : sel + 1;", "if (key === 'down') return Math.min(sel + 1, n - 1);", 'test_palette.cjs'],
  ['palette.ts', 'Escape no longer closes', "case 'Escape': return 'close';", "case 'Escape': return null;", 'test_palette.cjs'],
  ['palette.ts', 'font commands missing', 'for (const f of FONTS) add(', 'for (const f of []) add(', 'test_palette.cjs'],
  ['palette.ts', 'sound commands missing', 'for (const id of SOUNDS) add(', 'for (const id of []) add(', 'test_palette.cjs'],
  ['palette.ts', 'volume not clamped', 'Math.max(0, Math.min(100, Math.round(Number(n) || 0)))', 'Math.round(Number(n) || 0)', 'test_palette.cjs'],
  ['Palette.svelte', 'Escape does not close the component', "if (k === 'close') { done(); return; }", "if (k === 'close') { return; }", 'test_palette.cjs'],
  ['Palette.svelte', 'link not handed over', 'pendingLink.set(link); go', 'go', 'test_palette.cjs'],
  ['fonts.ts', 'unknown font is trusted', "FONTS.find((x) => x.id === id) ?? FONTS[0]", "{ id, stack: null } as never", 'test_fonts.cjs'],
  ['fonts.ts', 'system font never applied', 'if (s) st.setProperty', 'if (false) st.setProperty', 'test_fonts.cjs'],
  ['fonts.ts', 'Geist keeps the override', 'else st.removeProperty', 'else void 0; //', 'test_fonts.cjs'],
  ['fonts.ts', 'wrong storage key', "'antra.free.font'", "'antra-go.font'", 'test_fonts.cjs'],
  ['artworkTheme.ts', 'stale answers overwrite', 'if (mine !== seq) return;', '', 'test_artwork.cjs'],
  ['artworkTheme.ts', 'no cover keeps the old light', 'if (!url) { deps.clear(); return; }', 'if (!url) return;', 'test_artwork.cjs'],
  ['artworkTheme.ts', 'unreadable cover keeps the old light', 'else deps.clear();', '', 'test_artwork.cjs'],
  ['artworkTheme.ts', 'switch off still reads covers', "const url = on && getter ?", "const url = getter ?", 'test_artwork.cjs'],
  ['artworkTheme.ts', 'same cover re-read each tick', 'if (url === shown) return;', '', 'test_artwork.cjs'],
];
let caught = 0, total = 0, bad = 0;
for (const [file, name, from, to, test] of MUT) {
  if (!test) continue;
  total++;
  const f = path.join(tmp, 'src', file.endsWith('.svelte') ? 'components/palette/' + file : 'lib/' + file);
  const orig = fs.readFileSync(f, 'utf8');
  if (!orig.includes(from)) { console.log('NO-OP (anchor missing):', name); bad++; continue; }
  fs.writeFileSync(f, orig.replace(from, to));
  const r = cp.spawnSync('node', [path.join(__dirname, test)], { env: { ...process.env, ANTRA_SRC: path.join(tmp, 'src') }, encoding: 'utf8' });
  fs.writeFileSync(f, orig);
  if (r.status !== 0) caught++; else { console.log('MISSED:', name); bad++; }
}
fs.rmSync(tmp, { recursive: true, force: true });
console.log(`palette negctl: ${caught}/${total} caught` + (bad ? `, ${bad} problem(s)` : ''));
process.exit(bad ? 1 : 0);
