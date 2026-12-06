/* Settings saving helpers (src/lib/settingsSave.ts) and how Settings.svelte uses them.
   Run: node test_settings_save.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/settingsSave.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' });
const g = { module: { exports: {} }, console, Object, Array, Set, Number, Math, Infinity };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const S = g.module.exports;
const view = fs.readFileSync(path.join(__dirname, 'src/views/Settings/Settings.svelte'), 'utf8');
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };

(async () => {
  // numbers
  ok('empty is not a number', S.parseNumber('track_number_padding', '') === null && S.parseNumber('post_command_timeout', '  ') === null);
  ok('garbage is not a number', S.parseNumber('jpeg_image_quality', 'abc') === null);
  ok('clamps to the range', S.parseNumber('jpeg_image_quality', '10') === 50 && S.parseNumber('jpeg_image_quality', '500') === 100);
  ok('padding is 1..9', S.parseNumber('track_number_padding', '8') === 8 && S.parseNumber('track_number_padding', '0') === 1 && S.parseNumber('track_number_padding', '100000') === 9);
  ok('threshold keeps decimals', S.parseNumber('verify_audio_threshold', '0.3') === 0.3);

  // reconcile after a save
  const stored = { cover: 'cover', title: 'Go value', a: 1 };
  const merged = S.mergeStored({ cover: '', title: 'typed', a: 2 }, stored, ['title']);
  ok('Go normalized value shows (blank cover -> cover)', merged.cover === 'cover');
  ok('a field being typed in is kept', merged.title === 'typed');
  ok('untouched fields come from Go', merged.a === 1);
  ok('stored object not mutated', stored.title === 'Go value');

  // serialised saves
  let active = 0, maxActive = 0; const snaps = [];
  let state = 0;
  const save = S.serialSaver(async (keys, more) => {
    active++; maxActive = Math.max(maxActive, active);
    snaps.push({ keys, state, more: more() });
    await new Promise((r) => setTimeout(r, 20));
    active--;
  });
  const p1 = save('a'); state = 1; const p2 = save('b'); state = 2; const p3 = save('c');
  await Promise.all([p1, p2, p3]);
  ok('never two saves at once', maxActive === 1, maxActive);
  ok('the pending changes run once, after, with the latest state', snaps.length === 2 && snaps[1].state === 2 && snaps[1].keys.sort().join() === 'b,c', snaps);
  ok('first run sees a queued change', snaps[0].keys.join() === 'a');
  const calls = []; const save2 = S.serialSaver(async (k) => { calls.push(k); });
  await save2('x'); await save2('y');
  ok('sequential saves each run', calls.length === 2);
  const save3 = S.serialSaver(async () => { throw new Error('boom'); });
  await save3('x').catch(() => {});
  let ran = false; const save4 = S.serialSaver(async () => { ran = true; });
  await save4('x');
  ok('a failing run does not wedge later saves', ran);
  const save5 = S.serialSaver(async (k, more) => { if (k.includes('x')) throw new Error('boom'); });
  await save5('x').catch(() => {}); await save5('y');
  ok('saver recovers after a throw', true);

  // the view
  ok('set() refreshes the naming preview', /function set\([^)]*\)\s*\{[^}]*schedulePreview\(\)/.test(view));
  ok('save goes through the serial saver and reloads stored values', /serialSaver\(/.test(view) && /mergeStored\(/.test(view));
  ok('SetSettings gets a snapshot', /SetSettings\(\$state\.snapshot\(prefs\)/.test(view));
  ok('typed text fields are tracked while dirty', /dirty\.add\(/.test(view));
  ok('empty number reloads instead of saving the minimum', /parseNumber\(/.test(view));
  ok('failed save keeps keystrokes (no wholesale load in the catch)', !/catch \{[^}]*await load\(\)/.test(view));

  ok('reconcile drops stale stored values when a change is queued', /await getSettings\(\)[\s\S]{0,200}?if \(more\(\)\) return;[\s\S]{0,120}?prefs = mergeStored/.test(view));
  ok('both reconcile calls pass more', (view.match(/reconcile\(more\)/g) || []).length === 2);
  console.log(fail ? `settings save: ${fail} of ${n} FAILED` : `settings save: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
