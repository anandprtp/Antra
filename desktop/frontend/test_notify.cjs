/* Notification bell + account name in the title strip (src/lib/notify.ts, components/shell/Bell.svelte, TitleStrip,
   App wiring). Logic on the real module, wiring by source checks, then a sabotage pass: each sabotage must turn a check
   red. Run: node test_notify.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
function load(src) {
  const code = esbuild.buildSync({ stdin: { contents: src, resolveDir: __dirname, loader: 'ts' }, bundle: true, format: 'cjs',
    platform: 'node', write: false, logLevel: 'silent', external: ['./api', 'svelte/store'] }).outputFiles[0].text;
  const box = { require: (m) => (m === 'svelte/store' ? require('svelte/store') : {}), module: { exports: {} }, console, Object, Array,
    Set, Map, Promise, JSON, String, Number, Math, Date, setTimeout, clearTimeout };
  vm.runInNewContext(code, box);
  return box.module.exports;
}
const N = load("export * from './src/lib/notify.ts';");
const read = (p) => fs.readFileSync(path.join(__dirname, p), 'utf8').replace(/\r\n/g, '\n');
const shell = JSON.parse(read('src/locales/en/shell.json'));
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const memory = () => { const kv = {}; return { kv, getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } }; };
const I = (o) => ({ state: 'idle', kind: 'exe', problem: '', current: '3.0.0', latest: '', notesUrl: '', done: 0, total: 0, checked: 0, ...o });
const J = (o) => ({ id: 'j1', name: 'Discovery', art: '', kind: 'album', state: 'done', counts: { done: 12, skipped: 1, failed: 0, total: 13 },
  rows: [], more_rows: 0, summary: null, orphan_set: '', sources: {}, ...o });

// releases
ok('available version is a note', N.fromUpdate(I({ state: 'available', latest: '3.0.1' }), 5)?.id === 'update:3.0.1');
ok('ready version is a note', N.fromUpdate(I({ state: 'ready', latest: '3.0.1' }), 5)?.go === 'settings');
for (const s of ['idle', 'checking', 'current', 'off', 'downloading', 'error']) ok(`${s}: no note`, N.fromUpdate(I({ state: s, latest: '3.0.1' })) === null);
ok('no status: no note', N.fromUpdate(null) === null);
// finished jobs
const d = N.fromJob(J({}), 7);
ok('done job: saved count, no failures copy', d.key === 'shell.bell.job_done' && d.vars.done === 13 && d.go === 'download', d);
ok('failed rows: partly copy', N.fromJob(J({ counts: { done: 2, skipped: 0, failed: 3, total: 5 } })).key === 'shell.bell.job_partly');
ok('running/queued job: none', N.fromJob(J({ state: 'running' })) === null && N.fromJob(J({ state: 'queued' })) === null);
ok('stopped with nothing saved: none', N.fromJob(J({ state: 'stopped', counts: { done: 0, skipped: 0, failed: 0, total: 9 } })) === null);
ok('stopped with saves: a note', N.fromJob(J({ state: 'stopped' })) !== null);
// list
let l = N.addNote([], { id: 'a', key: 'shell.bell.update', at: 1 });
l = N.addNote(l, { id: 'b', key: 'shell.bell.update', at: 3 });
ok('newest first', l.map((x) => x.id).join() === 'b,a');
ok('same id, same time: unchanged (no duplicate per poll)', N.addNote(l, { id: 'a', key: 'shell.bell.update', at: 1 }) === l);
ok('same id, newer: replaced and moved up', N.addNote(l, { id: 'a', key: 'shell.bell.update', at: 9 }).map((x) => x.id).join() === 'a,b');
let big = []; for (let i = 0; i < 50; i++) big = N.addNote(big, { id: 'n' + i, key: 'shell.bell.update', at: i });
ok('capped at 30', big.length === N.MAX_NOTES && big[0].id === 'n49');
ok('unread counts arrivals after the last open', N.unread(l, 2) === 1 && N.unread(l, 0) === 2 && N.unread(l, 5) === 0);
// persistence
const st = memory();
N.notify({ id: 'update:3.0.1', key: 'shell.bell.update', vars: { version: '3.0.1' }, at: 10 }, st);
ok('saved to storage', N.loadNotes(st).length === 1 && N.loadNotes(st)[0].vars.version === '3.0.1');
N.markSeen(42, st);
ok('seen time saved', N.loadSeen(st) === 42);
st.setItem(N.NOTES_KEY, JSON.stringify([{ id: 'x', key: 'evil.<b>', at: 1 }, { id: 'y', key: 'shell.bell.update', at: 'no' }, 5, null]));
ok('junk in storage dropped', N.loadNotes(st).length === 0);
st.setItem(N.NOTES_KEY, '{not json');
ok('broken storage: empty', N.loadNotes(st).length === 0);
// copy
for (const k of ['label', 'label_new_one', 'label_new_other', 'title', 'clear', 'empty', 'update', 'job_done', 'job_partly', 'sync_one', 'sync_other'])
  ok('copy shell.bell.' + k, typeof shell.bell[k] === 'string');
ok('copy shell.account', typeof shell.account === 'string' && shell.account.includes('{name}'));

// wiring
function wiring(src) {
  const c = [];
  const w = (name, v) => c.push([name, !!v]);
  w('strip shows the bell and the name only in the app', /\{#if user !== undefined\}[\s\S]*?<Bell \/>[\s\S]*?\{#if user\}<button class="who/.test(src.strip));
  w('the name opens Settings', /onclick=\{\(\) => go\('settings'\)\}/.test(src.strip));
  w('app passes the account name only in the app', /user=\{inApp \? \(acct\.username \?\? ''\) : undefined\}/.test(src.app));
  w('finished jobs ring the bell', /for \(const j of jobs\) notify\(fromJob\(j\)\)/.test(src.app));
  w('a release rings the bell', /update\.subscribe\(\(i\) => notify\(fromUpdate\(i\)\)\)/.test(src.app) && /offBell\(\)/.test(src.app));
  w('auto-sync rings the bell', /notify\(\{ id: 'sync:'/.test(src.app));
  w('opening the panel marks it seen', /function toggle\(\) \{ open = !open; if \(open\) markSeen\(\); \}/.test(src.bell));
  w('a press outside closes, a press inside does not', /panel\?\.contains\(e\.target as Node\)\) hide\(false\)/.test(src.bell) && /'pointerdown', away, true/.test(src.bell));
  w('the dot shows only with something new', /\{#if fresh\}<span class="dot"/.test(src.bell));
  w('Go sends the name', /Username +string `json:"username"`/.test(src.go) && /st\.Username = s\.store\.Username\(\)/.test(src.go));
  return c;
}
const src = { strip: read('src/components/shell/TitleStrip.svelte'), app: read('src/App.svelte'), bell: read('src/components/shell/Bell.svelte'),
  go: read('../app_account.go') };
for (const [name, v] of wiring(src)) ok(name, v);
const sabotage = [
  ['strip', '<Bell />', ''], ['strip', "go('settings')", "go('download')"], ['app', "user={inApp ? (acct.username ?? '') : undefined}", ''],
  ['app', 'notify(fromJob(j))', 'void j'], ['app', 'notify(fromUpdate(i))', 'void i'], ['app', "notify({ id: 'sync:'", "void ({ id: 'sync:'"],
  ['bell', 'if (open) markSeen();', ''], ['bell', 'panel?.contains(e.target as Node)) hide(false)', 'true) hide(false)'],
  ['bell', '{#if fresh}<span class="dot"', '{#if true}<span class="dot"'], ['go', 'st.Username = s.store.Username()', ''],
];
for (const [f, a, b] of sabotage) {
  const s2 = { ...src, [f]: src[f].replace(a, b) };
  ok('sabotage applies: ' + a, s2[f] !== src[f]);
  ok('sabotage caught: ' + a, wiring(s2).some(([, v]) => !v));
}
console.log(fail ? `${fail} of ${n} FAILED` : `OK ${n} checks`);
process.exit(fail ? 1 : 0);
