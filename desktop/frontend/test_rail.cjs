/* Sidebar icon rail (src/lib/rail.ts): starts open, remembered under antra.free.rail, sets data-rail on the root,
   survives blocked storage. Run: node test_rail.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const code = esbuild.buildSync({ stdin: { contents: "export * from './src/lib/rail.ts'; export { get } from 'svelte/store';", resolveDir: __dirname, loader: 'ts' },
  bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
const box = { module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, String };
vm.runInNewContext(code, box);
const R = box.module.exports;
const results = [];
const expect = (name, cond) => results.push([name, !!cond]);
const memory = () => { const kv = {}; return { kv, getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } }; };

expect('key is antra.free.rail', R.RAIL_KEY === 'antra.free.rail');
const st = memory(), html = { dataset: {} };
const a = R.createRail({ storage: st, root: html });
expect('open by default, no attribute', R.get(a.rail) === false && html.dataset.rail === undefined);
a.toggle();
expect('folding sets the attribute and stores 1', R.get(a.rail) && html.dataset.rail === '' && st.kv[R.RAIL_KEY] === '1');
const html2 = { dataset: {} }, b = R.createRail({ storage: st, root: html2 });
expect('a restart comes back folded', R.get(b.rail) && html2.dataset.rail === '');
b.set(false);
expect('unfolding clears it and stores 0', html2.dataset.rail === undefined && st.kv[R.RAIL_KEY] === '0');
const deny = { getItem() { throw new Error('x'); }, setItem() { throw new Error('x'); } };
let crashed = false; const c = R.createRail({ storage: deny, root: { dataset: {} } });
try { c.toggle(); } catch { crashed = true; }
expect('blocked storage never throws and still folds', !crashed && R.get(c.rail));

const css = fs.readFileSync(path.join(__dirname, 'src/styles/ui.css'), 'utf8');
expect('ui.css narrows --side-w under data-rail', css.includes(':root[data-rail] { --side-w: 64px; }'));
const side = fs.readFileSync(path.join(__dirname, 'src/components/shell/Sidebar.svelte'), 'utf8');
expect('fold button label follows the state', side.includes("aria-label={$rail ? t('shell.nav.unfold') : t('shell.nav.fold')}"));
expect('labels and counts hide in the rail', side.includes(':global(:root[data-rail]) :is(.label, .count) { display: none; }'));

const bad = results.filter(([, p]) => !p);
bad.forEach(([n]) => console.log('FAIL', n));
console.log(bad.length ? `rail: ${bad.length} of ${results.length} FAILED` : `rail: ${results.length}/${results.length} ok`);
process.exit(bad.length ? 1 : 0);
