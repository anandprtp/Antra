/* Negative controls for test_mylibrary.cjs and test_import.cjs: each mutation of a COPY of src must make its test fail
   (a mutation whose anchor is missing is reported, never counted). Run: node test_mylibrary_negctl.cjs (from frontend). */
const fs = require('fs'), os = require('os'), path = require('path'), cp = require('child_process');
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'mlneg-'));
fs.cpSync(path.join(__dirname, 'src'), path.join(tmp, 'src'), { recursive: true });
const ML = 'test_mylibrary.cjs', IM = 'test_import.cjs';
const MUT = [
  ['lib/mylibrary.ts', 'polls every 2 s', '}, 1000);', '}, 2000);', ML],
  ['lib/mylibrary.ts', 'cancel never tells Go', 'if (was) await deps.cancel()', 'if (false) await deps.cancel()', ML],
  ['lib/mylibrary.ts', 'polling keeps going after done', 'if (TERMINAL.includes(x.Stage)) { stop(); live = false; }', '', ML],
  ['lib/mylibrary.ts', 'no browser never offers paste', "s.Stage === 'failed' && !s.Browser", 'false', ML],
  ['lib/mylibrary.ts', 'sp_dc prefix not checked', "if (s === 'spotify' && !v.startsWith('AQ'))", 'if (false)', ML],
  ['lib/mylibrary.ts', 'inner spaces accepted', '/[\\s;"\']/', '/[;"\']/', ML],
  ['lib/mylibrary.ts', 'switching off an untracked playlist tracks it', 'if (!t) { if (on) await api.track(url); return; }', 'if (!t) { await api.track(url); return; }', ML],
  ['lib/mylibrary.ts', 'the last source can go off', 'if (all.every((x) => off.has(x))) return disabled.slice();', '', ML],
  ['lib/mylibrary.ts', 'the last day can go off', 'return m === 0 ? mask : m;', 'return m;', ML],
  ['lib/mylibrary.ts', 'network failure reads as refused', "? 'connect_failed' : 'refused'", "? 'refused' : 'refused'", ML],
  ['lib/mylibrary.ts', 'Go\'s English decides again', "c?.Code === 'failed'", "/^Could not/.test(String((c as any)?.Err))", ML],
  ['lib/mylibrary.ts', 'Sync now toasted too', '|| !r.Scheduled) return 0;', ') return 0;', ML],
  ['lib/mylibrary.ts', 'first answer toasts', 'seenAt === null || ', '', ML],
  ['App.svelte', 'shell never polls auto-sync', 'setInterval(askSync, SYNC_POLL_MS)', 'setInterval(() => {}, SYNC_POLL_MS)', ML],
  ['App.svelte', 'toast reads the last run (a Sync now hides it)', 'await AutoSyncScheduled()', 'await AutoSyncStatus()', ML],
  ['lib/mylibrary.ts', 'cancelled reads as failed', "if (s.Stage === 'cancelled') return 'login_cancelled';", '', ML],
  ['lib/mylibrary.ts', 'skip code shown raw', "code === 'sign_in' ? 'skip_sign_in' : 'skip_other'", 'code', ML],
  ['components/mylibrary/ConnectDialog.svelte', 'login error shows Go text', "{error || t(`mylibrary.${loginErrKey(login)}`, { name })}", '{error || login.Message}', ML],
  ['components/mylibrary/ConnectDialog.svelte', 'pasted value kept after the call', "finally { value = ''; busy = false; }", 'finally { busy = false; }', ML],
  ['components/mylibrary/ConnectDialog.svelte', 'pasted value shown in clear', 'type="password"', 'type="text"', ML],
  ['components/mylibrary/ConnectDialog.svelte', 'closing the dialog leaves the login running', 'function close() { void flow?.cancel();', 'function close() {', ML],
  ['views/MyLibrary/MyLibrary.svelte', 'library error shows Go text', "{t('mylibrary.lib_failed_body')}", '{lib.err}', ML],
  ['views/Settings/SourcesSync.svelte', 'playlist failure shows Go text', "{t('settings.sync_pl_failed', { name: p.Name })}", '{p.Name}: {p.Err}', ML],
  ['components/podcast/episodes.ts', 'oldest first', 'return x < y ? 1 : -1;', 'return x < y ? -1 : 1;', ML],
  ['components/podcast/episodes.ts', 'a show picks every episode', 'eps.length ? [newestFirst(eps)[0].RowID] : []', 'eps.map((e) => e.RowID)', ML],
  ['lib/importer.ts', 'offered again after import', 'if (!o || !o.Available || o.Already) return false;', 'if (!o || !o.Available) return false;', IM],
  ['lib/importer.ts', 'offered every start', "return s?.getItem(OFFERED_KEY) !== '1';", 'return true;', IM],
  ['lib/importer.ts', 'unknown font accepted', 'if (FONTS.includes(f)) o.font = f;', 'if (f) o.font = f;', IM],
  ['lib/importer.ts', 'volume not clamped', 'Math.max(0, Math.min(100, Math.round(p.notify_volume)))', 'Math.round(p.notify_volume)', IM],
  ['lib/importer.ts', 'wrong storage key', "w['antra.free.theme'] = l.theme;", "w['antra.theme'] = l.theme;", IM],
  ['components/import/ImportPrompt.svelte', '"keep my settings" overwrites', 'onclick={() => run(false)}', 'onclick={() => run(true)}', IM],
  ['components/import/ImportPrompt.svelte', 'import error shows Go text', "{t('import.failed_body')}", '{report.Err}', IM],
  // fix round 1
  ['components/import/ImportPrompt.svelte', 'import check loops on a failure (old effect)', '$effect(() => { if (needsCheck({ open, auto, checked, checking })) void check(); });', '$effect(() => { if (open && !auto && !offer && !checking) void check(); });', IM],
  ['lib/importer.ts', 'needsCheck ignores an earlier check', ' && !s.checked && ', ' && ', IM],
  ['components/import/ImportPrompt.svelte', 'a check is never marked done', 'checking = true; checked = true;', 'checking = true;', IM],
  ['components/import/ImportPrompt.svelte', 'a read failure says "none found"', "<p class=\"err\" role=\"alert\">{t('import.read_failed')}</p>", "<p>{t('import.none')}</p>", IM],
  ['components/import/ImportPrompt.svelte', 'no Try again after a read failure', "onclick={check}>{t('import.try_again')}", "onclick={() => (open = false)}>{t('import.try_again')}", IM],
  ['components/import/ImportPrompt.svelte', 'the offer is kept after closing', 'function closed() { report = null; offer = null;', 'function closed() { report = null;', IM],
  ['views/Settings/About.svelte', 'About drops the import result', '<ImportPrompt bind:open={importOpen} ondone={onimported} />', '<ImportPrompt bind:open={importOpen} />', IM],
  ['views/Settings/Settings.svelte', 'Settings does not pass a reload to About', '<About onimported={reload} />', '<About />', IM],
  ['views/Settings/Settings.svelte', 'reload keeps the stale snapshot', 'function reload() { dirty.clear(); void load(); }', 'function reload() { dirty.clear(); }', IM],
  ['lib/mylibrary.ts', 'idle after start leaves a dead dialog', "s.Stage === 'idle' ? { ...s, Stage: 'failed', Message: IDLE } : s", 's', ML],
  ['lib/mylibrary.ts', 'idle failure offers paste as if no browser', '&& !s.Browser && s.Message !== IDLE;', '&& !s.Browser;', ML],
  ['lib/mylibrary.ts', 'playlist ids lowercased again', ".split('/').pop() ?? '';", ".split('/').pop()?.toLowerCase() ?? '';", ML],
  ['lib/mylibrary.ts', 'generated playlists offered auto-sync', '!p.Algorithmic || !!tr?.SyncEnabled', 'true', ML],
  ['lib/mylibrary.ts', 'generated playlist cannot be switched off', '!p.Algorithmic || !!tr?.SyncEnabled', '!p.Algorithmic', ML],
  ['components/mylibrary/PlaylistRows.svelte', 'Preview hidden when narrow', '@container (max-width: 640px) { .row .lbl {', '@container (max-width: 640px) { .row .btn.quiet { display: none; } .row .lbl {', ML],
  ['views/MyLibrary/MyLibrary.svelte', 'tracked-list failure swallowed', "catch { trackedOk = false; toast(t('mylibrary.tracked_failed'), { tone: 'error' }); }", 'catch { trackedOk = true; }', ML],
  ['lib/mylibrary.ts', 'day names hard-coded and wrong', "export const DAYS = Array.from({ length: 7 }, (_, i) => dayName(i, 'short'));", "export const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];", ML],
];
let caught = 0, total = 0, bad = 0;
for (const [file, name, from, to, test] of MUT) {
  total++;
  const f = path.join(tmp, 'src', file);
  const orig = fs.readFileSync(f, 'utf8');
  if (!orig.includes(from)) { console.log('NO-OP (anchor missing):', name); bad++; continue; }
  fs.writeFileSync(f, orig.replace(from, to));
  const r = cp.spawnSync('node', [path.join(__dirname, test)], { env: { ...process.env, ANTRA_SRC: path.join(tmp, 'src') }, encoding: 'utf8' });
  fs.writeFileSync(f, orig);
  if (r.status !== 0) caught++; else { console.log('MISSED:', name); bad++; }
}
fs.rmSync(tmp, { recursive: true, force: true });
console.log(`mylibrary negctl: ${caught}/${total} caught` + (bad ? `, ${bad} problem(s)` : ''));
process.exit(bad ? 1 : 0);
