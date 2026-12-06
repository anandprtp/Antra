/* Artwork theme (src/lib/artworkTheme.ts, C6-R5): the accent follows the cover of the running job; an achromatic cover
   gives the neutral light; no cover, an unreadable cover or the switch off gives the default light (inline light
   removed); a slow answer for an old cover never overwrites a newer one. Run: node test_artwork.cjs (from frontend).
   ANTRA_SRC overrides src/. */
const path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.ANTRA_SRC || path.join(__dirname, 'src');
const code = esbuild.buildSync({ entryPoints: [path.join(SRC, 'lib/artworkTheme.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent', external: ['./light'] }).outputFiles[0].text;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const tick = () => new Promise((r) => setTimeout(r, 0));
const NEUTRAL = { l: 0.9, c: 0, h: 250, h2: 250, achromatic: true, aurora: [], dominant: '#1a1a1a' };
const BLUE = { l: 0.8, c: 0.12, h: 250, h2: 280, achromatic: false, aurora: [], dominant: '#2255aa' };
const RED = { ...BLUE, h: 20, h2: 40 };

function boot({ saved = {}, lights = {} } = {}) {
  const kv = { ...saved }, log = { applied: [], cleared: 0, reads: [] }, timers = [];
  const box = { module: { exports: {} }, console, setInterval, clearInterval, localStorage: { getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } } };
  vm.runInNewContext(code, box);
  const A = box.module.exports;
  A._setDeps({
    light: (u) => { log.reads.push(u); const l = lights[u]; return typeof l === 'function' ? l() : Promise.resolve(l === undefined ? null : l); },
    apply: (l) => log.applied.push(l), clear: () => log.cleared++,
    every: (f) => { timers.push(f); return timers.length; }, stopEvery: () => {},
  });
  return { A, kv, log, fire: async () => { timers.forEach((f) => f()); await tick(); await tick(); } };
}

(async () => {
  { const b = boot({ lights: { 'u/blue': BLUE } }); let cover = 'u/blue';
    b.A.startArtworkTheme(() => cover); await tick(); await tick();
    ok('a colourful cover is applied', b.log.applied.length === 1 && b.log.applied[0].h === 250 && b.log.applied[0].c === 0.12);
    await b.fire(); ok('the same cover is not read again', b.log.reads.length === 1);
    cover = undefined; await b.fire(); ok('no cover: the default light is restored', b.log.cleared >= 1 && b.log.applied.length === 1); }
  { const b = boot({ lights: { 'u/grey': NEUTRAL } }); b.A.startArtworkTheme(() => 'u/grey'); await tick(); await tick();
    ok('an achromatic cover gives the neutral light', b.log.applied.length === 1 && b.log.applied[0].c === 0 && b.log.applied[0].achromatic === true); }
  { const b = boot(); b.A.startArtworkTheme(() => undefined); await tick();
    ok('no cover at the start: default light, nothing read', b.log.reads.length === 0 && b.log.applied.length === 0 && b.log.cleared >= 1); }
  { const b = boot({ lights: {} }); b.A.startArtworkTheme(() => 'u/broken'); await tick(); await tick();
    ok('an unreadable cover falls back to the default light', b.log.reads.length === 1 && b.log.applied.length === 0 && b.log.cleared >= 1); }
  { const b = boot({ saved: { 'antra.free.artworktheme': 'off' }, lights: { 'u/blue': BLUE } }); b.A.startArtworkTheme(() => 'u/blue'); await tick(); await tick();
    ok('off: the cover is never read and nothing is applied', b.log.reads.length === 0 && b.log.applied.length === 0);
    b.A.setArtworkTheme(true); await tick(); await tick();
    ok('switching on applies the current cover at once', b.log.applied.length === 1 && b.kv['antra.free.artworktheme'] === 'on');
    b.A.setArtworkTheme(false); await tick();
    ok('switching off restores the default light and is saved', b.log.cleared >= 2 && b.kv['antra.free.artworktheme'] === 'off'); }
  { let slow; const b = boot({ lights: { 'u/old': () => new Promise((r) => (slow = r)), 'u/new': RED } }); let cover = 'u/old';
    b.A.startArtworkTheme(() => cover); await tick(); cover = 'u/new'; await b.fire();
    slow(BLUE); await tick(); await tick();
    ok('a slow answer for an older cover never overwrites a newer one', b.log.applied.length === 1 && b.log.applied[0].h === 20, b.log.applied); }
  { const b = boot({ lights: { 'u/blue': BLUE } }); b.A.startArtworkTheme(() => 'u/blue'); await tick(); await tick(); b.A.stop();
    ok('stop restores the default light', b.log.cleared >= 1); }
  { const b = boot(); ok('on by default, saved under antra.free.artworktheme', b.A.ARTWORK_KEY === 'antra.free.artworktheme'); }
  console.log(fail ? `artwork: ${fail} of ${n} FAILED` : `artwork: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
