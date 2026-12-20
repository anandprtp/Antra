/* Downloads screen logic (src/lib/downloads.ts, C6 Task 6; adapted from Antra-GO's test_downloads.cjs to the C6 queue
   snapshot): counts and progress per job, rates/ETA, failure copy for every free failure kind (never raw text), row labels,
   the pause banner for every reason, the run summary, the job-end watcher and the poll cadence (500 ms with work, 5 s idle).
   Run: node test_downloads.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/downloads.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Date, Intl, setTimeout, clearTimeout, AbortController, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const D = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const near = (a, b) => Math.abs(a - b) < 1e-9;
const R = (id, state, extra = {}) => ({ id: 'j1:' + id, title: id, artist: 'A', state, kind: '', err: '', notes: null, done: 0, total: 0, quality: '', source: '', file: '', ...extra });
const J = (id, state, rows, extra = {}) => {
  const c = { done: 0, skipped: 0, failed: 0, total: rows.length };
  for (const r of rows) if (r.state in c) c[r.state]++;
  return { id, name: 'Album ' + id, art: '', kind: 'album', state, counts: c, rows, more_rows: 0, summary: null, orphan_set: '', ...extra };
};
const S = (jobs, extra = {}) => ({ paused: false, reason: '', reset_at: null, jobs, ...extra });

(async () => {
  // counts and progress: done + skipped are finished, failed never develops, running adds its byte share
  const rows = [R('a', 'done'), R('b', 'skipped'), R('c', 'running', { done: 50, total: 100 }), R('d', 'queued'), R('e', 'failed')];
  const j = J('j1', 'running', rows);
  const c = D.jobCounts(j);
  ok('counts', c.total === 5 && c.saved === 2 && c.failed === 1 && c.left === 2 && c.running.title === 'c', c);
  ok('progress = finished + running share', near(D.jobProgress(j), 2.5 / 5), D.jobProgress(j));
  ok('progress without a running row', near(D.jobProgress(J('x', 'done', [R('a', 'done'), R('b', 'failed')])), 0.5));
  ok('empty job -> 0, not NaN', D.jobProgress(J('x', 'done', [])) === 0);
  ok('more_rows counts in the total', D.jobCounts(J('x', 'queued', [R('a', 'queued')], { counts: { done: 0, skipped: 0, failed: 0, total: 80 }, more_rows: 79 })).total === 80);
  ok('rowShare unknown size', D.rowShare(R('a', 'running', { done: 5, total: 0 })) === undefined && near(D.rowShare(R('a', 'running', { done: 3, total: 4 })), 0.75));
  ok('rowShare clamped', D.rowShare(R('a', 'running', { done: 9, total: 4 })) === 1);
  ok('finished job', D.finished(J('x', 'done', [])) && D.finished(J('x', 'stopped', [])) && !D.finished(j) && !D.finished(J('x', 'queued', [])));

  // work and poll cadence: 500 ms while something runs or waits unpaused, else 5 s
  ok('working: running', D.working(S([j])));
  ok('working: queued unpaused', D.working(S([J('x', 'queued', [])])));
  ok('not working: queued but paused', !D.working(S([J('x', 'queued', [])], { paused: true, reason: 'user' })));
  ok('working: paused but a job still runs', D.working(S([j], { paused: true, reason: 'user' })));
  ok('not working: only finished', !D.working(S([J('x', 'done', [])])));
  ok('poll 500 with work', D.pollDelay(S([j])) === 500 && D.POLL_ACTIVE_MS === 500);
  ok('poll 5000 idle', D.pollDelay(S([])) === 5000 && D.POLL_IDLE_MS === 5000);

  // failure copy: every free kind has its own sentence; anything else is generic, never raw
  const kinds = ['daily_limit', 'signed_out', 'no_ffmpeg', 'no_source', 'cancelled', 'needs_spotify', 'too_large'];
  const copies = kinds.map((k) => D.failCopy(k));
  ok('every kind has copy', copies.every((s) => typeof s === 'string' && s.length > 8 && /\.$/.test(s) && !s.includes('fail.')), copies);
  ok('kinds differ', new Set([...copies, D.failCopy('')]).size === kinds.length + 1, copies);
  ok('FAIL_KINDS lists them', D.FAIL_KINDS.join() === kinds.join());
  const RAW = 'dial tcp 10.0.0.1: EOF';
  ok('raw kind -> generic', D.failCopy(RAW) === D.failCopy('') && D.failCopy(undefined) === D.failCopy('') && D.failCopy('other') === D.failCopy(''));
  ok('inherited names are not kinds', D.failCopy('toString') === D.failCopy('') && D.failCopy('__proto__') === D.failCopy(''));
  ok('a failed row never shows err', !D.rowSub(R('a', 'failed', { kind: 'no_source', err: RAW })).includes('10.0.0.1'));
  ok('a failed row shows its kind', D.rowSub(R('a', 'failed', { kind: 'no_ffmpeg' })) === D.failCopy('no_ffmpeg'));

  // row labels and sub line
  ok('row queued', D.rowState(R('a', 'queued')) === 'Queued');
  ok('row running', D.rowState(R('a', 'running')) === 'Downloading');
  ok('row running pct', D.rowState(R('a', 'running', { done: 426, total: 1000 })) === 'Downloading 43%');
  ok('row done', D.rowState(R('a', 'done')) === 'Done');
  ok('row skipped', D.rowState(R('a', 'skipped')) === 'Already in your library');
  ok('row failed', D.rowState(R('a', 'failed')) === 'Failed');
  ok('served names known sources only', D.rowSub(R('a', 'done', { source: 'deezer', quality: 'FLAC 16/44.1' })) === 'A · FLAC 16/44.1 · Deezer'
    && D.rowSub(R('a', 'done', { source: '<b>x</b>' })) === 'A', D.rowSub(R('a', 'done', { source: 'deezer', quality: 'FLAC 16/44.1' })));
  ok('done row with notes', /Saved, but: tag failed/.test(D.rowSub(R('a', 'done', { notes: ['tag failed'] }))));

  // banner for every pause reason
  ok('no banner while running', D.banner(S([j])) === null);
  const b = (reason, extra) => D.banner(S([], { paused: true, reason, ...extra }));
  ok('restored', b('restored').text === 'Picked up where you left off. Nothing downloads until you resume.' && b('restored').action === 'resume');
  ok('user', /^Paused\./.test(b('user').text) && b('user').action === 'resume');
  ok('sign_in', /signed out/.test(b('sign_in').text) && b('sign_in').action === 'resume' && b('sign_in').warn);
  const at = new Date(2026, 11, 7, 1, 5).toISOString();
  ok('daily_limit with the reset time', b('daily_limit', { reset_at: at }).text.includes(D.clockTime(at)) && /01:05/.test(D.clockTime(at)), b('daily_limit', { reset_at: at }));
  const today = new Date(2026, 11, 7, 6, 0);
  ok('reset later today: time only', D.clockTime(new Date(2026, 11, 7, 23, 30).toISOString(), today) === '23:30');
  ok('reset tomorrow says so', D.clockTime(new Date(2026, 11, 8, 5, 30).toISOString(), today) === '05:30 tomorrow', D.clockTime(new Date(2026, 11, 8, 5, 30).toISOString(), today));
  ok('reset tomorrow across a month end', D.clockTime(new Date(2027, 0, 1, 5, 30).toISOString(), new Date(2026, 11, 31, 22, 0)) === '05:30 tomorrow');
  ok('daily_limit without a time', !/\{time\}|Invalid/.test(b('daily_limit').text) && /limit/.test(b('daily_limit').text));
  ok('unreadable: no resume, says nothing is overwritten', !b('unreadable').action && /overwritten/.test(b('unreadable').text));
  ok('unknown reason -> plain paused', b('weird').text === b('user').text);

  // rates and ETA
  const rt = D.createRates();
  const run = (bytes) => [R('a', 'running', { done: bytes, total: 10000 })];
  rt.observe(run(0), 0); rt.observe(run(1000), 1000);
  ok('no rate before RATE_MIN_MS', rt.rate('j1:a') === 0);
  rt.observe(run(2000), 2000); rt.observe(run(3000), 3000);
  ok('rate after 3 s', near(rt.rate('j1:a'), 1000), rt.rate('j1:a'));
  rt.observe(run(100), 3500);
  ok('restart resets the rate', rt.rate('j1:a') === 0);
  rt.observe([], 4000);
  ok('gone rows forgotten', rt.rate('j1:a') === 0);
  ok('transfer text', D.transferText(R('a', 'running', { done: 1048576, total: 4194304 }), 1048576) === '1.0 MB of 4.0 MB · 1.0 MB/s · 3 s left', D.transferText(R('a', 'running', { done: 1048576, total: 4194304 }), 1048576));
  ok('transfer text without speed: no ETA', D.transferText(R('a', 'running', { done: 1048576, total: 4194304 }), 0) === '1.0 MB of 4.0 MB');
  const p = D.createPace();
  p.observe(0, true, 0); p.observe(1, true, 10000); p.observe(3, true, 30000);
  ok('pace per track', p.ms === 10000, p.ms);
  p.observe(3, false, 40000); p.observe(3, true, 400000); p.observe(4, true, 420000);
  ok('pause time not counted', p.ms === 0.7 * 10000 + 0.3 * 20000, p.ms);
  ok('eta copy', D.etaText(42000) === 'Under a minute left' && D.etaText(150000) === 'About 3 min left' && D.etaText(3 * 3600000) === 'About 3 h left');
  ok('eta unknown', D.etaText(0) === '' && D.etaText(NaN) === '' && D.etaText(-5) === '');

  // run summary
  const sum = { Done: 3, Skipped: 1, Failed: 2, DailyLimit: 2, Cancelled: false, SignedOut: true, Reset: at, Notes: ['Album ReplayGain could not be written to every file'], Orphans: ['01 - Old.flac'], Pruned: null };
  const L = D.summaryLines(sum);
  ok('summary counts', L.counts.saved === 3 && L.counts.skipped === 1 && L.counts.failed === 2, L.counts);
  ok('summary daily + reset + signed out', L.lines.some((x) => /2 tracks hit today/.test(x)) && L.lines.some((x) => x.includes(D.clockTime(at))) && L.lines.some((x) => /signed out/.test(x)), L.lines);
  ok('summary notes and orphans', L.notes.length === 1 && L.orphans.join() === '01 - Old.flac' && L.pruned.length === 0);
  ok('empty summary', (() => { const e = D.summaryLines(null); return e.counts.saved === 0 && !e.lines.length && !e.orphans.length; })());

  // snapshot normalising: nulls become arrays, junk becomes empty
  const sn = D.snapshotOf({ paused: true, reason: 'user', jobs: [{ id: 'a', rows: null, counts: null }] });
  ok('snapshot normalised', sn.paused && sn.jobs[0].rows.length === 0 && sn.jobs[0].counts.total === 0);
  const sj = D.snapshotOf({ jobs: [{ id: 'a', sources: { amazon: 2, deezer_mirror: 1, tidal: 0 } }, { id: 'b' }] }).jobs;
  ok('job sources kept and named', sj[0].sources.amazon === 2 && D.sourcesLine(sj[0].sources) === 'Amazon Music 2 · Deezer 1' && D.sourcesLine(sj[1].sources) === '');
  const grp = fs.readFileSync(path.join(__dirname, 'src/components/downloads/Group.svelte'), 'utf8');
  const sd = fs.readFileSync(path.join(__dirname, 'src/components/downloads/SummaryDialog.svelte'), 'utf8');
  ok('card and summary show the per-service line', /sourcesLine\(job\.sources\)/.test(grp) && /\{#if src\}/.test(grp) && /sourcesLine\(job\?\.sources\)/.test(sd) && /downloads\.summary\.sources/.test(sd));
  const dlv0 = fs.readFileSync(path.join(__dirname, 'src/views/Downloads/Downloads.svelte'), 'utf8');
  ok('auto summary waits while the palette is up', /!opened && \$paletteShown \? null : nextSummary/.test(dlv0) && /paletteShown\.set\(paletteOpen && inApp\)/.test(fs.readFileSync(path.join(__dirname, 'src/App.svelte'), 'utf8')));
  ok('junk snapshot', D.snapshotOf(null).jobs.length === 0 && D.snapshotOf({ jobs: 'x' }).jobs.length === 0);

  // job-end watcher: only jobs seen unfinished count, once
  const w = D.endWatcher();
  ok('restored done job is not new', w([J('old', 'done', [])]).length === 0);
  ok('running job not ended', w([J('a', 'running', [])]).length === 0);
  ok('a job that finishes ends once', w([J('a', 'done', [])]).map((x) => x.id).join() === 'a' && w([J('a', 'done', [])]).length === 0);
  w([J('b', 'queued', [])]);
  ok('a cancelled job ends', w([J('b', 'stopped', [])]).length === 1);
  w([J('c', 'running', [])]); w([]);
  ok('a cleared job never ends late', w([J('c', 'done', [])]).length === 0);
  // a job that started and finished between two polls (a playlist rerun that skips every track) still ends:
  // its summary is where the orphan question is asked (QA 2026-12-19)
  ok('a job first seen finished after startup ends', w([J('c', 'done', []), J('d', 'done', [])]).map((x) => x.id).join() === 'd');
  ok('...once', w([J('d', 'done', [])]).length === 0);

  // which summary shows: the opened job, else the first unseen one that has a summary; summary-less ids never block
  const jobsS = [J('s0', 'stopped', []), J('s1', 'done', [], { summary: { Done: 1 } }), J('s2', 'done', [], { summary: { Done: 2 } })];
  ok('summary-less unseen id skipped', D.nextSummary(jobsS, '', ['s0', 's1'])?.id === 's1');
  ok('gone id skipped', D.nextSummary(jobsS, '', ['zz', 's2'])?.id === 's2');
  ok('opened wins', D.nextSummary(jobsS, 's2', ['s1'])?.id === 's2');
  ok('opened without summary falls back', D.nextSummary(jobsS, 's0', ['s1'])?.id === 's1');
  ok('nothing to show', D.nextSummary(jobsS, '', ['s0']) === null);
  ok('pruneUnseen keeps only summaries', D.pruneUnseen(['s0', 'zz', 's1'], jobsS).join() === 's1');
  // closing a summary that opened by itself marks every ended job seen: 17 queued jobs were 16 dialogs in a row (QA 2026-12-19)
  ok('closing an auto summary clears the rest', D.afterClose(['s1', 's2'], 's1', false, jobsS).length === 0);
  ok('closing an opened summary keeps the rest', D.afterClose(['s1', 's2'], 's1', true, jobsS).join() === 's2');
  // ...except a job still waiting for an orphan decision: its summary is the only place that offers delete/dismiss
  const jobsO = [...jobsS, J('s3', 'done', [], { summary: { Done: 0, Orphans: ['x.mp3'] }, orphan_set: 'o1' })];
  ok('an orphan decision survives an auto close', D.afterClose(['s1', 's2', 's3'], 's1', false, jobsO).join() === 's3');
  // orphan delete outcome: honest counts on partial failure, never the raw error
  ok('delete all ok', D.deleteOutcome(3, 3, null).text === 'Deleted 3 files.' && !D.deleteOutcome(3, 3, null).error);
  const part = D.deleteOutcome(5, 0, new Error('2 file(s) could not be removed'));
  ok('partial delete counts', part.error && /3/.test(part.text) && /2/.test(part.text) && !/file\(s\)/.test(part.text), part);
  ok('other delete failure', D.deleteOutcome(5, 0, 'no music folder is chosen').text === "Couldn't delete those files.");
  // a cancelled job's waiting rows read stopped
  ok('stopped job queued row', D.rowState(R('a', 'queued'), 'stopped') === 'Stopped' && D.rowState(R('a', 'queued')) === 'Queued');
  ok('service names', D.serviceName('spotify') === 'Spotify' && D.serviceName('deezer') === 'Deezer' && D.serviceName('constructor') === '' && D.serviceName('x') === '');

  // the store: cadence, one snapshot per change, actions refresh, job end hook
  const sleeps = [], signals = [];
  let snap = S([j]);
  const calls = [];
  let wake = null;
  const deps = {
    status: async () => snap,
    sleep: (ms, signal) => { sleeps.push(ms); signals.push(signal); return new Promise((r) => (wake = r)); },
    pause: async () => calls.push('pause'), resume: async () => calls.push('resume'), cancel: async (id) => calls.push('cancel ' + id),
    cancelAll: async () => calls.push('cancelAll'), clearFinished: async () => calls.push('clear'), retry: async (id) => calls.push('retry ' + id),
    retryFailed: async (id) => calls.push('retryFailed ' + id), dismiss: async (id) => calls.push('dismiss ' + id),
  };
  const st = D.createDownloads(deps);
  const ends = [];
  const batches = [];
  st.onEnd((xs) => { batches.push(xs.length); for (const x of xs) ends.push(x.id); });
  let sets = 0;
  st.queue.subscribe(() => sets++);
  st.start();
  await new Promise((r) => setTimeout(r, 5));
  ok('first sleep 500 with work', sleeps[0] === 500, sleeps);
  wake(); await new Promise((r) => setTimeout(r, 5));
  ok('same answer -> no new snapshot', sets === 2, sets);
  snap = S([J('j1', 'done', rows, { summary: { Done: 1 } })]);
  wake(); await new Promise((r) => setTimeout(r, 5));
  ok('job end hook fires', ends.join() === 'j1', ends);
  ok('idle -> 5 s', sleeps[sleeps.length - 1] === 5000, sleeps);
  snap = S([J('j2', 'queued', [])]);
  await st.retry('j1:e');
  await new Promise((r) => setTimeout(r, 5));
  ok('action wakes the idle sleep and polls at 500', calls.includes('retry j1:e') && sleeps[sleeps.length - 1] === 500, sleeps);
  ok('the woken sleep is cancelled (no stray timer)', signals[signals.length - 2] && signals[signals.length - 2].aborted === true, signals.map((x) => x && x.aborted));
  // a cancelled queued job (stopped, no summary) is not an end; two jobs ending in one poll are one batch (one sound)
  snap = S([J('q1', 'queued', []), J('q2', 'running', []), J('q3', 'running', [])]);
  await st.refresh();
  ends.length = 0; batches.length = 0;
  snap = S([J('q1', 'stopped', []), J('q2', 'done', [], { summary: { Done: 1 } }), J('q3', 'stopped', [], { summary: { Cancelled: 1 } })]);
  await st.cancelAll();
  ok('summary-less stopped job is not reported', !ends.includes('q1'), ends);
  ok('jobs ending together come as one batch', batches.length === 1 && batches[0] === 2 && ends.join() === 'q2,q3', [batches, ends]);
  st.start(); // a second start does not run a second loop
  await new Promise((r) => setTimeout(r, 5));
  const before = sleeps.length;
  wake(); await new Promise((r) => setTimeout(r, 5));
  ok('one loop only', sleeps.length === before + 1, [before, sleeps.length]);
  const pend = [];
  const st3 = D.createDownloads({ ...deps, sleep: () => new Promise((r) => pend.push(r)) });
  st3.start(); st3.start();
  await new Promise((r) => setTimeout(r, 5));
  ok('start twice runs one loop', pend.length === 1, pend.length);

  const st2 = D.createDownloads({ ...deps, status: async () => { throw new Error('down'); }, sleep: () => new Promise(() => {}) });
  st2.queue.set(S([j]));
  st2.start(); await new Promise((r) => setTimeout(r, 5));
  let kept; st2.queue.subscribe((x) => (kept = x))();
  ok('a failed poll keeps the last snapshot', kept.jobs.length === 1);
  for (const [f, a] of [['pause', []], ['resume', []], ['cancel', ['j9']], ['cancelAll', []], ['clearFinished', []], ['retryFailed', ['j9']], ['dismiss', ['j9:r']]]) {
    calls.length = 0; await st[f](...a);
    ok(`${f} reaches Go`, calls.length === 1, calls);
  }

  // the job-end sound choice (lib/sfx.ts): kept under antra.free.sound, junk falls back, off plays nothing
  const so = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/sfx.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' });
  const sg = { module: { exports: {} }, console, Math, Object, JSON, Number, Date, globalThis: {} };
  sg.exports = sg.module.exports;
  vm.runInNewContext(so.outputFiles[0].text, sg, {});
  const X = sg.module.exports;
  // the job end plays what Appearance and the palette store (lib/palette), not a second copy of the choice
  const storeSrc = fs.readFileSync(path.join(__dirname, 'src/views/Downloads/store.ts'), 'utf8');
  const appear = fs.readFileSync(path.join(__dirname, 'src/components/settings/Appearance.svelte'), 'utf8');
  ok('job-end sound reads the Appearance choice', /playJobEnd\(getSound\(\), getSoundVol\(\)\)/.test(storeSrc) && /from '\.\.\/\.\.\/lib\/palette'/.test(storeSrc)
    && /getSound, setSound, getSoundVol, setSoundVol/.test(appear));
  ok('off plays nothing', X.playJobEnd('off', 50) === false);

  // preview errors: Go's raw text maps to plain copy, never shown as is
  ok('link: private', D.linkErrorCopy('apple: playlist not found (it must be public)') === 'This playlist is private. Make it public and try again.');
  ok('link: not found', D.linkErrorCopy('apple: album not found') === 'Nothing was found at this link.' && D.linkErrorCopy('deezer: no data') === 'Nothing was found at this link.');
  ok('link: unsupported', /not supported/.test(D.linkErrorCopy('deezer: unsupported link kind "artist"')));
  ok('link: busy', /Too many/.test(D.linkErrorCopy('deezer: quota limit exceeded')));
  ok('link: cancelled', D.linkErrorCopy('cancelled') === 'Cancelled.');
  ok('link: anything else generic, never raw', D.linkErrorCopy('apple: web player page: dial tcp 1.2.3.4 (HTTP 502)') === D.linkErrorCopy('') && !D.linkErrorCopy('dial tcp 1.2.3.4').includes('1.2.3.4'));

  ok('export formats', D.EXPORT_FORMATS.join() === 'csv,txt,m3u8,xspf,json');

  // I3: a missing music folder pauses the queue with its own banner (and a way to fix it)
  { const b = D.banner(S([], { paused: true, reason: 'no_library' }));
    ok('no_library banner', b && b.reason === 'no_library' && b.warn && b.action === 'resume' && b.text === 'Your music folder is not available. Reconnect it or choose another in Settings, then resume.', b); }
  // I4: enqueue without a music folder says so and offers the folder picker; other errors keep the generic copy
  { const c = D.queueErrorCopy('no_library');
    ok('no folder copy', c.text === 'Choose a music folder first.' && c.folder === true, c);
    const g = D.queueErrorCopy('that preview is gone');
    ok('other errors stay generic', g.text === "Couldn't add that to the queue." && g.folder === false, g);
    ok('error objects too', D.queueErrorCopy(new Error('no_library')).folder === true && D.queueErrorCopy(undefined).folder === false); }
  // I3: an all-failed or never-run job does not count toward the sponsor toast
  ok('sponsor counts a job that saved something', D.sponsorWorthy(J('x', 'done', [R('a', 'done'), R('b', 'failed')])));
  ok('sponsor skips all-failed and cancelled jobs', !D.sponsorWorthy(J('x', 'done', [R('a', 'failed')])) && !D.sponsorWorthy(J('x', 'stopped', [R('a', 'done')])));
  // pasted artist links (C7-R15, fix round 1): alone -> open the first and count what was not opened; with releases -> offer it
  const AP = (a, rel = 0, err = 0, junk = 0) => D.artistPaste({ Artists: a, Releases: Array(rel).fill({}), Errors: Array(err).fill({}), Junk: Array(junk).fill('x') });
  ok('no artist: nothing to do', AP([]) === null && AP(null) === null);
  ok('one artist alone opens it, nothing skipped', JSON.stringify(AP(['spotify:a'])) === JSON.stringify({ open: 'spotify:a', offer: null, skipped: 0, count: 1 }));
  ok('extra artists and junk lines are counted, not dropped silently', AP(['spotify:a', 'apple:b'], 0, 0, 2).skipped === 3 && AP(['spotify:a', 'apple:b'], 0, 0, 2).open === 'spotify:a');
  ok('with releases the artist is offered, with its count', (() => { const p = AP(['spotify:a', 'apple:b'], 1); return p.open === null && p.offer === 'spotify:a' && p.count === 2; })());
  ok('with errors the artist is offered too', AP(['spotify:a'], 0, 1).offer === 'spotify:a');
  const dlv = fs.readFileSync(path.join(__dirname, 'src/views/Downloads/Downloads.svelte'), 'utf8');
  ok('Downloads names the skipped lines and keeps the text then', /artist_skipped', \{ count: p\.skipped \}/.test(dlv) && /if \(!p\.skipped\) text = ''/.test(dlv) && /artist_found', \{ count: p\.count \}/.test(dlv));
  ok('right-click pastes into the link box (v2)', /oncontextmenu=\{pasteHere\}/.test(dlv) && /e\.preventDefault\(\);\r?\n\s*const clip = await ClipboardGetText\(\)/.test(dlv));
  console.log(fail ? `downloads: ${fail} of ${n} FAILED` : `downloads: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
