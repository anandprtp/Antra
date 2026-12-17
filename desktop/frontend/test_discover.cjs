/* Discover logic (src/lib/discover.ts, C7 Task 9): region stored as antra.free.discover.region, genres asked for Apple
   only, stale answers dropped, an error answer, cards -> openLink(url). Run: node test_discover.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/discover.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, Number, String, Date, Intl, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const D = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const flush = () => new Promise((r) => setImmediate(r));
const res = (id) => ({ TopAlbums: [{ Kind: 'album', ID: id, Title: 't', Artist: 'a', Album: '', Year: '', ArtURL: '', URL: 'https://x/' + id, DurationMs: 0 }], TopPlaylists: [], GenrePlaylists: [], CachedAt: '', Error: '' });

(async () => {
  // region persisted
  {
    const mem = {}; const st = { getItem: (k) => (k in mem ? mem[k] : null), setItem: (k, v) => { mem[k] = String(v); } };
    ok('key name', D.REGION_KEY === 'antra.free.discover.region');
    ok('default global', D.loadRegion(st) === 'global');
    D.saveRegion(st, 'jp');
    ok('stored', mem['antra.free.discover.region'] === 'jp' && D.loadRegion(st) === 'jp');
    mem['antra.free.discover.region'] = '<x>';
    ok('junk stored region falls back', D.loadRegion(st) === 'global');
    ok('throwing storage', D.loadRegion({ getItem() { throw new Error(); } }) === 'global');
    ok('source stored too', (D.saveSource(st, 'apple'), D.loadSource(st) === 'apple' && mem['antra.free.discover.source'] === 'apple'));
    mem['antra.free.discover.source'] = 'deezer';
    ok('unknown source falls back to spotify', D.loadSource(st) === 'spotify');
  }

  // genres only for Apple; stale answers dropped
  {
    const calls = [], states = [], pend = [];
    const api = {
      discover: (s, r, gid) => { calls.push(['d', s, r, gid]); return new Promise((ok) => pend.push({ k: s + r + gid, ok })); },
      genres: (s, r) => { calls.push(['g', s, r]); return Promise.resolve([{ ID: '14', Name: 'Pop' }]); },
    };
    const d = D.createDiscover(api, (st) => states.push(st));
    d.load('spotify', 'us', '');
    ok('spotify asks no genres', !calls.some((c) => c[0] === 'g'), calls);
    ok('loading first', states[0].status === 'loading' && states[0].genres.length === 0);
    pend.shift().ok(res('s1')); await flush();
    let last = states[states.length - 1];
    ok('spotify done', last.status === 'done' && last.result.TopAlbums[0].ID === 's1' && last.genres.length === 0, last);
    d.load('apple', 'gb', '');
    await flush();
    ok('apple asks genres for its region', calls.some((c) => c.join() === 'g,apple,gb'), calls);
    d.load('apple', 'gb', '14');
    const second = pend.pop(), first = pend.pop();
    second.ok(res('new')); await flush();
    first.ok(res('old')); await flush();
    last = states[states.length - 1];
    ok('stale answer dropped', last.result.TopAlbums[0].ID === 'new' && last.genres.length === 1, last);
    ok('genre passed on', calls.some((c) => c.join() === 'd,apple,gb,14'));
    const gs = calls.filter((c) => c[0] === 'g').length;
    d.load('apple', 'gb', ''); pend.pop().ok(res('x')); await flush();
    ok('genres not asked again for the same region', calls.filter((c) => c[0] === 'g').length === gs);
  }

  // errors
  {
    const states = []; let ans;
    const d = D.createDiscover({ discover: () => (ans instanceof Error ? Promise.reject(ans) : Promise.resolve(ans)), genres: () => Promise.reject(new Error('x')) }, (s) => states.push(s));
    ans = { ...res('a'), TopAlbums: [], Error: 'Could not load Discover right now.' };
    d.load('spotify', 'us', ''); await flush();
    ok('Error answer -> error state', states[states.length - 1].status === 'error' && states[states.length - 1].message.startsWith('Could not'));
    ans = new Error('dial tcp 1.2.3.4');
    d.load('apple', 'us', ''); await flush();
    const last = states[states.length - 1];
    ok('rejected -> plain error, genres failure tolerated', last.status === 'error' && !last.message.includes('dial'), last);
    ans = { ...res('p'), Error: 'Some of Discover could not be loaded. Try again later.' };
    d.load('spotify', 'us', ''); await flush();
    const part = states[states.length - 1];
    ok('a partial answer is shown with its message', part.status === 'done' && part.result.TopAlbums[0].ID === 'p' && part.message.startsWith('Some of'), part);
    ans = { TopAlbums: null, TopPlaylists: null, GenrePlaylists: null, CachedAt: '', Error: '' };
    d.load('spotify', 'us', ''); await flush();
    const none = states[states.length - 1];
    ok('null lists read as empty: an error with a plain message', D.isEmpty(null) && none.status === 'error' && none.message.length > 0, none);
    ok('isEmpty false with an album', !D.isEmpty(res('a')));
  }

  // cards
  {
    const opened = [];
    D.openCard({ URL: 'https://x/1' }, (u) => opened.push(u));
    D.openCard({ URL: 'ftp://x/1' }, (u) => opened.push(u));
    ok('card -> openLink(url), https only', opened.join() === 'https://x/1', opened);
  }

  console.log(fail ? `discover: ${fail} of ${n} FAILED` : `discover: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
