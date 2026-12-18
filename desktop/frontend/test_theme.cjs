/* Theme (src/lib/theme.ts): dark by default, light/system kept under antra.free.theme, <html data-theme> is always the
   resolved dark|light, system follows the OS. Run: node test_theme.cjs (from frontend) */
const path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const code = esbuild.buildSync({ entryPoints: [path.join(process.env.ANTRA_SRC || path.join(__dirname, 'src'), 'lib/theme.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
const results = [];
const expect = (name, cond) => results.push([name, !!cond]);
const read = (store) => { let v; store.subscribe((x) => (v = x))(); return v; };

function boot({ saved = {}, osLight = false, storage = true, media = true } = {}) {
  const kv = { ...saved }, dataset = {}, onChange = [], os = { light: osLight };
  const box = { module: { exports: {} }, console, document: { documentElement: { dataset } } };
  if (storage) box.localStorage = { getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); }, removeItem: (k) => { delete kv[k]; } };
  if (media) box.matchMedia = (q) => ({ get matches() { return q.includes('light') && os.light; }, addEventListener: (_, f) => onChange.push(f) });
  vm.runInNewContext(code, box);
  const T = box.module.exports;
  T.initTheme();
  return { T, dataset, kv, flipOs: (light) => { os.light = light; onChange.forEach((f) => f()); } };
}

{ const b = boot(); expect('dark by default', b.dataset.theme === 'dark' && read(b.T.themePref) === 'dark'); }
{ const b = boot({ osLight: true }); expect('still dark with a light OS until system is chosen', b.dataset.theme === 'dark'); }
{ const b = boot({ saved: { 'antra.free.theme': 'light' } }); expect('saved light is applied', b.dataset.theme === 'light'); }
{ const b = boot({ saved: { 'antra.free.theme': 'pink' } }); expect('a junk saved value reads as dark', b.dataset.theme === 'dark' && b.T.getThemePref() === 'dark'); }
{ const b = boot({ saved: { 'antra-go.theme': 'light' } }); expect('the Antra-GO key is ignored', b.dataset.theme === 'dark'); }
{
  const b = boot({ osLight: true });
  b.T.setThemePref('system');
  expect('system resolves to the OS and is saved', b.dataset.theme === 'light' && b.kv['antra.free.theme'] === 'system');
  b.flipOs(false); expect('system follows the OS to dark', b.dataset.theme === 'dark');
  b.flipOs(true); expect('and back to light', b.dataset.theme === 'light' && read(b.T.theme) === 'light');
  b.T.setThemePref('dark'); b.flipOs(true);
  expect('an explicit choice ignores the OS', b.dataset.theme === 'dark');
}
{
  const b = boot();
  b.T.setThemePref('teal');
  expect('a named dark theme: data-theme dark + data-palette, scheme kept', b.dataset.theme === 'dark' && b.dataset.palette === 'teal' && b.kv['antra.free.theme'] === 'teal' && b.kv['antra.free.theme.scheme'] === 'dark');
  b.T.setThemePref('plum');
  expect('a named light theme resolves to light', b.dataset.theme === 'light' && b.dataset.palette === 'plum' && b.kv['antra.free.theme.scheme'] === 'light' && read(b.T.theme) === 'light');
  b.T.setThemePref('system');
  expect('back to a built-in drops the palette', b.dataset.palette === undefined && b.dataset.theme === 'dark');
}
{ const b = boot({ saved: { 'antra.free.theme': 'forest' } }); expect('a saved named theme is applied at start', b.dataset.palette === 'forest' && b.dataset.theme === 'dark' && b.T.getThemePref() === 'forest'); }
{ const b = boot({ saved: { 'antra.free.theme': 'constructor' } }); expect('an unknown name is not a palette', b.dataset.palette === undefined && b.T.getThemePref() === 'dark'); }
{ const b = boot({ osLight: true, saved: { 'antra.free.theme': 'midnight' } }); b.flipOs(true); expect('a named theme ignores the OS', b.dataset.theme === 'dark' && b.dataset.palette === 'midnight'); }
{ const b = boot({ media: false }); b.T.setThemePref('system'); expect('no matchMedia: system shows dark', b.dataset.theme === 'dark'); }
{ const b = boot({ storage: false }); b.T.setThemePref('light'); expect('no storage: applies now, not remembered', b.dataset.theme === 'light' && b.T.getThemePref() === 'dark'); }

const bad = results.filter(([, p]) => !p);
bad.forEach(([n]) => console.log('FAIL', n));
console.log(bad.length ? `theme: ${bad.length} of ${results.length} FAILED` : `theme: ${results.length}/${results.length} ok`);
process.exit(bad.length ? 1 : 0);
