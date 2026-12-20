/* Negative control for test_downloads.cjs, test_downloads_store.cjs, test_applog.cjs and test_nohtml.cjs: each sabotage mutates a source file in
   place, the named suite must fail, and the file is restored byte-identically (md5). Run: node test_downloads_negctl.cjs */
const fs = require('fs'), path = require('path'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const D = 'src/lib/downloads.ts', A = 'src/lib/applog.ts', X = 'src/lib/sfx.ts', TR = 'src/components/downloads/TrackRows.svelte';
const ST = 'src/views/Downloads/store.ts', TS = 'test_downloads_store.cjs';
const T = 'test_downloads.cjs', TA = 'test_applog.cjs', TN = 'test_nohtml.cjs';
const SAB = [
  [T, 'src/views/Downloads/Downloads.svelte', "!opened && $paletteShown ? null : nextSummary", "nextSummary", 'summary opens over the palette'],
  [T, 'src/views/Downloads/Downloads.svelte', ' oncontextmenu={pasteHere}', '', 'right-click paste dropped'],
  [T, D, "sources: j.sources && typeof j.sources === 'object' ? j.sources : {},", "sources: {},", 'job sources dropped'],
  [T, D, "return opened ? left : left.filter(", "return true ? left : left.filter(", 'closing an auto summary opens the next one'],
  [T, D, "return opened ? left : left.filter(", "return opened ? left : [].filter(", 'an auto close drops a pending orphan decision'],
  [T, 'src/components/downloads/Group.svelte', '{#if src}<p class="t-12 src num">{src}</p>{/if}', '', 'card hides the per-service line'],
  [T, D, "j.state === 'running' || (j.state === 'queued' && !s.paused)", "j.state === 'running' || j.state === 'queued'", 'a paused queue polls at 500 ms'],
  [T, D, '(working(s) ? POLL_ACTIVE_MS : POLL_IDLE_MS)', 'POLL_ACTIVE_MS', 'idle queue polls at 500 ms'],
  [T, D, 'export const POLL_IDLE_MS = 5000;', 'export const POLL_IDLE_MS = 1000;', 'idle poll too fast'],
  [T, D, "kind && (FAIL_KINDS as readonly string[]).includes(kind)", 'kind', 'unknown kinds read as copy keys'],
  [T, D, "return why.length ? why.join(' · ') : failCopy(r.kind); }", "return r.err; }", 'raw error shown on a failed row'],
  [T, D, "Object.hasOwn(SOURCE_NAME, r.source) ? SOURCE_NAME[r.source] : ''", 'r.source', 'raw source names shown'],
  [T, D, "case 'restored': return { reason: 'restored', text: t('downloads.banner.restored'), action: 'resume', warn: false };", '', 'restored reads as a plain pause'],
  [T, D, "return { reason: 'unreadable', text: t('downloads.banner.unreadable'), warn: true };", "return { reason: 'unreadable', text: t('downloads.banner.unreadable'), action: 'resume', warn: true };", 'unreadable offers resume'],
  [T, D, "time ? t('downloads.banner.daily_limit', { time }) :", "false ? '' :", 'daily limit loses the reset time'],
  [T, D, "return clamp01((c.saved + (c.running ? rowShare(c.running) ?? 0 : 0)) / c.total);", 'return clamp01(c.saved / c.total);', 'running share ignored'],
  [T, D, 'saved = c.done + c.skipped;', 'saved = c.done;', 'skipped rows not finished'],
  [T, D, 'if (!p || b < p.b) {', 'if (!p) {', 'restarted transfer keeps an old rate'],
  [T, D, 'return p && p.at - p.t0 >= RATE_MIN_MS ? p.rate : 0;', 'return p ? p.rate : 0;', 'speed from the first second'],
  [T, D, 'if (rate > 0 && tot > b) parts', 'if (tot > b) parts', 'ETA without a speed'],
  [T, D, "if (!running || at === null || count < seen) {", "if (at === null || count < seen) {", 'pause time counted in the pace'],
  [T, D, "if (!(ms > 0)) return '';", '', 'ETA without a pace'],
  [T, D, 'else if (open.delete(j.id) || fresh) ended.push(j);', 'else ended.push(j);', 'restored done jobs end again'],
  [T, D, 'else if (open.delete(j.id) || fresh) ended.push(j);', 'else if (open.delete(j.id)) ended.push(j);', 'a job that ended between polls never ends'],
  [T, D, "const ended = watch(s.jobs).filter((j) => j.summary);", "const ended = watch(s.jobs);", 'a summary-less stopped job ends (jams unseen)'],
  [T, D, "if (ended.length) for (const f of listeners) f(ended);", "for (const j of ended) for (const f of listeners) f([j]);", 'one sound per job on cancel all'],
  [T, D, "const j = id && jobs.find((x) => x.id === id && x.summary);", "const j = id && jobs.find((x) => x.id === id);", 'summary-less id blocks the summary'],
  [T, D, "return { text: t('downloads.summary.delete_partial', { done: total - failed, failed }), error: true };", "return { text: t('downloads.summary.delete_failed'), error: true };", 'partial delete loses the count'],
  [T, D, "wake = () => { c.abort(); r(); };", "wake = () => { r(); };", 'woken sleep keeps its timer'],
  [T, D, "if (r.state === 'queued' && jobState === 'stopped') return t('downloads.row.stopped');", '', 'cancelled job rows read queued'],
  [TS, ST, 'playJobEnd(getSound(), getSoundVol()); //', 'jobs.forEach(() => playJobEnd(getSound(), getSoundVol())); //', 'store plays one sound per job'],
  [T, ST, 'playJobEnd(getSound(), getSoundVol());', 'playJobEnd("crystal", 70);', 'job-end sound ignores the Appearance choice'],
  [TS, ST, 'if (jobs.some((j) => (j.summary?.Done ?? 0) > 0)) playJobEnd(', 'if (true) playJobEnd(', 'an all-skipped end chimes'],
  [TS, ST, 'jobs.map((j) => j.id)', 'jobs.map((j) => j.id).slice(0, 1)', 'store drops an unseen summary'],
  [T, D, 'if (key !== last) { last = key; queue.set(s); }', 'queue.set(s);', 'every poll replaces the snapshot'],
  [T, D, 'try { raw = await deps.status(); } catch { return get(queue); }', 'raw = await deps.status().catch(() => null);', 'a failed poll empties the queue'],
  [T, D, 'const w = wake; wake = null; w?.();', '', 'an action leaves the idle nap running'],
  [T, D, 'if (!running) { running = true; void loop(); }', 'void loop();', 'two poll loops'],
  [T, D, "[/private|must be public/i, 'private'], ", '', 'private playlist reads as not found'],
  [T, X, 'if (name === "off") return false;', '', 'off still plays'],
  [TA, A, '!Number.isInteger(r.next) || r.next < 0', 'false', 'bad next accepted'],
  [TA, A, ".split(/[\\\\/]/).pop() || ''", "", 'a full path shown in the toast'],
  [TA, A, 'add.length ? [...prev, ...add].slice(-max) : prev', '[...prev, ...add]', 'log not capped'],
  [TN, TR, '<bdi class="t t-14" title={r.title}>{r.title}</bdi>', '<bdi class="t t-14" title={r.title}>{@html r.title}</bdi>', 'a title rendered as HTML'],
];

const run = (f) => cp.spawnSync(process.execPath, [f], { cwd: __dirname, timeout: 30000 }).status;
const files = [...new Set(SAB.map((s) => s[1]))];
for (const f of files) { const keep = path.join(__dirname, f) + '.negctl-pristine'; if (fs.existsSync(keep)) { fs.writeFileSync(path.join(__dirname, f), fs.readFileSync(keep)); fs.unlinkSync(keep); console.log('restored leftover', f); } }
const before = Object.fromEntries(files.map((f) => [f, md5(path.join(__dirname, f))]));
for (const t of [T, TA, TN]) if (run(t) !== 0) { console.log('baseline not green:', t); process.exit(2); }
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
const green = [T, TA, TN].every((t) => run(t) === 0);
console.log(`${SAB.length} sabotages: ${caught} caught, ${missed} missed, ${noop} no-op; restored: ${restored}; green after: ${green}`);
process.exit(missed || noop || !restored || !green ? 1 : 0);
