/* In-app updates UI (src/lib/update.ts, components/ui/UpdateBar.svelte, Settings > About): which bar shows for each
   Go status, Not now per version, no restart while downloads run, problem codes become copy (never raw text), and the
   shell/About wiring. Run: node test_update.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const code = esbuild.buildSync({ stdin: { contents: "export * from './src/lib/update.ts';", resolveDir: __dirname, loader: 'ts' },
  bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent', external: ['./api'] }).outputFiles[0].text;
const calls = [];
const api = { UpdateStatus: () => Promise.resolve(null), CheckForUpdate: () => (calls.push('check'), Promise.resolve(null)),
  InstallUpdate: () => (calls.push('install'), Promise.resolve(null)), RestartToUpdate: () => (calls.push('restart'), Promise.resolve(null)) };
const memory = () => { const kv = {}; return { kv, getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } }; };
const box = { require: (m) => (m === './api' ? api : require(m)), module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, String, Number, Math, Date, setTimeout, clearTimeout };
vm.runInNewContext(code, box);
const U = box.module.exports;
const copy = JSON.parse(fs.readFileSync(path.join(__dirname, 'src/locales/en/update.json'), 'utf8'));
const has = (key) => typeof key.split('.').slice(1).reduce((o, k) => (o && typeof o === 'object' ? o[k] : undefined), copy) === 'string';
const read = (p) => fs.readFileSync(path.join(__dirname, p), 'utf8').replace(/\r\n/g, '\n');
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const eq = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const I = (o) => ({ state: 'idle', kind: 'exe', problem: '', current: '3.0.0', latest: '', notesUrl: '', done: 0, total: 0, checked: 0, ...o });
const avail = I({ state: 'available', latest: '3.0.1', notesUrl: 'https://github.com/anandprtp/Antra/releases/tag/v3.0.1' });

// the bar
ok('available: notes, update, not now', eq(U.banner(avail, '', false)?.actions, ['notes', 'update', 'dismiss']));
ok('Not now hides that version', U.banner(avail, '3.0.1', false) === null);
ok('a newer version shows again after Not now', U.banner(I({ ...avail, latest: '3.0.2' }), '3.0.1', false) !== null);
ok('manual install: download page, no Update', eq(U.banner(I({ ...avail, problem: 'manual' }), '', false)?.actions, ['download', 'dismiss']));
const dl = U.banner(I({ state: 'downloading', latest: '3.0.1', done: 50, total: 200 }), '3.0.1', false);
ok('downloading shows progress even after Not now', dl && dl.progress === 25 && dl.actions.length === 0, dl);
ok('ready: restart offered', eq(U.banner(I({ state: 'ready', latest: '3.0.1' }), '', false)?.actions, ['notes', 'restart']));
ok('ready while downloads run: no restart', !U.banner(I({ state: 'ready', latest: '3.0.1' }), '', true).actions.includes('restart'));
ok('ready, Go said busy: says why', U.banner(I({ state: 'ready', latest: '3.0.1', problem: 'busy' }), '', false)?.detail === 'update.ready_busy');
const err = U.banner(I({ state: 'error', latest: '3.0.1', problem: 'untrusted' }), '', false);
ok('failed install: error tone, retry, plain copy', err && err.tone === 'error' && err.actions.includes('retry') && err.detail === 'update.problem.untrusted', err);
ok('start failed: no retry of the same file', !U.banner(I({ state: 'error', latest: '3.0.1', problem: 'start_failed' }), '', false).actions.includes('retry'));
ok('not writable: no retry', !U.banner(I({ state: 'error', latest: '3.0.1', problem: 'not_writable' }), '', false).actions.includes('retry'));
ok('failed background check: no bar', U.banner(I({ state: 'error', problem: 'offline' }), '', false) === null);
ok('rate limited: no bar', U.banner(I({ state: 'error', latest: '3.0.1', problem: 'rate_limited' }), '', false) === null);
for (const s of ['off', 'idle', 'checking', 'current']) ok(`${s}: no bar`, U.banner(I({ state: s }), '', false) === null);
ok('no status yet: no bar', U.banner(null, '', false) === null);

// copy: every key the bar or About can produce exists, unknown codes fall back, raw text never passes through
const produced = new Set();
for (const s of ['available', 'downloading', 'ready', 'error', 'off', 'idle', 'checking', 'current'])
  for (const p of ['', 'manual', 'busy', 'offline', 'rate_limited', 'untrusted', 'not_writable', 'no_file', 'start_failed', 'failed', 'dial tcp: i/o timeout'])
    for (const kind of ['exe', 'flatpak']) {
      const i = I({ state: s, problem: p, kind, latest: '3.0.1' });
      const b = U.banner(i, '', false);
      if (b) { produced.add(b.text); if (b.detail) produced.add(b.detail); b.actions.forEach((a) => produced.add('update.' + a)); }
      produced.add(U.aboutLine(i, 0).key);
    }
const missing = [...produced].filter((k) => !has(k));
ok('every produced key has copy', missing.length === 0, missing);
ok('every produced key is an update.* key', [...produced].every((k) => /^update\.[a-z_.]+$/.test(k)), [...produced]);
ok('unknown problem reads as the generic one', U.problemKey('dial tcp: i/o timeout') === 'update.problem.failed');
ok('Flatpak: Flathub line', U.aboutLine(I({ state: 'off', kind: 'flatpak' }), 0).key === 'update.about_flatpak');
ok('dev build: off line', U.aboutLine(I({ state: 'off' }), 0).key === 'update.about_off');
const now = Date.UTC(2026, 11, 19, 12);
ok('up to date says when', U.aboutLine(I({ state: 'current', checked: now - 5 * 60000 }), now).vars.when === '5 min ago');
ok('percent is clamped', U.percent(I({ done: 300, total: 200 })) === 100 && U.percent(I({ done: 1, total: 0 })) === 0);
ok('poll fast only while something moves', U.pollDelay(I({ state: 'downloading' })) < 2000 && U.pollDelay(I({ state: 'available' })) >= 30000 && U.pollDelay(I({ state: 'idle' })) <= 5000);

// Not now storage
{ const st = memory(); U.dismiss('3.0.1', st); ok('Not now is stored per version', st.kv[U.DISMISS_KEY] === '3.0.1' && U.dismissedVersion(st) === '3.0.1'); }
{ const deny = { getItem() { throw new Error('x'); }, setItem() { throw new Error('x'); } };
  let crashed = false; try { U.dismiss('3.0.1', deny); U.dismissedVersion(deny); } catch { crashed = true; }
  ok('blocked storage never throws', !crashed); }

(async () => {
  await U.checkNow(); await U.installUpdate(); await U.restartToUpdate();
  ok('Check now, Update, Restart call Go', eq(calls, ['check', 'install', 'restart']), calls);

  // wiring
  const app = read('src/App.svelte'), bar = read('src/components/ui/UpdateBar.svelte'), about = read('src/views/Settings/About.svelte');
  const settings = read('src/views/Settings/Settings.svelte'), cat = read('src/lib/settingsCatalog.ts');
  ok('shell mounts the bar on every screen, signed in or not', /\n {10}<UpdateBar \/>/.test(app));
  ok('shell starts and stops the status poll', /const stopUpdates = startUpdatePoll\(\);/.test(app) && /stopUpdates\(\);/.test(app));
  ok('bar opens release notes through OpenExternal only', /OpenExternal\(i\.notesUrl\)/.test(bar) && !/BrowserOpenURL|window\.open|href=/.test(bar));
  ok('bar knows when downloads run', /const busy = \$derived\(\$queue\.jobs\.some\(\(j\) => !finished\(j\)\)\);/.test(bar) && /banner\(\$update, \$dismissed, busy\)/.test(bar));
  ok('bar is a status region', /role="status"/.test(bar));
  ok('space between the message and its detail', /\{#if b\.detail\}\{' '\}<span/.test(bar));
  ok('About: Check for updates switch saves check_updates', /set\('check_updates', v\)/.test(about) && /data-key="check_updates"/.test(about));
  ok('About: Check now', /onclick=\{\(\) => void checkNow\(\)\}/.test(about) && /disabled=\{moving\}/.test(about));
  ok('About: status line from aboutLine', /aboutLine\(\$update, Date\.now\(\)\)/.test(about));
  ok('Settings passes prefs to About', /<About onimported=\{reload\} \{prefs\} \{saved\} \{set\} \/>/.test(settings));
  ok('catalog row check_updates in About', /key: 'check_updates', area: 'about', label: 'Check for updates', kind: 'switch'/.test(cat));

  console.log(fail ? `update: ${fail} of ${n} FAILED` : `update: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
