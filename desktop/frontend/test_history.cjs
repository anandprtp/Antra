/* History screen logic (src/lib/history.ts, C7 Task 10, C7-R11): one card per finished job with its counts, source counts,
   first error and an "Auto-sync" badge; Re-queue hands the entry's link to openLink (Preview), never downloads; Clear asks
   first. Also checks the view wires Re-queue to openLink. Run: node test_history.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const SRC = process.env.HIST_SRC || path.join(__dirname, 'src/lib/history.ts');
const out = esbuild.buildSync({ entryPoints: [SRC], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Date, Intl, RegExp, Error, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const H = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const E = (x = {}) => ({ id: 'e1', date: '2026-12-17T10:05:00Z', url: 'https://www.deezer.com/album/1', title: 'Some Album', artwork_url: '',
  total: 12, downloaded: 9, failed: 2, skipped: 1, error: '', sources: { deezer: 7, tidal: 2 }, origin: '', ...x });

(async () => {
  // counts: every non-zero part, in this order; nothing when the job ended with no rows
  ok('counts', H.countParts(E()).map((p) => p.text).join(' · ') === '9 saved · 1 already in your library · 2 failed', H.countParts(E()));
  ok('failed part is marked', H.countParts(E()).find((p) => p.bad).text === '2 failed');
  ok('zeros left out', H.countParts(E({ failed: 0, skipped: 0 })).map((p) => p.text).join() === '9 saved');
  ok('one saved, singular', H.countParts(E({ downloaded: 1, failed: 0, skipped: 0 }))[0].text === '1 saved');
  ok('all zero -> nothing saved', H.countParts(E({ downloaded: 0, failed: 0, skipped: 0 })).map((p) => p.text).join() === 'Nothing saved');

  // source counts: known names, largest first; mirrors folded into their service; an unknown id shows as written
  ok('sources sorted with names', H.sourceLine(E()) === 'Deezer 7 · TIDAL 2', H.sourceLine(E()));
  ok('mirror ids folded', H.sourceLine(E({ sources: { tidal_mirror: 3, qobuz: 5, deezer_mirror: 1, deezer: 1 } })) === 'Qobuz 5 · TIDAL 3 · Deezer 2', H.sourceLine(E({ sources: { tidal_mirror: 3, qobuz: 5, deezer_mirror: 1, deezer: 1 } })));
  ok('unknown id kept', H.sourceLine(E({ sources: { somewhere: 2 } })) === 'somewhere 2');
  ok('no sources -> empty', H.sourceLine(E({ sources: null })) === '' && H.sourceLine(E({ sources: {} })) === '');
  ok('zero counts dropped', H.sourceLine(E({ sources: { deezer: 0, tidal: 1 } })) === 'TIDAL 1');

  // error line: a known failure kind gets its sentence; other text is kept short; none when no error
  ok('no error', H.errorLine(E()) === '');
  ok('kind -> copy', H.errorLine(E({ error: 'no_source' })).length > 8 && !H.errorLine(E({ error: 'no_source' })).includes('no_source'));
  const generic = H.errorLine(E({ error: 'zzz-unknown-kind' }));
  ok('unknown text -> the generic sentence, never raw', generic.length > 8 && !generic.includes('zzz') && generic === H.errorLine(E({ error: 'Track not available in your region' })), generic);
  ok('raw path never shown', !H.errorLine(E({ error: 'open C:\\secret\\file.flac: denied' })).includes('secret'));
  ok('long raw text never shown', !H.errorLine(E({ error: 'x'.repeat(400) })).includes('xxx'));
  const entry = fs.readFileSync(path.join(__dirname, 'src/components/history/Entry.svelte'), 'utf8');
  ok('entry never puts e.error in the markup', !/e\.error/.test(entry.replace(/<script[\s\S]*?<\/script>/, '')), entry.length);

  // origin badge
  ok('auto-sync badge', H.originBadge(E({ origin: 'autosync' })) === 'Auto-sync');
  ok('no badge for the user', H.originBadge(E()) === '' && H.originBadge(E({ origin: 'other' })) === '');

  // title fallback: the link without its scheme
  ok('title', H.titleOf(E()) === 'Some Album');
  ok('title from link', H.titleOf(E({ title: '' })) === 'www.deezer.com/album/1');
  ok('no title, no link', H.titleOf(E({ title: '', url: '' })) === 'Untitled');

  // days: newest first, grouped under Today / Yesterday / a date; a bad date goes under "Earlier" and keeps its order
  const now = new Date(2026, 11, 17, 18, 0);
  const at = (d, h) => new Date(2026, 11, d, h, 5).toISOString();
  const list = [E({ id: 'a', date: at(17, 10) }), E({ id: 'b', date: at(17, 9) }), E({ id: 'c', date: at(16, 22) }), E({ id: 'd', date: at(3, 8) }), E({ id: 'x', date: 'garbage' })];
  const groups = H.groupByDay(list, now);
  ok('groups', groups.map((g) => g.label).join('|') === 'Today|Yesterday|3 December|Earlier', groups.map((g) => g.label));
  ok('group members', groups[0].items.map((e) => e.id).join() === 'a,b' && groups[3].items[0].id === 'x');
  ok('other year shows the year', H.dayLabel(new Date(2025, 4, 2), now) === '2 May 2025', H.dayLabel(new Date(2025, 4, 2), now));
  ok('time of day', /^\d\d:\d\d$/.test(H.timeOf(at(17, 10))) && H.timeOf('garbage') === '');
  ok('empty list', H.groupByDay([], now).length === 0);
  ok('total line', H.totalLine([E(), E()]) === '2 downloads' && H.totalLine([E()]) === '1 download');

  // Re-queue: asks Go for the link and hands it to openLink; a failure is reported, nothing opened
  const opened = [], msgs = [];
  const deps = { requeue: async (id) => (id === 'e1' ? 'https://www.deezer.com/album/1' : Promise.reject(new Error('that entry is gone'))), open: (l) => opened.push(l), fail: (m) => msgs.push(m) };
  await H.requeue('e1', deps);
  ok('requeue opens the link', opened.join() === 'https://www.deezer.com/album/1' && !msgs.length, { opened, msgs });
  await H.requeue('zz', deps);
  ok('requeue failure: nothing opened, told', opened.length === 1 && msgs.length === 1 && msgs[0].length > 5, msgs);
  await H.requeue('e1', { ...deps, requeue: async () => '' });
  ok('empty link not opened', opened.length === 1 && msgs.length === 2);

  // Clear asks first: ask() only opens the question; confirm() clears; cancel() does not
  let cleared = 0;
  const c = H.createClear({ clear: async () => { cleared++; } });
  c.ask();
  ok('ask does not clear', cleared === 0 && H.get(c.asking) === true);
  c.cancel();
  ok('cancel does not clear', cleared === 0 && H.get(c.asking) === false);
  c.ask(); const r = await c.confirm();
  ok('confirm clears once', cleared === 1 && H.get(c.asking) === false && r === true);
  const c2 = H.createClear({ clear: async () => { throw new Error('disk'); } });
  c2.ask(); ok('clear failure returns false', (await c2.confirm()) === false);
  const c3 = H.createClear({ clear: async () => { cleared++; } });
  ok('confirm without ask does nothing', (await c3.confirm()) === false && cleared === 1);

  // the view: Re-queue goes through requeue(..., open: openLink), Clear through the dialog
  const view = fs.readFileSync(process.env.HIST_VIEW || path.join(__dirname, 'src/views/History/History.svelte'), 'utf8');
  ok('view imports openLink', /import\s*\{\s*openLink\s*\}\s*from\s*'..\/..\/lib\/openLink'/.test(view));
  ok('view requeues with openLink', /requeue\([^)]*open:\s*openLink/.test(view));
  ok('view clears through createClear', /createClear\(/.test(view) && /ClearHistory/.test(view) && /<Dialog/.test(view));
  ok('no {@html} in the view', !/\{@html/.test(view));

  console.log(fail ? `history: ${fail} of ${n} FAILED` : `history: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
