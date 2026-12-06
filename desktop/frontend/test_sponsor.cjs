/* Sponsor toast rules (C6-R8, src/lib/sponsor.ts). Run: node test_sponsor.cjs (from frontend) */
const vm = require('vm'), esbuild = require('esbuild');
const code = esbuild.buildSync({ stdin: { contents: "export * from './src/lib/sponsor.ts';", resolveDir: __dirname, loader: 'ts' },
  bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent', external: ['./toast', './i18n', './api', './links'] }).outputFiles[0].text;
var memory = () => { const kv = {}; return { kv, getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } }; };
const shown = [];
const stubs = { './toast': { toast: (...a) => shown.push(a) }, './i18n': { t: (k) => k }, './api': { OpenExternal: () => Promise.resolve() }, './links': { PATREON_URL: 'https://x' } };
const box = { localStorage: memory(), require: (m) => stubs[m], module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, String, Number, Math, Date };
vm.runInNewContext(code, box);
const S = box.module.exports;
const results = [], expect = (n, c) => results.push([n, !!c]);
const DAY = 86400000;
const make = (now = { t: 1e12 }) => { const st = memory(); return { st, now, s: S.createSponsor({ storage: st, now: () => now.t }) }; };

expect('key is antra.free.sponsor', S.SPONSOR_KEY === 'antra.free.sponsor');
{ const { s } = make(); s.finished(); s.finished();
  expect('2 finished jobs: no toast', s.due(false) === false);
  s.finished(); expect('3rd finished job: toast', s.due(false) === true); }
{ const { s } = make(); s.finished(); s.finished(); s.finished();
  expect('never while a job runs', s.due(true) === false && s.due(false) === true); }
{ const { s, now } = make(); for (let i = 0; i < 3; i++) s.finished(); s.shown();
  for (let i = 0; i < 5; i++) s.finished();
  expect('within 7 days: no toast even after many jobs', s.due(false) === false);
  now.t += 7 * DAY - 1000; expect('just under 7 days: still no', s.due(false) === false);
  now.t += 2000; expect('after 7 days with 3+ jobs: toast', s.due(false) === true); }
{ const { s, now } = make(); for (let i = 0; i < 3; i++) s.finished(); s.shown(); now.t += 8 * DAY;
  s.finished(); s.finished(); expect('7 days passed but only 2 jobs since the toast: no', s.due(false) === false); }
{ const { s, now } = make(); for (let i = 0; i < 4; i++) s.finished();
  s.notNow(); now.t += 8 * DAY;
  expect('Not now resets the counter', s.due(false) === false);
  for (let i = 0; i < 3; i++) s.finished(); expect('then 3 more jobs after 7 days: toast', s.due(false) === true); }
{ const { st, s } = make(); for (let i = 0; i < 3; i++) s.finished(); s.shown();
  const s2 = S.createSponsor({ storage: st, now: () => 1e12 });
  expect('state survives a restart', s2.due(false) === false && JSON.parse(st.kv['antra.free.sponsor']).count === 0); }
{ const deny = { getItem() { throw new Error('x'); }, setItem() { throw new Error('x'); } };
  let crashed = false; try { const s = S.createSponsor({ storage: deny, now: () => 1 }); s.finished(); s.due(false); s.shown(); s.notNow(); } catch { crashed = true; }
  expect('blocked storage never throws', !crashed); }
{ const st = memory(); st.setItem('antra.free.sponsor', '{bad'); const s = S.createSponsor({ storage: st, now: () => 1 });
  expect('corrupt state starts fresh', s.due(false) === false); }

{ const s = S.createSponsor({ storage: memory(), now: () => 1e12 });
  expect('toast glue: text and one Support action', (() => { for (let i = 0; i < 3; i++) S.jobFinished(false); return shown.length === 1 && shown[0][0] === 'start.sponsor' && shown[0][1].action.label === 'start.sponsor_support'; })());
  expect('toast glue: not shown again straight after', (() => { for (let i = 0; i < 5; i++) S.jobFinished(false); return shown.length === 1; })()); }

let bad = 0; for (const [n, ok] of results) { if (!ok) { bad++; console.log('FAIL', n); } }
console.log(`${results.length - bad}/${results.length} sponsor checks pass`);
process.exit(bad ? 1 : 0);
