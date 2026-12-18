/* Negative control for test_history.cjs: each sabotage mutates a source file in place, the suite must fail, and the file is
   restored byte-identically (md5). Run: node test_history_negctl.cjs */
const fs = require('fs'), path = require('path'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const H = 'src/lib/history.ts', V = 'src/views/History/History.svelte';
const T = 'test_history.cjs';
const D = 'src/lib/downloads.ts'; // sourcesLine lives here (shared with the Downloads cards)
const SAB = [
  [T, H, "if (n(e.skipped)) out.push(", "if (false) out.push(", 'skipped count dropped'],
  [T, H, "out.push({ text: t('history.failed', { count: n(e.failed) }), bad: true });", "out.push({ text: t('history.failed', { count: n(e.failed) }) });", 'failed not marked'],
  [T, H, "return out.length ? out : [{ text: t('history.nothing') }];", "return out;", 'empty job shows nothing'],
  [T, D, "const base = id.replace(/_mirror$/, '');", "const base = id;", 'mirror ids not folded'],
  [T, D, "b[1] - a[1] || a[0].localeCompare(b[0])", "a[0].localeCompare(b[0])", 'sources not largest first'],
  [T, D, "if (!(typeof c === 'number' && c > 0)) continue;", "", 'zero sources shown'],
  [T, H, "? failCopy((e.error || '').trim()) : ''", "? (e.error || '').trim() : ''", 'raw error text shown'],
  [T, 'src/components/history/Entry.svelte', '<span>{err}</span>', '<span title={e.error}>{err}</span>', 'raw error in the tooltip'],
  [T, H, "(e.origin === 'autosync' ? t('history.autosync') : '')", "(e.origin ? t('history.autosync') : '')", 'any origin reads Auto-sync'],
  [T, H, "if (!d) { later.push(e); continue; }", "if (!d) continue;", 'undated entries dropped'],
  [T, H, "if (link) deps.open(link); else deps.fail(t('history.requeue_failed'));", "deps.open(link);", 'requeue opens an empty link'],
  [T, H, "if (!get(asking)) return false;", "", 'clear without asking'],
  [T, H, "try { await deps.clear(); return true; } catch { return false; }", "await deps.clear().catch(() => {}); return true;", 'clear failure reads as success'],
  [T, V, "open: openLink,", "open: () => {},", 'view does not hand the link to openLink'],
  [T, V, "const clearing = createClear({ clear: () => ClearHistory() });", "const clearing = { asking: { subscribe: () => () => {} }, ask: () => ClearHistory(), cancel() {}, confirm: async () => true };", 'view clears without asking'],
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
