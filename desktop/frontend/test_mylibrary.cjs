/* My Library (C7 Task 12): lib/mylibrary.ts (connect flow, paste shape, sections, auto-sync toggle, settings helpers),
   components/podcast/episodes.ts, and source checks of the views. Run: node test_mylibrary.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.ANTRA_SRC || path.join(__dirname, 'src'); // the negctl points this at a mutated copy
const at = (p) => (p.startsWith('src/') ? path.join(SRC, p.slice(4)) : path.join(__dirname, p));
function load(entry) {
  const code = esbuild.buildSync({ entryPoints: [at(entry)], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
  const box = { module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, String, Number, Math, RegExp, Intl, Date };
  vm.runInNewContext(code, box);
  return box.module.exports;
}
const M = load('src/lib/mylibrary.ts');
const E = load('src/components/podcast/episodes.ts');
const R = (p) => { try { return fs.readFileSync(at(p), 'utf8'); } catch { return ''; } };
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const tick = () => new Promise((r) => setTimeout(r, 0));

(async () => {
  // sections
  ok('Spotify sections Liked/Playlists/Albums/Artists', JSON.stringify(M.SECTIONS.spotify) === '["liked","playlists","albums","artists"]');
  ok('Apple sections Songs/Playlists', JSON.stringify(M.SECTIONS.apple) === '["songs","playlists"]');
  ok('artist route id is service:id', M.artistRoute('spotify', 'abc') === 'spotify:abc');
  ok('collection links Go reads', M.LIKED_URL === 'https://open.spotify.com/collection/tracks' && M.APPLE_SONGS_URL === 'https://music.apple.com/library/songs');

  // paste shape
  ok('sp_dc trimmed and accepted', M.credShape('spotify', '  AQabc123\n').ok && M.credShape('spotify', ' AQabc\n').value === 'AQabc');
  ok('empty refused', M.credShape('spotify', '   ').reason === 'empty');
  ok('sp_dc must start AQ', M.credShape('spotify', 'xyz').reason === 'prefix');
  ok('apple has no prefix rule', M.credShape('apple', 'Ak1abc').ok);
  ok('inner space refused', M.credShape('apple', 'a b').reason === 'chars');
  ok('quote and semicolon refused', M.credShape('apple', 'a;b').reason === 'chars' && M.credShape('apple', 'a"b').reason === 'chars');
  ok('too long refused', M.credShape('apple', 'a'.repeat(8193)).reason === 'long' && M.credShape('apple', 'a'.repeat(8192)).ok);

  // browser login flow: start, poll every 1 s while open, stop on done, cancel tells Go
  const mk = (stages) => {
    const log = [], timers = new Map(); let id = 0, i = 0;
    const deps = {
      start: async (s) => { log.push('start:' + s); return { Service: s, Stage: 'launching', Browser: 'Edge', Message: '' }; },
      status: async () => { log.push('status'); return { Service: 'spotify', Stage: stages[Math.min(i++, stages.length - 1)], Browser: 'Edge', Message: '' }; },
      cancel: async () => { log.push('cancel'); },
      every: (f, ms) => { log.push('every:' + ms); timers.set(++id, f); return id; },
      stopEvery: (h) => { log.push('stop'); timers.delete(h); },
    };
    return { log, timers, deps };
  };
  let a = mk(['waiting', 'validating', 'done']); const seen = [];
  let f = M.loginFlow('spotify', a.deps, (s) => seen.push(s.Stage));
  await f.start();
  ok('start calls BrowserLoginStart with the service', a.log[0] === 'start:spotify');
  ok('polls every 1000 ms', a.log.includes('every:1000') && a.timers.size === 1);
  for (let k = 0; k < 3; k++) { for (const fn of [...a.timers.values()]) await fn(); await tick(); }
  ok('stages shown in order', seen.join() === 'launching,waiting,validating,done', seen);
  ok('polling stops at done', a.timers.size === 0 && !f.running());
  await f.cancel();
  ok('cancel after done does not call Go', !a.log.includes('cancel'));
  a = mk(['waiting']); f = M.loginFlow('apple', a.deps, () => {});
  await f.start(); await f.cancel();
  ok('cancel (button or dialog close) stops polling and calls BrowserLoginCancel', a.timers.size === 0 && a.log.includes('cancel') && a.log.includes('stop'));
  const before = a.log.filter((x) => x === 'status').length;
  ok('no poll after cancel', a.timers.size === 0 && a.log.filter((x) => x === 'status').length === before);
  // a terminal start never polls
  const t2 = mk([]); t2.deps.start = async () => ({ Service: 'spotify', Stage: 'failed', Browser: '', Message: 'none' });
  const st = await M.loginFlow('spotify', t2.deps, () => {}).start();
  ok('failed start does not poll', !t2.log.some((x) => x.startsWith('every')));
  ok('failed with no browser switches to paste', M.wantsPaste(st) && !M.wantsPaste({ Stage: 'failed', Browser: 'Edge' }) && !M.wantsPaste({ Stage: 'waiting', Browser: '' }));

  // `idle` after a start (no login running any more) ends the dialog as a failure, never a dead dialog, and is not "no browser"
  const idle = M.endState({ Service: 'spotify', Stage: 'idle', Browser: '', Message: '' });
  ok('idle after start reads as failed', idle.Stage === 'failed' && !M.wantsPaste(idle) && M.loginErrKey(idle) === 'login_failed');
  const ia = mk(['idle']); const seenI = []; const fi = M.loginFlow('spotify', ia.deps, (s) => seenI.push(s.Stage));
  await fi.start(); for (const fn of [...ia.timers.values()]) await fn(); await tick();
  ok('a poll answering idle stops polling and shows failed', seenI.at(-1) === 'failed' && ia.timers.size === 0 && !fi.running(), seenI);
  ok('other stages pass through', M.endState({ Stage: 'waiting' }).Stage === 'waiting');

  // fixed copy for Go's answers: users never see Go's or the service's own text
  ok('a refused value maps to refused', M.connErrKey({ Code: 'refused', Err: 'Could not check' }) === 'refused');
  ok('a failed check maps to connect_failed (by Go\'s code, not its words)', M.connErrKey({ Code: 'failed', Err: 'x' }) === 'connect_failed' && M.connErrKey({ Code: 'refused', Err: 'Could not save the token: x' }) === 'refused');
  ok('login: a failed check reads as connect_failed', M.loginErrKey({ Stage: 'failed', Browser: 'Edge', Conn: { Connected: false, Err: 'x', Code: 'failed' } }) === 'connect_failed');
  // the auto-sync toast: only a scheduled run that queued tracks, never the first (baseline) answer
  const run = (at, sch, pl) => ({ At: at, Scheduled: sch, Skipped: '', Playlists: pl });
  ok('syncAdded: baseline answer is silent', M.syncAdded(run('t1', true, [{ Name: 'a', New: 3, Err: '' }]), null) === 0);
  ok('syncAdded: a new scheduled run counts its new tracks', M.syncAdded(run('t2', true, [{ Name: 'a', New: 3, Err: '' }, { Name: 'b', New: 2, Err: 'x' }]), 't1') === 3);
  ok('syncAdded: the same run is not counted twice', M.syncAdded(run('t2', true, [{ Name: 'a', New: 3, Err: '' }]), 't2') === 0);
  ok('syncAdded: Sync now is not toasted', M.syncAdded(run('t3', false, [{ Name: 'a', New: 3, Err: '' }]), 't2') === 0);
  ok('shell polls AutoSyncStatus on the status cadence', M.SYNC_POLL_MS === 30_000 && /setInterval\(askSync, SYNC_POLL_MS\)/.test(R('src/App.svelte')) && /syncAdded\(r, seenAt\)/.test(R('src/App.svelte')) && /const r = await AutoSyncScheduled\(\)/.test(R('src/App.svelte')));
  ok('login: no browser', M.loginErrKey({ Stage: 'failed', Browser: '', Message: 'raw' }) === 'no_browser');
  ok('login: cancelled', M.loginErrKey({ Stage: 'cancelled', Browser: 'Edge' }) === 'login_cancelled');
  ok('login: refused by the service', M.loginErrKey({ Stage: 'failed', Browser: 'Edge', Conn: { Connected: false, Err: 'nope' } }) === 'refused');
  ok('login: timeout or other', M.loginErrKey({ Stage: 'failed', Browser: 'Edge', Message: 'Timed out' }) === 'login_failed');
  ok('skip codes', M.skipKey('sign_in') === 'skip_sign_in' && M.skipKey('weird') === 'skip_other');
  const L = JSON.parse(R('src/locales/en/mylibrary.json')), LS = JSON.parse(R('src/locales/en/settings.json')), LI = JSON.parse(R('src/locales/en/import.json'));
  for (const k of ['refused', 'connect_failed', 'no_browser', 'login_cancelled', 'login_failed', 'lib_failed_body']) ok(`mylibrary.${k} has copy`, typeof L[k] === 'string' && L[k].length > 5, k);
  for (const k of ['skip_sign_in', 'skip_other', 'sync_pl_failed']) ok(`settings.${k} has copy`, typeof LS[k] === 'string', k);
  ok('import.failed_body has copy', typeof LI.failed_body === 'string');
  const RAW = /\{(?![#:/@])[^}]*\.(Err|Message|err|Skipped)\s*\}|String\(e\)|why: (last|String|e\b)/; // a rendered {x.Err}, not an {#if x.Err}
  for (const f of ['src/views/MyLibrary/MyLibrary.svelte', 'src/components/mylibrary/ConnectDialog.svelte', 'src/components/mylibrary/PlaylistRows.svelte', 'src/views/Settings/SourcesSync.svelte', 'src/components/import/ImportPrompt.svelte'])
    { const mk = R(f).split('</script>').slice(1).join(''); ok(`${f}: no raw Go text shown`, mk && !RAW.test(mk) && !/String\(e\)/.test(R(f)), (RAW.exec(mk) || [])[0]); }
  ok('connect dialog picks copy through connErrKey/loginErrKey', /connErrKey\(c\)/.test(R('src/components/mylibrary/ConnectDialog.svelte')) && /loginErrKey\(/.test(R('src/components/mylibrary/ConnectDialog.svelte')));

  // episode picker wiring: Download hands over the picked rows, newest first
  const ep = R('src/components/podcast/EpisodePicker.svelte');
  ok('picker sorts newest first and starts with firstPick', /newestFirst\(release\.Tracks\)/.test(ep) && /firstPick\(release\.Tracks\)/.test(ep));
  ok('Download passes the picked row ids', /ondownload\(eps\.filter\(\(e\) => picked\.has\(e\.RowID\)\)\.map\(\(e\) => e\.RowID\)\)/.test(ep) && /disabled=\{!picked\.size/.test(ep));

  // auto-sync toggle
  const calls = []; const api = { track: async (u) => calls.push('track ' + u), setEnabled: async (u, on) => calls.push('set ' + u + ' ' + on) };
  const tracked = [{ URL: 'https://open.spotify.com/playlist/AbC?si=1', Name: 'x', Count: 1, LastSyncTS: 0, SyncEnabled: true }];
  await M.setSync('https://open.spotify.com/playlist/new', true, tracked, api);
  await M.setSync('https://open.spotify.com/playlist/new', false, tracked, api);
  await M.setSync('https://open.spotify.com/playlist/AbC/', false, tracked, api);
  ok('on for an untracked playlist calls TrackPlaylist', calls[0] === 'track https://open.spotify.com/playlist/new');
  ok('off for an untracked playlist does nothing', calls.length === 2);
  ok('a tracked playlist flips SetTrackedEnabled with its stored link', calls[1] === 'set https://open.spotify.com/playlist/AbC?si=1 false');
  ok('playlist ids compare case-sensitively (Spotify base62)', !M.trackedFor('https://open.spotify.com/playlist/abc', tracked) && !!M.trackedFor('https://open.spotify.com/playlist/AbC#x', tracked));
  ok('generated playlists get no auto-sync switch', !M.canSync({ Algorithmic: true }, undefined) && M.canSync({ Algorithmic: false }, undefined));
  ok('an already-synced generated playlist can still be switched off', M.canSync({ Algorithmic: true }, { SyncEnabled: true }));
  const pr = R('src/components/mylibrary/PlaylistRows.svelte');
  ok('rows offer the switch only through canSync, and wait for the tracked list', /\{#if canSync\(p, tr\)\}/.test(pr) && /disabled=\{!syncReady\}/.test(pr));
  ok('narrow rows keep the Preview button (icon), only the word is hidden', !/display:\s*none/.test(pr) && /class="lbl"/.test(pr));
  const mlv = R('src/views/MyLibrary/MyLibrary.svelte');
  ok('a failed tracked-list load is said in fixed copy and keeps the switches off', /catch \{ trackedOk = false; toast\(t\('mylibrary\.tracked_failed'\)/.test(mlv) && /syncReady=\{trackedOk\}/.test(mlv) && /disabled=\{!trackedOk\}/.test(mlv));

  // settings helpers
  const ALL = ['deezer', 'tidal', 'amazon'];
  ok('switching a source off adds it to the skip list', JSON.stringify(M.toggleSource(ALL, [], 'tidal', false)) === '["tidal"]');
  ok('switching it on removes it', JSON.stringify(M.toggleSource(ALL, ['tidal', 'amazon'], 'tidal', true)) === '["amazon"]');
  ok('the last source cannot go off', JSON.stringify(M.toggleSource(ALL, ['tidal', 'amazon'], 'deezer', false)) === '["tidal","amazon"]');
  const goSrc = [...R('../app_download.go').match(/var ladderSources = \[\]string\{([^}]*)\}/)[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
  ok('every Go ladder source has a label, none extra', goSrc.length === 9 && Object.keys(M.SOURCE_LABELS).sort().join() === goSrc.slice().sort().join(), goSrc);
  ok('the catalog lists exactly the Go ladder sources', /key: 'disabled_sources'[^\n]*values: \[([^\]]*)\]/.exec(R('src/lib/settingsCatalog.ts'))[1].replace(/['\s]/g, '') === goSrc.join(','));
  const ss = R('src/views/Settings/SourcesSync.svelte') + R('src/components/settings/SourceOrder.svelte'), sv = R('src/views/Settings/Settings.svelte');
  ok('Sources & sync renders its own controls (no generic text field)', /cur\.id === 'sources' && prefs\}<SourcesSync/.test(sv) && /type="time"/.test(ss) && /aria-pressed=\{hasDay\(/.test(ss) && /toggleSource\(/.test(ss) && /storefronts\(/.test(ss) && !/<Field/.test(ss));
  ok('Sources & sync: tracked list, Sync now, last result', /TrackedPlaylists\(/.test(ss) && /RunAutoSync\(/.test(ss) && /AutoSyncStatus\(/.test(ss) && /UntrackPlaylist\(/.test(ss));
  for (const k of ['source_mode', 'source_order', 'disabled_sources', 'auto_sync_enabled', 'auto_sync_hour', 'auto_sync_minute', 'auto_sync_days', 'apple_storefront']) ok(`palette jump target for ${k}`, ss.includes(`data-key="${k}"`));
  ok('day names from Intl, Monday first', M.DAYS.join() === 'Mon,Tue,Wed,Thu,Fri,Sat,Sun' && M.DAY_NAMES[6] === 'Sunday', M.DAYS);
  ok('country names from Intl.DisplayNames', M.countryName('gb') === 'United Kingdom' && M.storefronts('us').find(([k]) => k === 'jp')[1] === 'Japan');
  ok('no hard-coded country names left', !/'United Kingdom'|'Japan'/.test(R('src/lib/mylibrary.ts')));
  ok('days: Monday is bit 0, Sunday bit 6', M.hasDay(1, 0) && M.hasDay(64, 6) && !M.hasDay(64, 0));
  ok('toggling a day flips its bit', M.toggleDay(127, 6) === 63 && M.toggleDay(63, 6) === 127);
  ok('the last day stays on', M.toggleDay(4, 2) === 4);
  ok('time round trip', M.timeValue(3, 5) === '03:05' && JSON.stringify(M.parseTime('23:59')) === '{"h":23,"m":59}' && M.parseTime('24:00') === null && M.parseTime('') === null);
  ok('a stored storefront not listed is still offered', M.storefronts('lu').some(([k, l]) => k === 'lu' && l === 'Luxembourg') && !M.storefronts('us').some(([k]) => k === 'lu'));
  const byName = (l) => l.every(([, n], i) => i === 0 || l[i - 1][1].localeCompare(n, 'en') <= 0);
  ok('storefronts sorted by country name, an unlisted stored one included', byName(M.storefronts('us')) && byName(M.storefronts('lu')) && M.storefronts('us')[0][1] === 'Argentina', M.storefronts('lu').map(([, n]) => n));

  // episodes
  const eps = [{ RowID: 'a', Title: 'Old', Date: '2024-01-02' }, { RowID: 'b', Title: 'Café talk', Date: '2025-03-01' }, { RowID: 'c', Title: 'No date' }, { RowID: 'd', Title: 'Mid', Date: '2024-06-01' }];
  ok('newest first, undated last', E.newestFirst(eps).map((e) => e.RowID).join('') === 'bdac');
  ok('first pick is only the newest', JSON.stringify(E.firstPick(eps)) === '["b"]' && E.firstPick([]).length === 0);
  ok('filter folds case and accents', E.matches(eps[1], 'CAFE') && !E.matches(eps[0], 'cafe') && E.matches(eps[0], ' '));

  // views (source checks)
  const dlg = R('src/components/mylibrary/ConnectDialog.svelte');
  ok('connect dialog: browser button first, then paste', dlg.indexOf("mylibrary.browser_button") > 0 && dlg.indexOf("mylibrary.browser_button") < dlg.indexOf("mylibrary.paste_instead"));
  ok('connect dialog uses loginFlow and cancels on close', /loginFlow\(/.test(dlg) && /onclose=\{[^}]*close/.test(dlg) && /function close\(\) \{ void flow\?\.cancel\(\)/.test(dlg) && /onclose=\{close\}/.test(dlg));
  ok('connect dialog shows stage and browser', /login\.Stage/.test(dlg) && /login\.Browser/.test(dlg));
  ok('paste validated before Go and cleared after the call', /credShape\(/.test(dlg) && /finally \{[^}]*value = ''/.test(dlg));
  ok('the pasted value is a password field', /type="password"/.test(dlg));
  ok('no pasted value logged', !/console\.|applog|log\(/.test(dlg));
  const view = R('src/views/MyLibrary/MyLibrary.svelte');
  ok('view: disconnect and name', /Disconnect(Spotify|Apple)|disconnect\(/.test(view) && /\.Name/.test(view));
  ok('artist cards go to the artist route', /go\('artist', artistRoute\(/.test(view + R('src/components/mylibrary/SpotifySections.svelte')));
  ok('playlist rows set auto-sync through setSync', /setSync\(/.test(R('src/components/mylibrary/PlaylistRows.svelte')));
  ok('releases open in Preview', /openLink\(/.test(view + R('src/components/mylibrary/SpotifySections.svelte') + R('src/components/mylibrary/PlaylistRows.svelte')));
  for (const f of ['src/views/MyLibrary/MyLibrary.svelte', 'src/components/mylibrary/ConnectDialog.svelte', 'src/views/Settings/SourcesSync.svelte']) ok(`${f}: only lib/api reaches Go`, R(f) && !/wailsjs/.test(R(f)), f);

  console.log(fail ? `mylibrary: ${fail} of ${n} FAILED` : `mylibrary: ${n}/${n} ok`);
  process.exit(fail ? 1 : 0);
})();
