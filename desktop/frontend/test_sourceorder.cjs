/* Custom source order (Settings > Sources & sync "Download from", src/lib/sourceOrder.ts + components/settings/SourceOrder.svelte)
   and the per-source reasons on a failed row (src/lib/downloads.ts triedCopy): list editing never empties the list or
   invents a source, reorder works by buttons (keyboard), sources that cannot give the format are marked, and Go's
   per-source answers become copy (never raw text, never an unknown service). Run: node test_sourceorder.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const load = (p) => {
  const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, p)], bundle: true, format: 'cjs', platform: 'node', write: false,
    absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
  const g = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Date, Intl, setTimeout, clearTimeout, AbortController, __glob: () => files };
  g.exports = g.module.exports;
  vm.runInNewContext(out.outputFiles[0].text, g, {});
  return g.module.exports;
};
const S = load('src/lib/sourceOrder.ts'), D = load('src/lib/downloads.ts');
const read = (p) => fs.readFileSync(path.join(__dirname, p), 'utf8');
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const eq = (a, b) => JSON.stringify(a) === JSON.stringify(b);

// the list Go keeps
const goSources = [...fs.readFileSync(path.join(__dirname, '../internal/format/format.go'), 'utf8').match(/var Sources = \[\]string\{([^}]*)\}/)[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
ok('CUSTOM_SOURCES is Go format.Sources', eq(S.CUSTOM_SOURCES, goSources), { ts: S.CUSTOM_SOURCES, go: goSources });
ok('Qobuz offered (free gateway serves it since 2026-12-19)', S.CUSTOM_SOURCES.includes('qobuz'));
ok('cleanOrder: known, once, in order', eq(S.cleanOrder(['amazon', 'soulseek', 'tidal', 'amazon', 7]), ['amazon', 'tidal']));
ok('cleanOrder: junk is empty', eq(S.cleanOrder('tidal'), []) && eq(S.cleanOrder(null), []));

// reorder
const o = ['amazon', 'tidal', 'deezer'];
ok('move up', eq(S.moveSource(o, 'tidal', -1), ['tidal', 'amazon', 'deezer']));
ok('move down', eq(S.moveSource(o, 'tidal', 1), ['amazon', 'deezer', 'tidal']));
ok('first cannot go up', eq(S.moveSource(o, 'amazon', -1), o));
ok('last cannot go down', eq(S.moveSource(o, 'deezer', 1), o));
ok('move leaves the input alone', eq(o, ['amazon', 'tidal', 'deezer']));
ok('moving an unchosen source changes nothing', eq(S.moveSource(o, 'apple', 1), o));

// choose / drop
ok('add goes last', eq(S.chooseSource(o, 'apple', true), ['amazon', 'tidal', 'deezer', 'apple']));
ok('add twice is once', eq(S.chooseSource(o, 'tidal', true), o));
ok('unknown source never added', eq(S.chooseSource(o, 'soulseek', true), o));
ok('drop', eq(S.chooseSource(o, 'tidal', false), ['amazon', 'deezer']));
ok('the last source stays', eq(S.chooseSource(['amazon'], 'amazon', false), ['amazon']));

// Custom's start: the stored order, else what gives the format, never empty
ok('start keeps the stored order', eq(S.startOrder(['deezer'], ['tidal', 'amazon']), ['deezer']));
ok('start from the format', eq(S.startOrder([], ['tidal', 'amazon', 'deezer', 'netease']), ['tidal', 'amazon', 'deezer', 'netease']));
ok('start never empty', S.startOrder(null, []).length === 1);

// format marks
ok('cannotGive marks lossy-only sources for FLAC', eq(S.cannotGive(['youtube', 'tidal', 'apple'], ['tidal', 'amazon', 'deezer', 'netease']), ['youtube', 'apple']));
ok('cannotGive marks nothing while unknown', eq(S.cannotGive(['youtube'], null), []));

// failed row reasons
const R = (extra) => ({ id: 'j:1', title: 'T', artist: 'A', state: 'failed', kind: 'no_source', err: 'job: no source could provide this track: x', notes: null, done: 0, total: 0, quality: '', source: '', file: '', ...extra });
ok('amazon only, not available', eq(D.triedCopy(['amazon:lossless: not available']), ['Amazon Music: not available for this track']));
ok('steps of one source that answered alike show once', eq(D.triedCopy(['tidal:hires: not available', 'tidal:lossless: not available']), ['TIDAL: not available for this track']));
ok('format not offered', eq(D.triedCopy(['youtube: format not offered']), ['YouTube Music: does not offer the format you chose']));
ok('order kept', eq(D.triedCopy(['amazon:hires: needs FFmpeg (not found)', 'tidal:hires: timed out', 'deezer:lossless: no match']),
  ['Amazon Music: needs FFmpeg', 'TIDAL: busy, try again later', 'Deezer: no matching track']));
ok('preview and quality refusals', eq(D.triedCopy(['tidal:lossless: only 30 s of a 200 s track (preview or cut-off), refused', 'amazon:hires: only 16-bit, refused']),
  ['TIDAL: only had a preview', 'Amazon Music: only had a lower quality']));
const odd = D.triedCopy(['tidal:lossless: id lookup failed (HTTP 500 secret)', 'mystery: not available', 'garbage']);
ok('unknown answer is generic, unknown service and junk are dropped', eq(odd, ['TIDAL: did not work']), odd);
ok('no raw text ever', !D.triedCopy(['tidal:lossless: id lookup failed (HTTP 500 secret)']).join().includes('500'));
const sub2 = D.rowSub(R({ tried: ['amazon:lossless: not available', 'tidal:lossless: no match'] }));
ok('failed row shows the reasons', sub2 === 'Amazon Music: not available for this track · TIDAL: no matching track', sub2);
ok('failed row without reasons keeps the kind copy', D.rowSub(R({ tried: null })) === 'No source had this track.');
ok('other kinds keep their copy', D.rowSub(R({ kind: 'daily_limit', tried: ['deezer:lossless: daily limit reached'] })) === "Today's free limit is reached.");
const s = D.snapshotOf({ jobs: [{ id: 'j', rows: [R({ tried: ['amazon:lossless: not available'] })], counts: {} }] });
ok('tried survives the snapshot', eq(s.jobs[0].rows[0].tried, ['amazon:lossless: not available']));

// the component: buttons with labels (keyboard reorder, not drag), Go's format answer, live announcements
const C = read('src/components/settings/SourceOrder.svelte');
ok('reorder by buttons, no drag', /data-dir="-1"[\s\S]*?onclick=\{\(\) => move\(id, -1\)\}/.test(C) && /data-dir="1"[\s\S]*?onclick=\{\(\) => move\(id, 1\)\}/.test(C) && !/draggable|ondrag/.test(C));
ok('each button names its source', /aria-label=\{t\('settings\.source_up', \{ source: name\(id\) \}\)\}/.test(C) && /aria-label=\{t\('settings\.source_down'/.test(C) && /aria-label=\{t\('settings\.source_remove'/.test(C));
ok('ends are disabled, the last source cannot be removed', /disabled=\{i === 0\}/.test(C) && /disabled=\{i === order\.length - 1\}/.test(C) && /disabled=\{order\.length === 1\}/.test(C));
ok('focus follows the moved source', /await tick\(\);[\s\S]*?\.focus\(\)/.test(C));
ok('moves are announced', /aria-live="polite">\{said\}/.test(C) && /said = t\('settings\.source_moved'/.test(C));
ok('format support comes from Go', /SourcesFor\(f, a\)/.test(C) && /prefs\.allow_16bit_fallback/.test(C));
ok('a source that cannot give the format says so', /\{#if lacks\}[\s\S]*?settings\.source_cannot/.test(C));
ok('none can give it: an alert', /\{#if noneGive\}<p[^>]*role="alert"/.test(C));
ok('Custom starts from a full list', /set\('source_order', startOrder\(/.test(C));
ok('Auto keeps the skip switches', /set\('disabled_sources', toggleSource\(/.test(C));
ok('a list with a name', /<ol class="order"[^>]*aria-labelledby="so-head"/.test(C));
const SS = read('src/views/Settings/SourcesSync.svelte');
ok('Sources & sync mounts it', /<SourceOrder \{prefs\} \{saved\} \{set\} \/>/.test(SS));
const TR = read('src/components/downloads/TrackRows.svelte');
ok('the full reason is on hover for a failed row', /title=\{r\.state === 'failed' \? sub : undefined\}>\{sub\}/.test(TR));

console.log(fail ? `sourceorder: ${fail} of ${n} FAILED` : `sourceorder: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
