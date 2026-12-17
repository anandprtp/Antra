/* Search + Artist logic (src/lib/catalog.ts, C7 Task 9): kind/source switch, 300 ms debounce, stale answers dropped by
   request id, the fallback-source note, a failed search, artist rows -> go('artist', service:id), release/song rows ->
   openLink(url), the discography picker (route id, per-group and all states, the multi-link preview text).
   Run: node test_catalog.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/catalog.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, Number, String, Intl, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const C = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };

// fake clock: timers fire only when told
function clock() {
  let now = 0, id = 0; const q = [];
  return {
    set: (f, ms) => { q.push({ id: ++id, at: now + ms, f }); return id; },
    clear: (i) => { const k = q.findIndex((x) => x.id === i); if (k >= 0) q.splice(k, 1); },
    tick: (ms) => { now += ms; for (const x of q.filter((x) => x.at <= now)) { q.splice(q.indexOf(x), 1); x.f(); } },
  };
}
const flush = () => new Promise((r) => setImmediate(r));
const row = (Kind, ID, extra = {}) => ({ Kind, ID, Title: 'T' + ID, Artist: 'A', Album: '', Year: '', ArtURL: '', URL: 'https://x/' + ID, DurationMs: 0, ...extra });

(async () => {
  ok('debounce is 300 ms', C.SEARCH_DEBOUNCE_MS === 300);
  ok('kinds and sources', C.KINDS.join() === 'song,album,artist' && C.SOURCES.join() === 'spotify,apple');

  // debounce: only the last text after 300 ms quiet is searched
  {
    const t = clock(), calls = [], states = [];
    const s = C.createSearch((q, k, src) => { calls.push([q, k, src]); return Promise.resolve({ Rows: [row(k, '1')], Source: src, Note: '' }); }, (st) => states.push(st), { setTimeout: t.set, clearTimeout: t.clear });
    s.set('a', 'song', 'spotify'); t.tick(100); s.set('ab', 'song', 'spotify'); t.tick(299);
    ok('nothing before 300 ms quiet', calls.length === 0, calls);
    t.tick(1); await flush();
    ok('one search with the last text', calls.length === 1 && calls[0].join() === 'ab,song,spotify', calls);
    const last = states[states.length - 1];
    ok('done state carries rows and source', last.status === 'done' && last.rows.length === 1 && last.source === 'spotify' && last.q === 'ab', last);
    ok('loading shown while waiting', states.some((x) => x.status === 'loading'));
    // kind / source switch searches again with the new pair
    s.set('ab', 'album', 'apple'); t.tick(300); await flush();
    ok('kind and source switch are passed on', calls[1] && calls[1].join() === 'ab,album,apple', calls);
    // an empty query is idle at once, never searched
    s.set('   ', 'album', 'apple'); t.tick(1000); await flush();
    ok('empty query: idle, no call', calls.length === 2 && states[states.length - 1].status === 'idle');
  }

  // stale answers: a slow first answer that lands after the second is dropped
  {
    const t = clock(), pend = {}, states = [];
    const s = C.createSearch((q) => new Promise((r) => { pend[q] = r; }), (st) => states.push(st), { setTimeout: t.set, clearTimeout: t.clear });
    s.set('old', 'song', 'spotify'); t.tick(300);
    s.set('new', 'song', 'spotify'); t.tick(300);
    pend.new({ Rows: [row('song', 'n')], Source: 'spotify', Note: '' }); await flush();
    pend.old({ Rows: [row('song', 'o')], Source: 'spotify', Note: '' }); await flush();
    const last = states[states.length - 1];
    ok('stale answer dropped', last.q === 'new' && last.rows[0].ID === 'n', last);
    // typing to empty while a search is out: its answer must not land
    s.set('again', 'song', 'spotify'); t.tick(300); s.set('', 'song', 'spotify');
    pend.again({ Rows: [row('song', 'a')], Source: 'spotify', Note: '' }); await flush();
    ok('cleared query drops the answer', states[states.length - 1].status === 'idle');
  }

  // fallback note, failure, nothing found
  {
    const t = clock(); let ans; const states = [];
    const s = C.createSearch(() => (ans instanceof Error ? Promise.reject(ans) : Promise.resolve(ans)), (st) => states.push(st), { setTimeout: t.set, clearTimeout: t.clear });
    ans = { Rows: [row('artist', '9')], Source: 'apple', Note: 'Spotify did not find anything, so these are Apple Music results.' };
    s.set('x', 'artist', 'spotify'); t.tick(300); await flush();
    let last = states[states.length - 1];
    ok('fallback note shown with rows', last.status === 'done' && last.note.startsWith('Spotify did not') && last.source === 'apple', last);
    ans = { Rows: [], Source: 'apple', Note: 'Search is not available right now. Check your connection and try again.' };
    s.retry(); await flush();
    last = states[states.length - 1];
    ok('a note with no rows is an error', last.status === 'error' && last.note.startsWith('Search is not available'), last);
    ans = new Error('dial tcp boom');
    s.retry(); await flush();
    last = states[states.length - 1];
    ok('a rejected call is an error, never raw text', last.status === 'error' && !last.note.includes('dial') && last.note.length > 0, last);
    ans = { Rows: [], Source: 'spotify', Note: '' };
    s.retry(); await flush();
    last = states[states.length - 1];
    ok('nothing found is done with no rows', last.status === 'done' && last.rows.length === 0 && last.note === '', last);
    ans = { Rows: null, Source: 'spotify', Note: '' };
    s.retry(); await flush();
    ok('null rows read as empty', states[states.length - 1].rows.length === 0);
  }

  // opening a row
  {
    const nav = []; const deps = { go: (r, id) => nav.push(['go', r, id]), openLink: (u) => nav.push(['link', u]) };
    C.openRow(row('artist', '42'), 'apple', deps);
    ok('artist row -> artist route with the answering service', JSON.stringify(nav[0]) === '["go","artist","apple:42"]', nav);
    C.openRow(row('album', '7'), 'spotify', deps);
    ok('album row -> openLink(url)', JSON.stringify(nav[1]) === '["link","https://x/7"]', nav);
    C.openRow(row('song', '8'), 'spotify', deps);
    ok('song row -> openLink(url)', JSON.stringify(nav[2]) === '["link","https://x/8"]', nav);
    C.openRow(row('album', '9', { URL: 'javascript:alert(1)' }), 'spotify', deps);
    C.openRow(row('album', '9', { URL: '' }), 'spotify', deps);
    ok('non-https link is never opened', nav.length === 3, nav);
  }

  // stored choices
  {
    const mem = {}; const st = { getItem: (k) => (k in mem ? mem[k] : null), setItem: (k, v) => { mem[k] = String(v); } };
    ok('defaults', C.loadChoice(st, 'kind') === 'song' && C.loadChoice(st, 'source') === 'spotify');
    C.saveChoice(st, 'kind', 'artist'); C.saveChoice(st, 'source', 'apple');
    ok('stored under antra.free.search.*', mem['antra.free.search.kind'] === 'artist' && mem['antra.free.search.source'] === 'apple', mem);
    ok('read back', C.loadChoice(st, 'kind') === 'artist' && C.loadChoice(st, 'source') === 'apple');
    mem['antra.free.search.kind'] = 'podcast';
    ok('unknown stored value falls back', C.loadChoice(st, 'kind') === 'song');
    ok('a throwing storage falls back', C.loadChoice({ getItem() { throw new Error(); } }, 'source') === 'spotify');
  }

  // the discography picker
  {
    ok('route id parsed', JSON.stringify(C.parseArtistRoute('spotify:abc')) === '{"service":"spotify","id":"abc"}');
    ok('route id with a colon in it', C.parseArtistRoute('apple:12:3').id === '12:3');
    ok('bad route ids', [undefined, '', 'abc', 'deezer:1', 'spotify:'].every((x) => C.parseArtistRoute(x) === null));
    const groups = [{ Kind: 'album', Releases: [row('album', 'a1'), row('album', 'a2')] }, { Kind: 'single', Releases: [row('single', 's1', { URL: 'http://bad' })] }];
    ok('pick key is the url', C.pickKey(groups[0].Releases[0]) === 'https://x/a1');
    const picked = new Set(['https://x/a2']);
    ok('group state some', C.groupState(groups[0], picked) === 'some');
    ok('group state none', C.groupState(groups[1], picked) === 'none');
    picked.add('https://x/a1');
    ok('group state all', C.groupState(groups[0], picked) === 'all');
    ok('empty group reads none', C.groupState({ Kind: 'album', Releases: [] }, picked) === 'none');
    const sel = C.togglePicks(new Set(), groups[0].Releases, true);
    ok('toggle a group on', sel.picked.size === 2 && !sel.refused);
    ok('toggle a group off', C.togglePicks(sel.picked, groups[0].Releases, false).picked.size === 0);

    // the cap: the Download screen takes at most links.MaxLinks (50) links, so the picker never holds more
    ok('cap is 50 (links.MaxLinks)', C.MAX_PICK === 50);
    const many = Array.from({ length: 120 }, (_, i) => row('album', 'm' + i));
    const big = [{ Kind: 'album', Releases: many }];
    const all = C.togglePicks(new Set(), many, true);
    ok('select all takes the first 50', all.picked.size === 50 && all.refused && all.picked.has('https://x/m0') && all.picked.has('https://x/m49') && !all.picked.has('https://x/m50'), all.picked.size);
    const one = C.togglePicks(all.picked, [many[80]], true);
    ok('a tick past 50 is refused', one.refused && one.picked.size === 50 && !one.picked.has('https://x/m80'));
    const back = C.togglePicks(all.picked, [many[0]], false);
    ok('untick is never refused', !back.refused && back.picked.size === 49);
    ok('a tick under the cap is fine', !C.togglePicks(back.picked, [many[80]], true).refused);
    ok('re-ticking a picked release at the cap is not refused', !C.togglePicks(all.picked, [many[3]], true).refused);
    const capMsg = C.capNote(all.picked.size, C.selectable(big));
    ok('cap note says it plainly', capMsg === 'Up to 50 releases at a time: 50 of 120 selected.', capMsg);
    ok('preview text never holds more than 50 links', C.previewText(big, all.picked).split('\n').length === 50);
    ok('preview text capped even if handed more', C.previewText(big, new Set(many.map((r) => r.URL))).split('\n').length === 50);
    ok('allReleases flattens in order', C.allReleases(groups).map((r) => r.ID).join() === 'a1,a2,s1');
    const txt = C.previewText(groups, new Set(['https://x/a2', 'https://x/a1', 'http://bad']));
    ok('preview text: picked https links in page order, one per line', txt === 'https://x/a1\nhttps://x/a2', txt);
    ok('nothing picked -> empty text', C.previewText(groups, new Set()) === '');
    ok('count of selectable releases ignores non-https', C.selectable(groups) === 2);
  }

  console.log(fail ? `catalog: ${fail} of ${n} FAILED` : `catalog: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
