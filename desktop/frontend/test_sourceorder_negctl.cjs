/* Negative control for test_sourceorder.cjs: each sabotage mutates a source file in place, the suite must fail, and the
   file is restored byte-identically (md5). Run: node test_sourceorder_negctl.cjs (from frontend) */
const fs = require('fs'), path = require('path'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const SO = 'src/lib/sourceOrder.ts', D = 'src/lib/downloads.ts', C = 'src/components/settings/SourceOrder.svelte';
const SS = 'src/views/Settings/SourcesSync.svelte', TR = 'src/components/downloads/TrackRows.svelte', T = 'test_sourceorder.cjs';
const SAB = [
  [SO, "'tidal', 'amazon', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn'];", "'tidal', 'amazon', 'qobuz', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn'];", 'Qobuz offered'],
  [SO, "if (CUSTOM_SOURCES.includes(id) && !out.includes(id)) out.push(id);", "out.push(id);", 'unknown or repeated sources kept'],
  [SO, "if (i < 0 || j < 0 || j >= o.length) return o;", "if (i < 0) return o;", 'moves past the ends'],
  [SO, "[o[i], o[j]] = [o[j], o[i]];", "", 'move does nothing'],
  [SO, "const o = cleanOrder(order), i", "const o = order, i", 'move edits the stored list in place'],
  [SO, "return o.length <= 1 ? o : o.filter((x) => x !== id);", "return o.filter((x) => x !== id);", 'the last source can be dropped'],
  [SO, "[...o, id]", "[id, ...o]", 'an added source goes first'],
  [SO, "return f.length ? f : [CUSTOM_SOURCES[0]];", "return f;", 'Custom can start empty'],
  [SO, "(offers ? order.filter((x) => !offers.includes(x)) : [])", "(offers ? [] : [])", 'format marks gone'],
  [D, "if (!out.includes(s)) out.push(s);", "out.push(s);", 'one source repeated per step'],
  [D, "if (!m || !source) continue;", "if (!m) continue;", 'unknown service shown'],
  [D, "t(`downloads.why.${hit ? hit[1] : 'failed'}`, { source })", "hit ? t(`downloads.why.${hit[1]}`, { source }) : `${source}: ${m[2]}`", 'raw answer shown'],
  [D, "[/^format not offered$/, 'format'], ", "", 'format reason generic'],
  [D, "const why = r.kind === 'no_source' ? triedCopy(r.tried) : [];", "const why: string[] = [];", 'reasons not on the row'],
  [D, "const why = r.kind === 'no_source' ? triedCopy(r.tried) : [];", "const why = triedCopy(r.tried);", 'reasons override other kinds'],
  [C, 'data-dir="-1" disabled={i === 0} onclick={() => move(id, -1)}', 'data-dir="-1" disabled={i === 0} draggable="true" onclick={() => move(id, -1)}', 'drag added'],
  [C, "aria-label={t('settings.source_up', { source: name(id) })}", "aria-label={t('settings.source_up_tip')}", 'up button does not name its source'],
  [C, "disabled={order.length === 1}", "disabled={false}", 'last source removable in the UI'],
  [C, "await tick(); // keep focus", "// keep focus", 'focus lost after a move'],
  [C, "SourcesFor(f, a)", "SourcesFor(f, true)", '16-bit fallback ignored'],
  [C, '{#if noneGive}<p class="t-12 warn" role="alert">', '{#if noneGive}<p class="t-12 warn">', 'no alert when nothing can give the format'],
  [C, "set('source_order', startOrder(prefs.source_order, offers ?? []));", "", 'Custom starts empty'],
  [SS, '<SourceOrder {prefs} {saved} {set} />', '', 'not mounted'],
  [TR, "title={r.state === 'failed' ? sub : undefined}", '', 'long reason cut off with no hover'],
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
