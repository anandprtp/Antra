/* Fonts (src/lib/fonts.ts, C6-R6): Geist (default), System, Nunito and OpenDyslexic; the pick is kept under antra.free.font and sets --font on
   <html> (Geist removes the override); junk reads as Geist. Run: node test_fonts.cjs (from frontend). ANTRA_SRC overrides src/. */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.ANTRA_SRC || path.join(__dirname, 'src');
const code = esbuild.buildSync({ entryPoints: [path.join(SRC, 'lib/fonts.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
let fail = 0, n = 0;
const ok = (l, c) => { n++; if (!c) { fail++; console.log('FAIL', l); } };
const read = (s) => { let v; s.subscribe((x) => (v = x))(); return v; };
function boot(saved = {}, storage = true) {
  const kv = { ...saved }, props = {};
  const box = { module: { exports: {} }, console, document: { documentElement: { style: { setProperty: (k, v) => (props[k] = v), removeProperty: (k) => delete props[k] } } } };
  if (storage) box.localStorage = { getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } };
  vm.runInNewContext(code, box);
  return { F: box.module.exports, kv, props };
}
{ const { F, props } = boot(); F.initFont(); ok('Geist by default, no override', F.getFont() === 'geist' && !('--font' in props) && read(F.fontPref) === 'geist'); }
{ const { F } = boot(); ok('four fonts', F.FONTS.map((f) => f.id).join() === 'geist,system,nunito,opendyslexic'); }
{ const { F, kv, props } = boot(); F.setFont('opendyslexic');
  ok('opendyslexic sets --font and is saved', /OpenDyslexic/.test(props['--font']) && kv['antra.free.font'] === 'opendyslexic' && read(F.fontPref) === 'opendyslexic');
  F.setFont('nunito'); ok('nunito sets --font', /Nunito/.test(props['--font'])); }
{ const pub = path.join(__dirname, 'public/fonts'), css = fs.readFileSync(path.join(SRC, 'styles/ui.css'), 'utf8');
  for (const f of ['nunito-v16-latin-regular.woff2', 'OpenDyslexicAlta-Regular.otf', 'OFL-Nunito.txt', 'LICENSE-OpenDyslexic.txt']) ok('file ' + f, fs.existsSync(path.join(pub, f)) && fs.statSync(path.join(pub, f)).size > 500);
  ok('@font-face for both', /font-family: 'Nunito'[^}]*Nunito-?v?16|font-family: 'Nunito'[^}]*nunito-v16-latin-regular\.woff2/.test(css) && /font-family: 'OpenDyslexic'[^}]*OpenDyslexicAlta-Regular\.otf/.test(css));
  ok('licence text names its copyright', /Nunito Project Authors/.test(fs.readFileSync(path.join(pub, 'OFL-Nunito.txt'), 'utf8')) && /Abelardo Gonzalez/.test(fs.readFileSync(path.join(pub, 'LICENSE-OpenDyslexic.txt'), 'utf8')));
  const dys = fs.readFileSync(path.join(pub, 'LICENSE-OpenDyslexic.txt'), 'utf8');
  ok('OpenDyslexic licence says Creative Commons and carries no OFL text', /Creative Commons/.test(dys) && !/SIL OPEN FONT LICENSE/i.test(dys)); }
{ const { F, kv, props } = boot(); F.setFont('system');
  ok('system sets --font and is saved', /system-ui/.test(props['--font']) && kv['antra.free.font'] === 'system' && read(F.fontPref) === 'system');
  F.setFont('geist'); ok('back to Geist removes the override', !('--font' in props) && kv['antra.free.font'] === 'geist'); }
{ const { F, props } = boot({ 'antra.free.font': 'system' }); F.initFont(); ok('a saved choice is applied at start', /system-ui/.test(props['--font'])); }
{ const { F, props } = boot({ 'antra.free.font': 'comic-sans' }); F.initFont(); ok('a junk saved value reads as Geist', F.getFont() === 'geist' && !('--font' in props)); }
{ const { F, kv, props } = boot(); F.setFont('comic-sans'); ok('an unknown id falls back to Geist', kv['antra.free.font'] === 'geist' && !('--font' in props)); }
{ const { F, props } = boot({ 'antra-go.font': 'system' }); F.initFont(); ok('the Antra-GO key is ignored', F.getFont() === 'geist'); }
{ const { F, props } = boot({}, false); F.setFont('system'); ok('no storage: still applies for this session', /system-ui/.test(props['--font'])); }
console.log(fail ? `fonts: ${fail} of ${n} FAILED` : `fonts: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
