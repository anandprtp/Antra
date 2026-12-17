/* Negative control for test_analyzer.cjs and test_availability.cjs: each sabotage mutates a source in place, the named
   suite must fail, and every file is restored byte-identically (md5). Run: node test_analyzer_negctl.cjs */
const fs = require('fs'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const A = 'src/lib/analyzer.ts', V = 'src/lib/availability.ts', TA = 'test_analyzer.cjs', TV = 'test_availability.cjs';
const SAB = [
  [TA, A, "(r.verdict === 'likely_lossy' || r.verdict === 'upsampled') && !isLossyCodec(r.codec)", "r.verdict !== 'lossless'", 'badge on unknown too'],
  [TA, A, "r.verdict === 'upsampled') && !isLossyCodec(r.codec);", "r.verdict === 'upsampled');", 'badge on an MP3'],
  [TA, A, "r.cutoffConfidence < LOW_CONFIDENCE ?", "false ?", 'low confidence not marked uncertain'],
  [TA, A, 'export const LOW_CONFIDENCE = 0.6;', 'export const LOW_CONFIDENCE = 0.5;', 'uncertain bar moved'],
  [TA, A, "const next = get(state).items.find((i) => i.state === 'queued');", "const next = get(state).items.filter((i) => i.state === 'queued').pop();", 'runs newest first'],
  [TA, A, "if (running) return;\n    running = true;", "running = true;", 'two runs at once'],
  [TA, A, "(i.state === 'queued' || i.state === 'running' ? { ...i, state: 'cancelled' } : i)", "(i.state === 'running' ? { ...i, state: 'cancelled' } : i)", 'cancel leaves queued files'],
  [TA, A, "    stopLoop();\n    try { await api.CancelAnalyze(); } catch { /* the run ends on its own */ }", "    try { await api.CancelAnalyze(); } catch { /* the run ends on its own */ }", 'a stop holds up later files'],
  [TA, A, "else if (res?.err === CANCELLED) patch(next.key, { state: 'cancelled' });", '', 'cancelled reads as an error'],
  [TA, A, "if (l.length && k !== lastDrop) { lastDrop = k; return add(l); }", "if (l.length) { lastDrop = k; return add(l); }", 'the same drop added twice'],
  [TA, A, "s.items.length < GALLERY_AT && items.length >= GALLERY_AT ? 'gallery' : s.mode", "s.mode", 'many files never open in gallery'],
  [TA, A, "(f) => f && f.id", "(f) => f", 'empty ids queued'],
  [TA, A, "patch(next.key, { state: 'error', err: t('tools.analyzer.err_generic') });", "patch(next.key, { state: 'error', err: res?.err || t('tools.analyzer.err_generic') });", 'raw Go text shown for a failed file'],
  [TV, V, "{ a: null, err: FAILED };\n    },", "{ a: null, err: r?.err || FAILED };\n    },", 'raw Go text shown for a failed lookup'],
  [TV, V, "if (!supported(l)) return { a: null, err: UNSUPPORTED };", '', 'unsupported links sent to Go'],
  [TV, V, "warn: { label: t('tools.availability.s_warn'), icon: 'alert-triangle', tone: 'caution' },", "warn: { label: t('tools.availability.s_warn'), icon: 'check', tone: 'caution' },", 'warn told apart by colour only'],
  [TV, V, "(Object.hasOwn(STATES, s) ? STATES[s] : STATES.missing)", "(STATES[s] ?? STATES.missing)", 'inherited names read as states'],
  [TV, V, "if (my !== seq) return null;", '', 'stale answer shown'],
  [TV, V, "c.code.toLowerCase() === k", "c.code.toLowerCase().includes('zz')", 'code filter gone'],
  [TV, V, "^(?:https?:\\/\\/)?(?:open", "(?:https?:\\/\\/)?(?:open", 'link test not anchored'],
];
const files = [A, V];
const orig = Object.fromEntries(files.map((f) => [f, md5(f)]));
const bodies = Object.fromEntries(files.map((f) => [f, fs.readFileSync(f)]));
let caught = 0, missed = 0, noop = 0;
try {
  for (let [T, F, a, b, why] of SAB) {
    const s = bodies[F].toString();
    // autocrlf checkouts are CRLF: match multi-line anchors in the file's own line ending
    if (s.includes('\r\n')) { a = a.replace(/\n/g, '\r\n'); b = b.replace(/\n/g, '\r\n'); }
    if (!s.includes(a)) { noop++; console.log('NO-OP (anchor missing):', why); continue; }
    fs.writeFileSync(F, s.replace(a, b));
    let failed = false;
    try { cp.execFileSync(process.execPath, [T], { stdio: 'pipe' }); } catch { failed = true; }
    if (failed) caught++; else { missed++; console.log('MISSED:', why); }
    fs.writeFileSync(F, bodies[F]);
  }
} finally { for (const f of files) fs.writeFileSync(f, bodies[f]); }
const ok = files.every((f) => md5(f) === orig[f]);
console.log(`analyzer negctl: ${caught} caught, ${missed} missed, ${noop} no-op; restored ${ok ? 'byte-identical' : 'DIFFERENT'}`);
process.exit(missed || noop || !ok ? 1 : 0);
