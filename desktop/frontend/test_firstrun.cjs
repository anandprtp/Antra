/* First run (src/components/firstrun/firstrun.ts): flag antra.free.firstrun, steps sign in then music folder,
   skip only after sign-in. Run: node test_firstrun.cjs (from frontend) */
const vm = require('vm'), esbuild = require('esbuild');
const code = esbuild.buildSync({ stdin: { contents: "export * from './src/components/firstrun/firstrun.ts';", resolveDir: __dirname, loader: 'ts' },
  bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
const box = { module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, String };
vm.runInNewContext(code, box);
const F = box.module.exports;
const results = [], expect = (n, c) => results.push([n, !!c]);
const memory = () => { const kv = {}; return { kv, getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } }; };

expect('flag is antra.free.firstrun', F.FIRSTRUN_KEY === 'antra.free.firstrun');
expect('steps are sign in then folder', JSON.stringify(F.STEPS) === JSON.stringify(['signin', 'folder']));
expect('signed out starts at sign in', F.stepFor(false, '') === 'signin' && F.stepFor(false, '/m') === 'signin');
expect('signed in without a folder is at the folder step', F.stepFor(true, '') === 'folder');
expect('signed in with a folder is done', F.stepFor(true, '/m') === 'done');
expect('skip is refused at sign in', F.canSkip('signin', false) === false && F.canSkip('signin', true) === false);
expect('skip is refused before sign-in on any step', F.canSkip('folder', false) === false);
expect('skip is allowed at the folder step once signed in', F.canSkip('folder', true) === true);
const st = memory();
expect('new computer is not done', F.firstRunDone(st) === false);
F.finishFirstRun(st);
expect('finishing stores the flag', st.kv['antra.free.firstrun'] === 'done' && F.firstRunDone(st));
const deny = { getItem() { throw new Error('x'); }, setItem() { throw new Error('x'); } };
let crashed = false; try { F.finishFirstRun(deny); F.firstRunDone(deny); } catch { crashed = true; }
expect('blocked storage never throws', !crashed);
expect('needed: signed in, no folder, not done', F.needsFirstRun(true, '', memory()) === true);
expect('not needed once finished', F.needsFirstRun(true, '', (() => { const m = memory(); F.finishFirstRun(m); return m; })()) === false);
expect('not needed with a folder and signed in', F.needsFirstRun(true, '/m', memory()) === false);
expect('needed when signed out', F.needsFirstRun(false, '/m', memory()) === true);

let bad = 0; for (const [n, ok] of results) { if (!ok) { bad++; console.log('FAIL', n); } }
console.log(`${results.length - bad}/${results.length} first-run checks pass`);
process.exit(bad ? 1 : 0);
