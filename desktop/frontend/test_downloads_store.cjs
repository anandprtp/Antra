/* The app's download store (src/views/Downloads/store.ts) with the Wails bindings and the sound stubbed: a job ending plays the
   job-end sound once per poll (Cancel all ending several jobs is one sound, C6-R9), only jobs with a summary go on `unseen`, and a
   waiting job cancelled before it started (stopped, no summary) never blocks the next summary.
   Run: node test_downloads_store.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const stub = {
  name: 'stub', setup(b) {
    b.onResolve({ filter: /lib\/(api|sfx)$/ }, (a) => ({ path: a.path.endsWith('api') ? 'api' : 'sfx', namespace: 'stub' }));
    b.onLoad({ filter: /.*/, namespace: 'stub' }, (a) => ({ loader: 'js', contents: a.path === 'sfx'
      ? 'export const playJobEnd = () => { globalThis.__plays++; };'
      : `const call = (n) => (...a) => { globalThis.__calls.push(n); return Promise.resolve(n === 'DownloadStatus' ? globalThis.__snap : null); };
         export const DownloadStatus = call('DownloadStatus'), DownloadPause = call('p'), DownloadResume = call('r'), DownloadCancel = call('c'),
           DownloadCancelAll = call('DownloadCancelAll'), DownloadClearFinished = call('cf'), DownloadRetry = call('rt'), DownloadRetryFailed = call('rf'),
           DownloadDismiss = call('d');` }));
  },
};
(async () => {
const out = await esbuild.build({ entryPoints: [path.join(__dirname, 'src/views/Downloads/store.ts')], bundle: true, format: 'cjs', platform: 'node',
  write: false, absWorkingDir: __dirname, logLevel: 'silent', plugins: [stub], define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Date, Intl, setTimeout, clearTimeout,
  AbortController, __glob: () => files, __plays: 0, __calls: [], __snap: null };
g.globalThis = g; g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const { downloads, unseen } = g.module.exports;
const D = (() => { // pure helpers from the same lib the view uses
  const o = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/downloads.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
    absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
  const h = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Date, Intl, setTimeout, clearTimeout, AbortController, __glob: () => files };
  vm.runInNewContext(o.outputFiles[0].text, h, {}); return h.module.exports;
})();
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const J = (id, state, summary = null) => ({ id, name: id, art: '', kind: 'album', state, counts: { done: 0, skipped: 0, failed: 0, total: 0 }, rows: [], more_rows: 0, summary, orphan_set: '' });
const S = (jobs) => ({ paused: false, reason: '', reset_at: null, jobs });
let seen; unseen.subscribe((v) => (seen = v));

  g.__snap = S([J('q1', 'queued'), J('q2', 'running'), J('q3', 'running')]);
  await downloads.refresh();
  ok('nothing ended yet', g.__plays === 0 && seen.length === 0, [g.__plays, seen]);
  g.__snap = S([J('q1', 'stopped'), J('q2', 'done', { Done: 1 }), J('q3', 'stopped', { Cancelled: 1 })]);
  await downloads.cancelAll();
  ok('cancel all reached Go', g.__calls.includes('DownloadCancelAll'));
  ok('one sound for jobs ending together', g.__plays === 1, g.__plays);
  ok('only jobs with a summary are unseen', seen.join() === 'q2,q3', seen);
  ok('the first summary shows', D.nextSummary(g.__snap.jobs, '', seen)?.id === 'q2');
  await downloads.refresh();
  ok('a later poll plays nothing more', g.__plays === 1 && seen.join() === 'q2,q3', [g.__plays, seen]);
  // a stale unseen list (summary-less or gone id first) never blocks the next one
  ok('stale ids skipped', D.nextSummary(g.__snap.jobs, '', ['q1', 'gone', 'q3'])?.id === 'q3');
  ok('summary button on a summary-less job falls back', D.nextSummary(g.__snap.jobs, 'q1', ['q3'])?.id === 'q3');
  // an end that saved nothing is silent (v2: an all-skipped run never chimes); one that saved plays
  g.__snap = S([J('k1', 'running')]); await downloads.refresh();
  g.__snap = S([J('k1', 'done', { Done: 0, Skipped: 2 })]); await downloads.refresh();
  ok('all-skipped end is silent', g.__plays === 1, g.__plays);
  g.__snap = S([J('k1', 'done', { Done: 0, Skipped: 2 }), J('k2', 'running')]); await downloads.refresh();
  g.__snap = S([J('k1', 'done', { Done: 0, Skipped: 2 }), J('k2', 'done', { Done: 1 })]); await downloads.refresh();
  ok('an end that saved plays', g.__plays === 2, g.__plays);
  console.log(fail ? `downloads store: ${fail}/${n} failed` : `downloads store: ${n}/${n} ok`);
  process.exitCode = fail ? 1 : 0;
})();
