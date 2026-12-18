/* Negative control for test_update.cjs: each sabotage mutates a source file in place, the suite must fail, and the
   file is restored byte-identically (md5). Run: node test_update_negctl.cjs (from frontend) */
const fs = require('fs'), path = require('path'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const U = 'src/lib/update.ts', B = 'src/components/ui/UpdateBar.svelte', A = 'src/views/Settings/About.svelte', APP = 'src/App.svelte';
const L = 'src/locales/en/update.json', T = 'test_update.cjs';
const SAB = [
  [U, "if (dismissed === i.latest) return null;\n      return i.problem", "return i.problem", 'Not now ignored'],
  [U, "? { tone: 'info', text: 'update.available', detail: 'update.available_manual', actions: ['download', 'dismiss'] }", "? { tone: 'info', text: 'update.available', actions: ['notes', 'update', 'dismiss'] }", 'manual install offers Update'],
  [U, "actions: busy ? ['notes'] : ['notes', 'restart'] }", "actions: ['notes', 'restart'] }", 'restart offered while downloads run'],
  [U, "if (!i.latest || dismissed === i.latest || i.problem === 'rate_limited') return null;", "if (dismissed === i.latest) return null;", 'failed background check shows a bar'],
  [U, "i.problem === 'start_failed' || i.problem === 'not_writable' ? ['notes', 'dismiss'] : ", "", 'retry offered for a file that did not start'],
  [U, "(PROBLEMS.includes(p) ? p : 'failed')", "p", 'unknown problem code passed through'],
  [U, "Math.max(0, Math.min(100, Math.floor((i.done * 100) / i.total)))", "Math.floor((i.done * 100) / i.total)", 'percent not clamped'],
  [U, "i.kind === 'flatpak' ? 'update.about_flatpak' : 'update.about_off'", "'update.about_off'", 'Flatpak not told about Flathub'],
  [U, "? 700 : 30000", "? 700 : 700", 'fast poll forever'],
  [U, "try { st?.setItem(DISMISS_KEY, version); } catch { /* private mode */ }", "st?.setItem(DISMISS_KEY, version);", 'blocked storage throws'],
  [U, "export const restartToUpdate = run(RestartToUpdate);", "export const restartToUpdate = run(InstallUpdate);", 'restart calls the wrong binding'],
  [B, "banner($update, $dismissed, busy)", "banner($update, $dismissed, false)", 'bar ignores running downloads'],
  [B, "void OpenExternal(i.notesUrl).catch(() => {});", "window.open(i.notesUrl);", 'notes opened in the webview'],
  [A, "onchange={(v) => set('check_updates', v)}", "onchange={() => {}}", 'switch does not save'],
  [A, "disabled={moving}", "disabled={false}", 'Check now while checking'],
  [APP, "<UpdateBar /><!--", "<!--", 'bar not mounted'],
  [APP, "    const stopUpdates = startUpdatePoll();\n", "    const stopUpdates = () => {};\n", 'status never polled'],
  [U, "if (!i || i.state === 'idle') return 5000;", "", 'first result waits for the slow poll'],
  [B, "{#if b.detail}{' '}<span", "{#if b.detail}<span", 'message and detail run together'],
  [L, '"untrusted": "The update did not pass', '"untrusted_x": "The update did not pass', 'copy missing for a code'],
];
const run = (f) => cp.spawnSync(process.execPath, [f], { cwd: __dirname, timeout: 60000 }).status;
const files = [...new Set(SAB.map((s) => s[0]))];
for (const f of files) { const keep = path.join(__dirname, f) + '.negctl-pristine'; if (fs.existsSync(keep)) { fs.writeFileSync(path.join(__dirname, f), fs.readFileSync(keep)); fs.unlinkSync(keep); console.log('restored leftover', f); } }
const before = Object.fromEntries(files.map((f) => [f, md5(path.join(__dirname, f))]));
if (run(T) !== 0) { console.log('baseline not green'); process.exit(2); }
let caught = 0, missed = 0, noop = 0;
for (const [f, oldS, newS, label] of SAB) {
  const p = path.join(__dirname, f), orig = fs.readFileSync(p, 'utf8');
  const crlf = orig.includes('\r\n'), text = orig.replace(/\r\n/g, '\n');
  const k = text.split(oldS).length - 1;
  if (k !== 1) { console.log(`NO-OP   ${label} (anchor found ${k}x)`); noop++; continue; }
  const mut = text.replace(oldS, () => newS);
  fs.writeFileSync(p + '.negctl-pristine', orig);
  let rc;
  try { fs.writeFileSync(p, crlf ? mut.replace(/\n/g, '\r\n') : mut); rc = run(T); } finally { fs.writeFileSync(p, orig); fs.unlinkSync(p + '.negctl-pristine'); }
  if (rc !== 0) { caught++; console.log('caught ', label); } else { missed++; console.log('MISSED ', label); }
}
const restored = files.every((f) => md5(path.join(__dirname, f)) === before[f]);
const green = run(T) === 0;
console.log(`${SAB.length} sabotages: ${caught} caught, ${missed} missed, ${noop} no-op; restored: ${restored}; green after: ${green}`);
process.exit(missed || noop || !restored || !green ? 1 : 0);
