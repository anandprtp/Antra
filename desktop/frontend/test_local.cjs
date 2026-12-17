/* Downloaded Music logic (src/lib/local.ts, C7 Task 10, C7-R10): albums/playlists switch, the open release in the route,
   asset URLs from opaque ids only, the in-view player's play/pause/prev/next/seek/volume machine on a fake <audio>, the
   synced lyric line that follows currentTime and the plain-lyrics fallback in the view.
   Run: node test_local.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.LOCAL_SRC || path.join(__dirname, 'src/lib/local.ts');
const out = esbuild.buildSync({ entryPoints: [SRC], bundle: true, format: 'cjs', platform: 'node', write: false, absWorkingDir: __dirname, logLevel: 'silent' });
const store = {};
const localStorage = { getItem: (k) => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = String(v); }, removeItem: (k) => { delete store[k]; } };
const g = { module: { exports: {} }, console, Math, Object, Array, Set, Map, Promise, JSON, Number, String, Date, Intl, RegExp, Error, localStorage, encodeURIComponent };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const L = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const R = (id, kind, added, x = {}) => ({ id, kind, title: 'T ' + id, artist: 'A', year: '2020', art_id: 'art' + id, tracks: 3, added_at: added, ...x });
const T = (i, x = {}) => ({ id: 't' + i, title: 'Song ' + i, artist: 'A', album: 'Al', track: i + 1, disc: 1, duration_s: 200, audio_id: 'au' + i, has_lyrics: false, has_synced: false, ...x });
function fakeAudio() {
  const a = { src: '', currentTime: 0, duration: NaN, volume: 1, paused: true, plays: 0, failPlay: false,
    play() { this.plays++; if (this.failPlay) return Promise.reject(new Error('NotAllowed')); this.paused = false; return Promise.resolve(); },
    pause() { this.paused = true; } };
  return a;
}
const tick = () => new Promise((r) => setTimeout(r, 0));
const S = (p) => { let v; p.subscribe((x) => (v = x))(); return v; };

(async () => {
  // albums / playlists switch
  const rs = [R('a', 'album', 10), R('b', 'playlist', 30), R('c', 'album', 20), R('d', 'album', 20, { title: 'A first' })];
  ok('albums newest first, ties by title', L.byKind(rs, 'albums').map((r) => r.id).join() === 'd,c,a', L.byKind(rs, 'albums').map((r) => r.id));
  ok('playlists', L.byKind(rs, 'playlists').map((r) => r.id).join() === 'b');
  ok('byKind does not reorder its input', rs.map((r) => r.id).join() === 'a,b,c,d');
  ok('tab from route', L.tabOf('') === 'albums' && L.tabOf('playlists') === 'playlists' && L.tabOf('r:x') === 'albums' && L.tabOf() === 'albums');
  ok('open release from route', L.openOf('r:abc') === 'abc' && L.openOf('playlists') === '' && L.openOf('') === '');

  // search folds case and accents, every word must match
  const sr = [R('1', 'album', 1, { title: 'Café Tacvba', artist: 'X' }), R('2', 'album', 1, { title: 'Nevermind', artist: 'Nirvana', year: '1991' })];
  ok('search accent/case', L.search(sr, 'cafe').map((r) => r.id).join() === '1');
  ok('search words across fields', L.search(sr, 'nirvana 1991').map((r) => r.id).join() === '2' && L.search(sr, 'nirvana 2000').length === 0);
  ok('empty search keeps all', L.search(sr, '  ').length === 2);

  // asset URLs only from ids, escaped
  ok('art url', L.artURL('abc') === '/local/i/abc' && L.artURL('') === '');
  ok('audio url escaped', L.audioURL('a/../b') === '/local/a/a%2F..%2Fb');

  ok('clock', L.clock(187) === '3:07' && L.clock(3723) === '1:02:03' && L.clock(0) === '0:00' && L.clock(NaN) === '' && L.clock(-1) === '');
  ok('total seconds', L.totalSeconds([T(0), T(1, { duration_s: 0 }), T(2, { duration_s: 100 })]) === 300);
  ok('multi disc', !L.multiDisc([T(0), T(1)]) && L.multiDisc([T(0), T(1, { disc: 2 })]));

  // synced line follows the time
  const lines = [{ ms: 1000, text: 'one' }, { ms: 5000, text: 'two' }, { ms: 9000, text: 'three' }];
  ok('before the first line', L.lyricIndex(lines, 500) === -1);
  ok('on a line', L.lyricIndex(lines, 1000) === 0 && L.lyricIndex(lines, 4999) === 0 && L.lyricIndex(lines, 5000) === 1);
  ok('after the last', L.lyricIndex(lines, 99999) === 2);
  ok('no lines', L.lyricIndex([], 1000) === -1);

  // the player
  const a = fakeAudio();
  store['antra.free.local_volume'] = '0.4';
  const p = L.createPlayer(a);
  ok('volume restored', a.volume === 0.4 && S(p).volume === 0.4);
  const list = [T(0), T(1), T(2)];
  p.playList(list, 1); await tick();
  let s = S(p);
  ok('plays the chosen track by its audio id', a.src === '/local/a/au1' && s.i === 1 && s.playing && !a.paused && L.current(s).id === 't1', { src: a.src, s });
  p.toggle();
  ok('toggle pauses', a.paused && !S(p).playing);
  p.toggle(); await tick();
  ok('toggle plays', !a.paused && S(p).playing);
  p.next(); await tick();
  ok('next', a.src === '/local/a/au2' && S(p).i === 2 && a.currentTime === 0);
  p.next();
  ok('next at the end stops', a.paused && !S(p).playing && S(p).i === 2);
  a.currentTime = 10; p.prev();
  ok('prev after 3 s restarts the song', a.currentTime === 0 && S(p).i === 2);
  a.currentTime = 1; p.prev(); await tick();
  ok('prev within 3 s goes back', S(p).i === 1 && a.src === '/local/a/au1');
  p.playList(list, 0); a.currentTime = 1; p.prev();
  ok('prev on the first song restarts', S(p).i === 0 && a.currentTime === 0);
  a.duration = 200; p.onTime(); p.seek(90);
  ok('seek', a.currentTime === 90 && S(p).time === 90);
  p.seek(9999); ok('seek clamped to the length', a.currentTime === 200);
  p.seek(-5); ok('seek clamped at zero', a.currentTime === 0);
  a.currentTime = 42; p.onTime();
  ok('time follows the element', S(p).time === 42 && S(p).duration === 200);
  p.setVolume(1.7); ok('volume clamped and kept', a.volume === 1 && store['antra.free.local_volume'] === '1');
  p.setVolume(0.25); ok('volume set', a.volume === 0.25 && S(p).volume === 0.25);
  p.onEnded(); await tick();
  ok('ended goes to the next song', S(p).i === 1);
  p.onError(); ok('error stops and flags', !S(p).playing && S(p).error);
  p.next(); await tick(); ok('next clears the error', !S(p).error);
  const b = fakeAudio(); b.failPlay = true;
  const q = L.createPlayer(b);
  q.playList(list, 0); await tick();
  ok('a refused play() is not left as playing', !S(q).playing);
  const c = fakeAudio(); const r = L.createPlayer(c);
  r.toggle(); r.prev(); r.playList([], 0);
  ok('controls do nothing with nothing loaded', c.plays === 0 && S(r).i === -1);
  // mute: 0 is never kept as the start volume; unmute restores the last non-zero volume, also after the slider hit 0
  p.setVolume(0.6); p.toggleMute();
  ok('mute silences', a.volume === 0 && S(p).volume === 0);
  ok('mute does not save 0', store['antra.free.local_volume'] === '0.6', store);
  p.toggleMute(); ok('unmute restores the last volume', a.volume === 0.6 && S(p).volume === 0.6);
  p.setVolume(0.3); p.setVolume(0);
  ok('slider to 0 does not save 0', store['antra.free.local_volume'] === '0.3');
  p.toggleMute(); ok('unmute after the slider hit 0', a.volume === 0.3);
  store['antra.free.local_volume'] = '0';
  ok('a stored 0 starts at full', S(L.createPlayer(fakeAudio())).volume === 1);
  store['antra.free.local_volume'] = 'banana';
  ok('bad stored volume -> full', L.createPlayer(fakeAudio()).subscribe ? S(L.createPlayer(fakeAudio())).volume === 1 : false);

  // the view: plain lyrics fallback, the player's audio element, the synced line follows lyricIndex, no {@html}
  const vdir = process.env.LOCAL_VIEW_DIR || path.join(__dirname, 'src');
  const read = (rel) => fs.readFileSync(path.join(vdir, rel), 'utf8');
  const lyr = read('components/local/Lyrics.svelte');
  ok('lyrics: synced uses lyricIndex', /lyricIndex\(/.test(lyr));
  ok('lyrics: plain fallback', /\.plain/.test(lyr) && /\{:else if [^}]*plain/.test(lyr));
  ok('lyrics: current line is marked for assistive tech', /aria-current/.test(lyr));
  const bar = read('components/local/PlayerBar.svelte');
  ok('player bar: play/prev/next/seek wired', ['toggle', 'prev', 'next', 'seek'].every((m) => bar.includes('player.' + m + '(')), bar.length);
  ok('player bar: volume slider wired', /class="vol"[^>]*oninput=\{\(e\) => player\.setVolume\(/.test(bar));
  const row = read('components/local/TrackRow.svelte');
  ok('track row: an unknown length (0) shows nothing, not 0:00 (Task 13)', /\{tr\.duration_s > 0 \? clock\(tr\.duration_s\) : ''\}/.test(row));
  ok('track row: Analyze opens the analyzer by the audio id (Task 13)', /onanalyze=\{onanalyze \? \(\) => onanalyze\(tr\.audio_id\)/.test(read('components/local/Detail.svelte')) && /analyzeLocalFile\(id\)/.test(read('views/Local/Local.svelte')));
  const view = read('views/Local/Local.svelte');
  ok('view: one <audio> forwards its events', /<audio[^>]*ontimeupdate=/.test(view) && /onended=/.test(view));
  ok('view: albums/playlists switch is plain pressed buttons', /aria-pressed=\{tab === 'albums'\}/.test(view) && /aria-pressed=\{tab === 'playlists'\}/.test(view) && !/role="tab"/.test(view));
  ok('view: a release opens through LocalRelease into Detail', /await LocalRelease\(id\)/.test(view) && /<Detail[^>]*tracks=\{rel\.tracks\}/.test(view));
  ok('view: search is debounced', /setTimeout\(\(\) => \(q = /.test(view));
  ok('view: lyrics reserve their own column at wide widths', /@container \(min-width: 1100px\)/.test(view) && /\.lyr-open/.test(view));
  ok('player bar mute goes through toggleMute', bar.includes('player.toggleMute()'));
  ok('tile play button sits on the cover, not at a fixed offset', !/bottom: 74px/.test(read('components/local/Tile.svelte')));

  // render the release page: its tracks are on screen
  const { compile } = await import('svelte/compiler');
  const plug = { name: 'svelte', setup(b) {
    b.onResolve({ filter: /\?worker$/ }, (x) => ({ path: x.path, namespace: 'stub' }));
    b.onLoad({ filter: /.*/, namespace: 'stub' }, () => ({ contents: 'export default class W {}', loader: 'js' }));
    b.onLoad({ filter: /\.svelte$/ }, (x) => ({ contents: compile(fs.readFileSync(x.path, 'utf8'), { filename: x.path, generate: 'server' }).js.code, loader: 'js' }));
  } };
  const files = Object.fromEntries(fs.readdirSync(path.join(__dirname, 'src/locales/en')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(__dirname, 'src/locales/en', f), 'utf8'))]));
  const rb = await esbuild.build({ stdin: { contents: "export { render } from 'svelte/server'; export { default as Detail } from './src/components/local/Detail.svelte';", resolveDir: __dirname, loader: 'js' },
    bundle: true, format: 'cjs', platform: 'node', write: false, plugins: [plug], define: { 'import.meta.glob': '__glob' }, logLevel: 'silent' });
  const rm = { exports: {} };
  new Function('module', 'exports', 'require', '__glob', rb.outputFiles[0].text)(rm, rm.exports, require, () => files);
  const rel = { id: 'x', kind: 'album', title: 'Al', artist: 'A', year: '2020', art_id: '', tracks: 2, added_at: 0 };
  const html = (status, tracks) => rm.exports.render(rm.exports.Detail, { props: { r: rel, tracks, status, onplay() {}, onshuffle() {}, onfolder() {}, onback() {}, onretry() {} } }).body;
  const h = html('ok', [T(0, { title: 'Song <One>' }), T(1, { title: 'Second', disc: 2 })]);
  ok('release page lists its tracks', h.includes('Song &lt;One>') && h.includes('Second') && h.includes('Disc 2'), h.match(/Song[^<]*.{0,20}/)?.[0]);
  ok('release page loading shows no tracks', !html('loading', []).includes('Song'));
  ok('release page error offers retry', html('error', []).includes('Retry'));
  for (const f of ['views/Local/Local.svelte', 'components/local/Lyrics.svelte', 'components/local/PlayerBar.svelte', 'components/local/Tile.svelte', 'components/local/Detail.svelte'])
    ok(`no {@html} in ${f}`, !/\{@html/.test(read(f)));

  console.log(fail ? `local: ${fail} of ${n} FAILED` : `local: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
