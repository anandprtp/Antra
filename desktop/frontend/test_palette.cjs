/* Command palette logic (src/lib/palette.ts, C6-R4): link text previews, fuzzy ranking, every catalog row is a jump
   command, theme/font/sound commands, the keyboard model, Esc closes (Palette.svelte wiring read from source).
   Run: node test_palette.cjs (from frontend). ANTRA_SRC overrides src/ (used by test_palette_negctl.cjs). */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.ANTRA_SRC || path.join(__dirname, 'src');
const bundle = (f) => { const m = { exports: {} }; vm.runInNewContext(esbuild.buildSync({ entryPoints: [path.join(SRC, f)], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text,
  { module: m, exports: m.exports, console, localStorage: undefined, Number, Math, Object, String, URL, Array }); return m.exports; };
const P = bundle('lib/palette.ts');
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };

const words = JSON.parse(fs.readFileSync(path.join(SRC, 'locales/en/palette.json'), 'utf8'));
const flat = {}; (function f(o, p) { for (const [k, v] of Object.entries(o)) typeof v === 'string' ? (flat[p + k] = v) : f(v, p + k + '.'); })(words, 'palette.');
const L = (k, v) => (flat[k] ?? k).replace(/\{(\w+)\}/g, (m, x) => (v && x in v ? v[x] : m));
const calls = [];
const A = { go: (...a) => calls.push(['go', ...a]), setTheme: (i) => calls.push(['theme', i]), setFont: (i) => calls.push(['font', i]), setMotion: (i) => calls.push(['motion', i]),
  setArtwork: (v) => calls.push(['art', v]), setSound: (i) => calls.push(['sound', i]), setVolume: (v) => calls.push(['vol', v]), setFormat: (i) => calls.push(['format', i]),
  signOut: () => calls.push(['signout']), event: (c) => calls.push(['event', c]), jump: (r) => calls.push(['jump', r.key]) };
const ROWS = [
  { key: 'format', area: 'downloads', label: 'Format', kind: 'select' }, { key: 'prefer_explicit', area: 'downloads', label: 'Prefer explicit versions', kind: 'switch' },
  { key: 'library', area: 'library', label: 'Music folder', kind: 'path' }, { key: 'naming', area: 'naming', label: 'File naming template', kind: 'template' },
];
const FORMATS = [['flac', 'FLAC (best available)'], ['mp3', 'MP3']];
const cmds = P.buildCommands(A, L, ROWS, FORMATS);
const run = (key) => { calls.length = 0; cmds.find((c) => c.key === key).run(); return calls[0]; };
const preview = []; const opts = (text) => P.optionsFor(cmds, text, (l) => preview.push(l), L);

// links
for (const u of ['https://open.spotify.com/album/1ATL5GLyefJaxhQzSPVrLX', 'https://www.deezer.com/en/album/53105092', 'https://music.apple.com/us/album/x/1', 'spotify:track:1ATL5GLyefJaxhQzSPVrLX', 'https://music.amazon.co.uk/albums/B00122DF16']) {
  const o = opts(u); ok('link previews: ' + u, o.length === 1 && o[0].key === 'link' && o[0].title === 'Preview this link');
  preview.length = 0; o[0].run(); ok('running it hands over exactly the link', preview.length === 1 && preview[0] === u);
}
ok('trimmed link still previews', opts('  https://deezer.com/album/1  ')[0]?.key === 'link');
for (const u of ['http://open.spotify.com/album/x', 'https://evil.example/album/1', 'https://user:pw@open.spotify.com/album/x', 'open.spotify.com album', 'javascript:alert(1)', 'file:///c:/x', 'https://open.spotify.com.evil.example/a'])
  ok('not a link: ' + u, P.asLink(u) === null);
ok('plain words are searched, not previewed', !opts('theme').some((c) => c.key === 'link'));

// fuzzy ranking
ok('empty query lists commands in order', opts('')[0].key === 'go:download' && opts('').length === 12);
ok('substring beats scattered letters', P.fuzzy('font', 'Font: Geist') > P.fuzzy('font', 'Download as FLAC with no tags'));
ok('word start beats mid-word', P.fuzzy('set', 'Go to Settings') > P.fuzzy('set', 'Reset everything'));
ok('no match is -1', P.fuzzy('zzq', 'Go to Settings') === -1);
ok('letters in order match', P.fuzzy('gset', 'Go to Settings') >= 0 && P.fuzzy('sgo', 'Go to Settings') === -1);
ok('case is ignored', P.fuzzy('FONT', 'font: geist') >= 0);
ok('theme dark ranks first for "theme dark"', opts('theme dark')[0].key === 'theme:dark', opts('theme dark').map((c) => c.key));
ok('"mp3" finds the MP3 format first', opts('mp3')[0].key === 'format:mp3', opts('mp3').map((c) => c.key));
ok('a typo-free word finds nothing else when unmatched', opts('qqqzzz').length === 0);
ok('at most 12 results', opts('o').length <= 12);

// every catalog row is a jump command
for (const r of ROWS) { const c = cmds.find((x) => x.key === 'set:' + r.key); ok('jump command for ' + r.key, c && c.title === r.label && c.sub === r.area); ok('jump runs with its row', run('set:' + r.key)[0] === 'jump' && run('set:' + r.key)[1] === r.key); }
ok('typing a row label finds its jump', opts('explicit')[0].key === 'set:prefer_explicit');
ok('an empty catalog adds no jump commands', P.buildCommands(A, L, [], FORMATS).filter((c) => c.key.startsWith('set:')).length === 0);

// theme, font, sound, motion, format, app
ok('theme commands', ['dark', 'light', 'system'].every((i) => run('theme:' + i)[1] === i));
ok('artwork on/off', run('art:on')[1] === true && run('art:off')[1] === false);
ok('font commands cover both fonts', run('font:geist')[1] === 'geist' && run('font:system')[1] === 'system');
ok('motion tiers', ['auto', 'full', 'calm', 'still'].every((i) => run('motion:' + i)[1] === i));
ok('sound choices include off', ['off', 'crystal', 'pluck', 'blip'].every((i) => run('sound:' + i)[1] === i));
ok('sound volumes', [25, 50, 75, 100].every((v) => run('vol:' + v)[1] === v));
ok('format commands use the offered formats', run('format:mp3')[1] === 'mp3' && cmds.find((c) => c.key === 'format:flac').title === 'Download as FLAC (best available)');
ok('open log and export are events', run('log')[1] === 'open-log' && run('export')[1] === 'export');
ok('sign out is offered signed in only', cmds.some((c) => c.key === 'signout') && !P.buildCommands(A, L, ROWS, FORMATS, false).some((c) => c.key === 'signout'));
ok('navigation', run('go:settings')[1] === 'settings' && run('go:download')[1] === 'download' && run('go:start')[1] === 'start');
ok('every command has words', cmds.every((c) => c.title && !/^palette\./.test(c.title) && !/^palette\./.test(c.group)));
ok('keys are unique', new Set(cmds.map((c) => c.key)).size === cmds.length);

// keyboard model
const K = (key, x = {}) => P.paletteKey({ key, ...x });
ok('arrows', K('ArrowDown') === 'down' && K('ArrowUp') === 'up' && K('ArrowDown', { ctrlKey: true }) === 'last' && K('ArrowUp', { metaKey: true }) === 'first');
ok('enter runs, shift-enter does not', K('Enter') === 'run' && K('Enter', { shiftKey: true }) === null);
ok('escape closes', K('Escape') === 'close');
ok('IME composition and alt are the user\'s', K('Enter', { isComposing: true }) === null && K('ArrowDown', { altKey: true }) === null);
ok('other keys pass', K('a') === null);
ok('move wraps down', P.move(2, 'down', 3) === 0 && P.move(-1, 'down', 3) === 0);
ok('move wraps up', P.move(0, 'up', 3) === 2 && P.move(-1, 'up', 3) === 2);
ok('first/last', P.move(1, 'first', 5) === 0 && P.move(1, 'last', 5) === 4);
ok('empty list selects nothing', P.move(2, 'down', 0) === -1 && P.target(2, 0) === -1);
ok('selection is clamped when the list shrinks', P.move(4, null, 2) === 1);
ok('Enter acts on the selection else the first', P.target(-1, 5) === 0 && P.target(3, 5) === 3 && P.target(9, 5) === 0);

// the component: Esc closes, Enter runs and closes, the link hand-over stores exist
const comp = fs.readFileSync(path.join(SRC, 'components/palette/Palette.svelte'), 'utf8');
ok('Escape closes through done()', /k === 'close'\) \{ done\(\)/.test(comp));
ok('a run closes the palette and gives focus back', /o\.run\(\); done\(\)/.test(comp) && /back\?\.focus/.test(comp));
ok('a link goes through pendingLink then the download route', /pendingLink\.set\(link\); go\('download'\)/.test(comp));
ok('a jump flashes the row then opens settings', /flashSetting\.set\(r\.key\); go\('settings', r\.area\)/.test(comp));
ok('the palette is read from the catalog, not a copy', /buildCommands\(acts, t, CATALOG, FORMATS\)/.test(comp));
ok('no {@html}', !/\{@html/.test(comp));
ok('sound prefs default and clamp', P.getSound() === 'crystal' && P.getSoundVol() === 70 && P.setSoundVol(500) === 100 && P.setSoundVol(-5) === 0 && P.setSound('nope') === 'crystal');

console.log(fail ? `palette: ${fail} of ${n} FAILED` : `palette: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
