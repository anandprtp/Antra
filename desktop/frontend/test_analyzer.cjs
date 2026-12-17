/* Analyzer queue and report copy (src/lib/analyzer.ts): files are analysed one at a time in add order, single/gallery
   mode, the "Fake lossless?" badge only for likely_lossy/upsampled on a lossless container, a low-confidence cutoff
   reads "uncertain", cancel stops the run and the queued files, a drop is read once Go has it, errors are plain.
   Run: node test_analyzer.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/analyzer.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Intl, setTimeout, clearTimeout, Uint8Array, atob, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const A = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const flush = async (k = 8) => { for (let i = 0; i < k; i++) await tick(); };
const rep = (x = {}) => ({ codec: 'flac', kbps: 900, sampleRate: 44100, bits: 16, channels: 2, durationS: 200, peakDb: -0.1, rmsDb: -14, truePeakDb: 0.2, lufsI: -9.1, lra: 6, cutoffHz: 21800, cutoffConfidence: 0.9, verdict: 'lossless', encoderGuess: '', truncated: false, spec: { cols: ['AAE='], maxHz: 22050, seconds: 200 }, ...x });

// badge only for likely_lossy / upsampled
for (const v of ['lossless', 'unknown', '']) ok(`no badge for ${v || 'empty'}`, !A.fakeBadge(rep({ verdict: v })));
ok('badge for likely_lossy', A.fakeBadge(rep({ verdict: 'likely_lossy' })));
ok('badge for upsampled', A.fakeBadge(rep({ verdict: 'upsampled', sampleRate: 96000, bits: 24 })));
ok('no badge on a lossy container (an MP3 is not a fake FLAC)', !A.fakeBadge(rep({ verdict: 'likely_lossy', codec: 'mp3' })));
ok('no badge without a report', !A.fakeBadge(null));
ok('badge text', A.BADGE_TEXT === 'Fake lossless?', A.BADGE_TEXT);

// verdict statement
const vs = (x) => A.verdict(rep(x));
ok('lossless statement', vs({}).tone === 'good' && /lossless/i.test(vs({}).title), vs({}));
ok('lossy statement names the encoder', vs({ verdict: 'likely_lossy', cutoffHz: 16000, encoderGuess: 'MP3 ≈128 kbps' }).detail.includes('MP3 ≈128 kbps') && vs({ verdict: 'likely_lossy' }).tone === 'bad');
ok('upsampled statement', vs({ verdict: 'upsampled', encoderGuess: '44.1/48 kHz source' }).detail.includes('44.1/48 kHz source') && vs({ verdict: 'upsampled' }).tone === 'bad');
ok('a lossy container is plainly lossy', vs({ verdict: 'likely_lossy', codec: 'aac' }).tone === 'plain', vs({ verdict: 'likely_lossy', codec: 'aac' }));
ok('unknown statement', vs({ verdict: 'unknown' }).tone === 'plain');
ok('statements differ', new Set(['lossless', 'likely_lossy', 'upsampled', 'unknown'].map((v) => vs({ verdict: v }).title)).size === 4);

// cutoff: low confidence shown as uncertain
ok('confident cutoff', A.cutoffText(rep({ cutoffHz: 16500, cutoffConfidence: 0.9 })) === '16.5 kHz', A.cutoffText(rep({ cutoffHz: 16500 })));
ok('low-confidence cutoff is uncertain', /uncertain/.test(A.cutoffText(rep({ cutoffHz: 16500, cutoffConfidence: 0.3 }))) && A.cutoffText(rep({ cutoffHz: 16500, cutoffConfidence: 0.3 })).includes('16.5 kHz'));
ok('just under the bar is uncertain', /uncertain/.test(A.cutoffText(rep({ cutoffHz: 16500, cutoffConfidence: 0.59 }))));
ok('no cutoff -> dash', A.cutoffText(rep({ cutoffHz: 0 })) === '—');

// facts: format and loudness rows, numbers formatted, truncated note
const f = A.facts(rep({ truncated: true, durationS: 3600 }));
const get = (k) => f.find((x) => x.key === k)?.value;
ok('format', get('format') === 'FLAC · 16-bit · 44.1 kHz · stereo', get('format'));
ok('duration notes the 10-minute cap', /10 min/.test(get('duration')) && get('duration').startsWith('60:00'), get('duration'));
ok('loudness', get('lufs') === '-9.1 LUFS' && get('truepeak') === '+0.2 dBTP' && get('lra') === '6.0 LU', [get('lufs'), get('truepeak'), get('lra')]);
ok('bitrate', get('bitrate') === '900 kbps');
ok('silence floors', A.facts(rep({ peakDb: -Infinity, lufsI: -70 })).find((x) => x.key === 'peak').value === '—');
ok('mono / 5.1', A.facts(rep({ channels: 1 })).find((x) => x.key === 'format').value.endsWith('mono') && A.facts(rep({ channels: 6 })).find((x) => x.key === 'format').value.endsWith('6 ch'));

// queue
(async () => {
  const calls = [];
  const waits = {};
  let cancelled = 0;
  const api = {
    Analyze: (id) => { calls.push(id); return new Promise((res) => { waits[id] = res; }); },
    CancelAnalyze: async () => { cancelled++; for (const k of Object.keys(waits)) { waits[k]({ report: null, err: 'Cancelled.' }); delete waits[k]; } },
    AnalyzerPick: async () => [{ id: 'a', name: 'a.flac' }, { id: 'b', name: 'b.flac' }, { id: 'c', name: 'c.flac' }],
    AnalyzerFolder: async () => [],
    AnalyzerDropped: async () => [],
    AnalyzerLocal: async (id) => (id === 'L1' ? { id: 'z', name: 'z.flac' } : { id: '', name: '' }),
  };
  const q = A.createAnalyzer(api);
  let st = A.read(q);
  ok('empty start', st.items.length === 0 && st.mode === 'single' && !st.busy);
  ok('pick adds', (await q.pick()) === 3);
  await flush();
  st = A.read(q);
  ok('one at a time', calls.join() === 'a' && st.items[0].state === 'running' && st.items[1].state === 'queued' && st.busy, [calls, st.items.map((i) => i.state)]);
  ok('3 files open in gallery', st.mode === 'gallery');
  ok('the first file is selected', st.selected === st.items[0].key);
  waits.a({ report: rep(), err: '' }); delete waits.a;
  await flush();
  st = A.read(q);
  ok('done then next', st.items[0].state === 'done' && st.items[0].report && calls.join() === 'a,b' && st.items[1].state === 'running', st.items.map((i) => i.state));
  waits.b({ report: null, err: 'Could not analyse this file: bad header' }); delete waits.b;
  await flush();
  st = A.read(q);
  ok('error kept as text, run goes on', st.items[1].state === 'error' && st.items[1].err === 'This file could not be analysed. It may be damaged or not an audio file.' && !st.items[1].err.includes('bad header') && calls.join() === 'a,b,c');
  ok('summary counts', A.summary(st.items).done === 1 && A.summary(st.items).error === 1 && A.summary(st.items).left === 1, A.summary(st.items));
  // cancel: the running one and the queued ones stop
  q.add([{ id: 'd', name: 'd.flac' }]);
  await q.cancel();
  await flush();
  st = A.read(q);
  ok('cancel asks Go', cancelled === 1);
  ok('cancel stops running and queued', st.items[2].state === 'cancelled' && st.items[3].state === 'cancelled' && !st.busy, st.items.map((i) => i.state));
  ok('cancel analyses nothing more', calls.join() === 'a,b,c', calls);
  // retry a cancelled file
  q.retry(st.items[3].key);
  await flush();
  ok('retry runs it again', calls.join() === 'a,b,c,d' && A.read(q).items[3].state === 'running');
  waits.d({ report: rep({ verdict: 'likely_lossy' }), err: '' }); delete waits.d;
  await flush();
  // a thrown binding becomes a plain error
  api.Analyze = () => Promise.reject(new Error('boom: C:\\secret\\path.flac'));
  q.add([{ id: 'e', name: 'e.flac' }]);
  await flush();
  st = A.read(q);
  ok('thrown -> generic text, no raw error', st.items[4].state === 'error' && !st.items[4].err.includes('secret'), st.items[4]);
  // ids without an id are dropped; local
  ok('empty ids are dropped', q.add([{ id: '', name: 'x' }]) === 0);
  ok('local id resolved', (await q.local('L1')) === 1 && (await q.local('nope')) === 0);
  // remove and select
  const k0 = A.read(q).items[0].key;
  q.select(k0); q.setMode('single');
  ok('select + mode', A.read(q).selected === k0 && A.read(q).mode === 'single');
  q.remove(k0);
  ok('remove moves the selection', !A.read(q).items.some((i) => i.key === k0) && A.read(q).selected !== k0 && A.read(q).selected);
  q.setMode('nonsense');
  ok('bad mode ignored', A.read(q).mode === 'single');
  await q.clear();
  ok('clear empties', A.read(q).items.length === 0 && A.read(q).selected === null);

  // drop: Go fills its list after the DOM drop; read until a new set appears, once
  let dropCalls = 0, dropSet = [];
  const api2 = { ...api, Analyze: () => new Promise(() => {}), AnalyzerDropped: async () => { dropCalls++; return dropSet; } };
  const q2 = A.createAnalyzer(api2, { dropWaits: [0, 0, 0, 0] });
  ok('nothing dropped -> 0', (await q2.dropped()) === 0 && dropCalls === 4, dropCalls);
  setTimeout(() => { dropSet = [{ id: 'p', name: 'p.flac' }]; }, 0);
  dropCalls = 0;
  const added = await q2.dropped();
  ok('dropped files read once Go has them', added === 1 && A.read(q2).items[0].name === 'p.flac', [added, dropCalls]);
  ok('the same drop is not added twice', (await q2.dropped()) === 0 && A.read(q2).items.length === 1);


  // Go slow to answer a stop: the file shows stopped at once, and files added after the stop still run
  const slowCalls = [];
  const q3 = A.createAnalyzer({ ...api, Analyze: (id) => { slowCalls.push(id); return new Promise(() => {}); }, CancelAnalyze: async () => {} });
  q3.add([{ id: 'h1', name: 'h1.flac' }, { id: 'h2', name: 'h2.flac' }]);
  await flush();
  await q3.cancel();
  ok('stop shows at once', A.read(q3).items.every((i) => i.state === 'cancelled') && !A.read(q3).busy, A.read(q3).items.map((i) => i.state));
  q3.add([{ id: 'h3', name: 'h3.flac' }]);
  await flush();
  ok('a file added after a stop runs', slowCalls.join() === 'h1,h3' && A.read(q3).items[2].state === 'running', slowCalls);
  // Go reports a stop it was not asked for here (app closing): the file reads as stopped, not as an error
  const q4 = A.createAnalyzer({ ...api, Analyze: async () => ({ report: null, err: 'Cancelled.' }) });
  q4.add([{ id: 'c1', name: 'c1.flac' }]);
  await flush();
  ok('Go\'s Cancelled. reads as stopped', A.read(q4).items[0].state === 'cancelled', A.read(q4).items[0]);
  // export names and status copy
  ok('exportable items are done ones', A.exportable([{ state: 'done', report: rep() }, { state: 'error' }]).length === 1);
  // Save all (T11-B, fix round 1): one folder per run, every PNG sent with that run's id, the run always ended
  const view = fs.readFileSync(path.join(__dirname, 'src/components/analyzer/Analyzer.svelte'), 'utf8');
  ok('Save all writes with its own run id', /run = await AnalyzerExportFolder\(\)/.test(view) && /SaveAnalyzerPNGInFolder\(run, i\.name, full\(i\)\)/.test(view));
  ok('Save all always ends its run', /finally \{[^}]*AnalyzerExportDone\(run\)/.test(view));
  console.log(fail ? `analyzer: ${fail} of ${n} FAILED` : `analyzer: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
