/* Album availability (src/lib/availability.ts): only Spotify/Deezer album links go to Go (anything else gets the plain
   message), every state carries a text label and an icon (never colour alone), filtering by text and state, the tally,
   and a request that is no longer the latest is dropped. Run: node test_availability.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/availability.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Intl, URL, setTimeout, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const V = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };

// links
for (const l of ['https://open.spotify.com/album/4aawyAB9vmqN3uQ7FjRGTy', 'https://open.spotify.com/intl-de/album/4aawyAB9vmqN3uQ7FjRGTy?si=x', 'https://www.deezer.com/album/302127', 'https://www.deezer.com/en/album/302127', 'deezer.com/album/302127'])
  ok(`supported ${l}`, V.supported(l));
for (const l of ['', 'https://open.spotify.com/track/4aawyAB9vmqN3uQ7FjRGTy', 'https://music.apple.com/us/album/x/1', 'https://evil.com/open.spotify.com/album/1', 'https://open.spotify.com.evil.com/album/abc', 'javascript:alert(1)//deezer.com/album/1'])
  ok(`unsupported ${l || 'empty'}`, !V.supported(l));
ok('unsupported message', V.UNSUPPORTED === 'Paste a Spotify or Deezer album link.');

// states: a label and an icon each, all distinct; unknown states fall back to "missing"
const st = ['ok', 'warn', 'muted', 'missing'].map((s) => V.stateInfo(s));
ok('every state has text', st.every((s) => s.label && s.label.length > 3), st);
ok('every state has an icon', st.every((s) => typeof s.icon === 'string' && s.icon.length > 0));
ok('labels distinct', new Set(st.map((s) => s.label)).size === 4);
ok('icons distinct (not colour alone)', new Set(st.map((s) => s.icon)).size === 4);
ok('tones', st.map((s) => s.tone).join() === 'positive,caution,negative,muted', st.map((s) => s.tone));
ok('unknown state -> missing', V.stateInfo('weird').label === V.stateInfo('missing').label && V.stateInfo('__proto__').label === V.stateInfo('missing').label);

// filter and tally
const C = [{ code: 'DE', name: 'Germany', state: 'ok' }, { code: 'FR', name: 'France', state: 'warn' }, { code: 'JP', name: 'Japan', state: 'muted' }, { code: 'XK', name: 'Kosovo', state: 'missing' }, { code: 'GB', name: 'United Kingdom', state: 'ok' }];
ok('filter by name, any case', V.filterCountries(C, 'germ', 'all').map((c) => c.code).join() === 'DE');
ok('filter by code', V.filterCountries(C, 'jp', 'all').map((c) => c.code).join() === 'JP');
ok('filter by state', V.filterCountries(C, '', 'ok').map((c) => c.code).join() === 'DE,GB');
ok('filter both', V.filterCountries(C, 'united', 'ok').map((c) => c.code).join() === 'GB' && V.filterCountries(C, 'united', 'muted').length === 0);
ok('blank filter keeps all', V.filterCountries(C, '  ', 'all').length === 5);
ok('sorted by name', V.filterCountries(C, '', 'all').map((c) => c.code).join() === 'FR,DE,JP,XK,GB');
const tl = V.tally(C);
ok('tally', tl.ok === 2 && tl.warn === 1 && tl.muted === 1 && tl.missing === 1 && tl.total === 5, tl);
ok('tally ignores odd states', V.tally([{ state: 'x' }]).missing === 1);

// runner: unsupported never calls Go, Go errors become the plain message, a stale answer is dropped
(async () => {
  let calls = 0, res = {};
  const api = { AlbumAvailability: (l) => { calls++; return res[l] ?? Promise.resolve({ a: null, err: 'boom' }); } };
  const r = V.createLookup(api);
  ok('unsupported link -> message, no call', (await r.check('https://example.com')).err === V.UNSUPPORTED && calls === 0);
  ok('blank -> message, no call', (await r.check('  ')).err === V.UNSUPPORTED && calls === 0);
  res['https://www.deezer.com/album/1'] = Promise.resolve({ a: { title: 'T', countries: C, notes: ['n'] }, err: '' });
  const a = await r.check(' https://www.deezer.com/album/1 ');
  ok('a result', a.a && a.a.title === 'T' && !a.err && calls === 1, a);
  ok('Go error text NOT shown, plain message instead', (await r.check('https://www.deezer.com/album/2')).err === V.FAILED);
  res['https://www.deezer.com/album/3'] = Promise.reject(new Error('x'));
  ok('thrown -> generic', (await r.check('https://www.deezer.com/album/3')).err === V.FAILED);
  let release;
  res['https://www.deezer.com/album/4'] = new Promise((ok2) => { release = ok2; });
  const slow = r.check('https://www.deezer.com/album/4');
  res['https://www.deezer.com/album/5'] = Promise.resolve({ a: { title: 'new', countries: [], notes: [] }, err: '' });
  const fast = await r.check('https://www.deezer.com/album/5');
  release({ a: { title: 'old', countries: [], notes: [] }, err: '' });
  ok('stale answer dropped', (await slow) === null && fast.a.title === 'new');
  console.log(fail ? `availability: ${fail} of ${n} FAILED` : `availability: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
