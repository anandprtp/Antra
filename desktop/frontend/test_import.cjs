/* Import from the old Antra (C7 Task 12): lib/importer.ts and the prompt's wiring. Run: node test_import.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.ANTRA_SRC || path.join(__dirname, 'src'); // the negctl points this at a mutated copy
const code = esbuild.buildSync({ entryPoints: [path.join(SRC, 'lib/importer.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
const box = { module: { exports: {} }, console, Object, Array, Number, Math, String, JSON };
vm.runInNewContext(code, box);
const I = box.module.exports;
const R = (p) => { try { return fs.readFileSync(p.startsWith('src/') ? path.join(SRC, p.slice(4)) : path.join(__dirname, p), 'utf8'); } catch { return ''; } };
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const mem = () => { const kv = {}; return { kv, getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } }; };
const offer = (o) => ({ Available: true, HasSettings: true, HasHistory: false, HasTracked: false, HasAccounts: false, Already: false, ...o });

let s = mem();
ok('offered when available and not imported', I.shouldOffer(offer({}), s));
ok('not offered when nothing is there', !I.shouldOffer(offer({ Available: false }), s));
ok('not offered once imported', !I.shouldOffer(offer({ Already: true }), s));
ok('not offered with no answer', !I.shouldOffer(null, s));
I.markOffered(s);
ok('shown once: not offered again after showing', !I.shouldOffer(offer({}), s) && s.kv['antra.free.importoffered'] === '1');
const deny = { getItem() { throw new Error('x'); }, setItem() { throw new Error('x'); } };
let crashed = false; try { I.markOffered(deny); I.shouldOffer(offer({}), deny); } catch { crashed = true; }
ok('blocked storage never throws', !crashed);

const L = I.mapAppPrefs({ theme: 'ocean', mode: 'light', font: 'OpenDyslexic', notify_sound: 'pluck', notify_volume: 140 });
ok('mode light kept', L.theme === 'light');
ok('an old fixed theme maps to Artwork theme off', L.artwork === false);
ok('font mapped by name', L.font === 'opendyslexic');
ok('sound kept, volume clamped', L.sound === 'pluck' && L.soundvol === 100);
ok('old "artwork" theme maps to on', I.mapAppPrefs({ theme: 'artwork', mode: '' }).artwork === true);
ok('empty mode (old default) is system', I.mapAppPrefs({ mode: '' }).theme === 'system');
const U = I.mapAppPrefs({ theme: 'neon-dream', mode: 'sepia', font: 'Comic Sans', notify_sound: 'gong' });
ok('unknown names ignored', U.artwork === undefined && U.theme === undefined && U.font === undefined && U.sound === undefined, U);
s = mem();
const w = I.writeLook(L, s);
ok('written to antra.free.* keys', Object.keys(w).every((k) => k.startsWith('antra.free.')) && s.kv['antra.free.theme'] === 'light' && s.kv['antra.free.artworktheme'] === 'off'
  && s.kv['antra.free.font'] === 'opendyslexic' && s.kv['antra.free.sound'] === 'pluck' && s.kv['antra.free.soundvol'] === '100', s.kv);
ok('the keys match the modules that read them', /'antra\.free\.theme'/.test(R('src/lib/theme.ts')) && /'antra\.free\.font'/.test(R('src/lib/fonts.ts'))
  && /'antra\.free\.artworktheme'/.test(R('src/lib/artworkTheme.ts')) && /'antra\.free\.sound', VOLUME_KEY = 'antra\.free\.soundvol'/.test(R('src/lib/palette.ts')));
ok('nothing written for nothing', Object.keys(I.writeLook(I.mapAppPrefs(null), mem())).length === 0);

const p = R('src/components/import/ImportPrompt.svelte');
ok('prompt asks Go and decides with shouldOffer', /ImportAvailable\(/.test(p) && /shouldOffer\(/.test(p) && /markOffered\(/.test(p));
ok('"keep my current settings" passes false', /await ImportOld\(overwrite\)/.test(p) && /run\(false\)\}[^\n]*t\('import\.keep'\)/.test(p) && /run\(true\)\}[^\n]*t\('import\.all'\)/.test(p));
ok('the look is applied from the report', /mapAppPrefs\(/.test(p) && /writeLook\(/.test(p));
ok('a failed import shows fixed copy, never Go\'s text', /t\('import\.failed_body'\)/.test(p) && !/\{report\.Err\}/.test(p));
// Go may have written part of the import before a later step failed, so the copy never claims nothing changed
ok('failure copy is honest about partial writes', !/nothing was changed in/i.test(JSON.parse(R('src/locales/en/import.json') || '{}').failed_body ?? 'nothing was changed in'));
// the import from Settings > About: the check runs once per opening (no loop on a failure), and Settings re-reads settings.json after
ok('asks Go when opened on request', I.needsCheck({ open: true, auto: false, checked: false, checking: false }));
ok('a failed check is not retried by itself', !I.needsCheck({ open: true, auto: false, checked: true, checking: false }));
ok('never while asking, closed, or in auto mode', !I.needsCheck({ open: true, auto: false, checked: false, checking: true }) && !I.needsCheck({ open: false, auto: false, checked: false, checking: false }) && !I.needsCheck({ open: true, auto: true, checked: false, checking: false }));
ok('the prompt gates its effect with needsCheck and marks checked', /\$effect\(\(\) => \{ if \(needsCheck\(\{ open, auto, checked, checking \}\)\) void check\(\); \}\);/.test(p) && /checking = true; checked = true;/.test(p));
ok('a read failure has its own fixed copy and a Try again button', /\{:else if readFailed\}/.test(p) && /t\('import\.read_failed'\)/.test(p) && /onclick=\{check\}>\{t\('import\.try_again'\)\}/.test(p));
ok('closing forgets the offer (an import changes it)', /function closed\(\) \{ report = null; offer = null; checked = false; readFailed = false; \}/.test(p));
const ab = R('src/views/Settings/About.svelte'), st = R('src/views/Settings/Settings.svelte');
ok('About hands the import result to Settings', /<ImportPrompt bind:open=\{importOpen\} ondone=\{onimported\} \/>/.test(ab));
ok('Settings re-reads settings.json after an import', /<About onimported=\{reload\}[^>]*\/>/.test(st) && /function reload\(\) \{ dirty\.clear\(\); void load\(\); \}/.test(st));
ok('the prompt calls ondone after a successful import', /if \(!r\.Err\) ondone\(\);/.test(p));
ok('About offers the import', /ImportPrompt/.test(R('src/views/Settings/About.svelte')));

console.log(fail ? `import: ${fail} of ${n} FAILED` : `import: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
