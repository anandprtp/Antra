/* Negative control for test_local.cjs: each sabotage mutates a source file in place, the suite must fail, and the file is
   restored byte-identically (md5). Run: node test_local_negctl.cjs */
const fs = require('fs'), path = require('path'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const L = 'src/lib/local.ts', V = 'src/views/Local/Local.svelte', LY = 'src/components/local/Lyrics.svelte', PB = 'src/components/local/PlayerBar.svelte';
const T = 'test_local.cjs';
const SAB = [
  [T, L, "const want = tab === 'playlists' ? 'playlist' : 'album';", "const want = 'album';", 'playlists tab shows albums'],
  [T, L, "return rs.filter((r) => r.kind === want).sort(", "return rs.sort(", 'tab does not filter (and reorders input)'],
  [T, L, "(id === 'playlists' ? 'playlists' : 'albums')", "(id ? 'playlists' : 'albums')", 'an open release flips the tab'],
  [T, L, "'/local/a/' + encodeURIComponent(id)", "'/local/a/' + id", 'audio id not escaped'],
  [T, L, "if (lines[mid].ms <= ms) { at = mid; lo = mid + 1; }", "if (lines[mid].ms < ms) { at = mid; lo = mid + 1; }", 'line lags its own time'],
  [T, L, "let lo = 0, hi = lines.length - 1, at = -1;", "let lo = 0, hi = lines.length - 1, at = 0;", 'first line shown before its time'],
  [T, L, "if (audio.currentTime > 3 || s.i === 0)", "if (s.i === 0)", 'prev never restarts the song'],
  [T, L, "if (s.i + 1 < s.list.length) load(s.i + 1); else {", "if (s.i + 1 <= s.list.length) load(s.i + 1); else {", 'next past the end'],
  [T, L, "const v = Math.max(0, d ? Math.min(sec, d) : sec);", "const v = sec;", 'seek not clamped'],
  [T, L, "const x = Math.max(0, Math.min(1, v));", "const x = v;", 'volume not clamped'],
  [T, L, "try { localStorage.setItem(VOL_KEY, String(x)); } catch { /* none */ }", "", 'volume not kept'],
  [T, L, "onEnded() { api.next(); },", "onEnded() { },", 'ended does not advance'],
  [T, L, "error: false, playing: true });\n    try { void Promise.resolve(audio.play()).catch(() => set({ playing: false })); }", "error: false, playing: true });\n    try { void Promise.resolve(audio.play()).catch(() => {}); }", 'refused play left as playing'],
  [T, L, "audio.src = audioURL(t.audio_id || t.id);", "audio.src = t.title;", 'plays a non-id URL'],
  [T, LY, "{:else if lyrics?.plain}", "{:else if false}", 'plain lyrics never shown'],
  [T, LY, "const at = $derived(lyricIndex(lines, ms));", "const at = $derived(0);", 'synced line does not follow the time'],
  [T, PB, "oninput={(e) => player.setVolume(", "oninput={(e) => console.log(", 'volume slider not wired'],
  [T, V, "ontimeupdate={() => player?.onTime()}", "", 'audio time not forwarded'],
  [T, L, "if (x > 0) { last = x; try", "if (true) { last = x; try", 'slider at 0 saved as the start volume'],
  [T, L, "toggleMute() { if (get(st).volume > 0) { audio.volume = 0; set({ volume: 0 }); } else api.setVolume(last || 1); },", "toggleMute() { api.setVolume(get(st).volume > 0 ? 0 : 1); },", 'mute saves 0 and unmute forgets the volume'],
  [T, V, "const id = setTimeout(() => (q = v), 120);", "q = v; const id = 0;", 'search not debounced'],
  [T, V, ".lyr-open :global(.detail .list), .lyr-open .grid, .lyr-open .tools { margin-right: 476px; }", "", 'lyrics cover the track list'],
  [T, 'src/components/local/Detail.svelte', "{#each tracks as tr, i (tr.id)}", "{#each [] as tr, i (tr.id)}", 'release opens without its tracks'],
];

const run = (f) => cp.spawnSync(process.execPath, [f], { cwd: __dirname, timeout: 30000 }).status;
const files = [...new Set(SAB.map((s) => s[1]))];
for (const f of files) { const keep = path.join(__dirname, f) + '.negctl-pristine'; if (fs.existsSync(keep)) { fs.writeFileSync(path.join(__dirname, f), fs.readFileSync(keep)); fs.unlinkSync(keep); console.log('restored leftover', f); } }
const before = Object.fromEntries(files.map((f) => [f, md5(path.join(__dirname, f))]));
if (run(T) !== 0) { console.log('baseline not green:', T); process.exit(2); }
let caught = 0, missed = 0, noop = 0;
for (const [test, f, oldS, newS, label] of SAB) {
  const p = path.join(__dirname, f), orig = fs.readFileSync(p, 'utf8');
  const crlf = orig.includes('\r\n'), text = orig.replace(/\r\n/g, '\n');
  const n = text.split(oldS).length - 1;
  if (n !== 1) { console.log(`NO-OP   ${label} (anchor found ${n}x)`); noop++; continue; }
  const mut = text.replace(oldS, () => newS);
  fs.writeFileSync(p + '.negctl-pristine', orig);
  let rc;
  try { fs.writeFileSync(p, crlf ? mut.replace(/\n/g, '\r\n') : mut); rc = run(test); } finally { fs.writeFileSync(p, orig); fs.unlinkSync(p + '.negctl-pristine'); }
  if (rc !== 0) { caught++; console.log('caught ', label); } else { missed++; console.log('MISSED ', label); }
}
const restored = files.every((f) => md5(path.join(__dirname, f)) === before[f]);
const green = run(T) === 0;
console.log(`${SAB.length} sabotages: ${caught} caught, ${missed} missed, ${noop} no-op; restored: ${restored}; green after: ${green}`);
process.exit(missed || noop || !restored || !green ? 1 : 0);
