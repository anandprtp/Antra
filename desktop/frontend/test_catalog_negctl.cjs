/* Negative control for test_catalog.cjs and test_discover.cjs: each sabotage mutates src/lib/catalog.ts or discover.ts in
   place, the named suite must fail, and the file is restored byte-identically (md5). Run: node test_catalog_negctl.cjs */
const fs = require('fs'), path = require('path'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const C = 'src/lib/catalog.ts', D = 'src/lib/discover.ts', T = 'test_catalog.cjs', TD = 'test_discover.cjs';
const SAB = [
  [T, C, 'export const SEARCH_DEBOUNCE_MS = 300;', 'export const SEARCH_DEBOUNCE_MS = 100;', 'debounce too short'],
  [T, C, 'if (timer !== null) timers.clearTimeout(timer);\n      timer = null;', 'timer = null;', 'debounce never cancels the earlier text'],
  [T, C, '      if (mine !== seq) return;\n      const rows', '      const rows', 'stale answers land'],
  [T, C, "if (!s) { seq++; last = null;", "if (!s) { last = null;", 'clearing the field lets an answer land'],
  [T, C, "status: !rows.length && note ? 'error' : 'done'", "status: 'done'", 'a failed search reads as nothing found'],
  [T, C, "source: a?.Source || source", 'source', 'fallback source lost (artist ids go to the wrong service)'],
  [T, C, "} catch {\n      if (mine === seq) onstate({ status: 'error', q, kind, source, rows: [], note: t('search.failed') });", "} catch (e) {\n      if (mine === seq) onstate({ status: 'error', q, kind, source, rows: [], note: String(e) });", 'raw error text shown'],
  [T, C, "nav.go('artist', `${source}:${row.ID}`)", "nav.go('artist', row.ID)", 'artist route id without the service'],
  [T, C, 'else if (https(row.URL)) nav.openLink(row.URL);', 'else nav.openLink(row.URL);', 'non-https links opened'],
  [T, C, "return v && c.ok.includes(v) ? v : c.def;", 'return v || c.def;', 'unknown stored kind used'],
  [T, C, "return (SOURCES as readonly string[]).includes(service) && rest ?", 'return rest ?', 'any service accepted in the artist route'],
  [T, C, ".filter((r) => picked.has(pickKey(r))).map(pickKey).slice(0, MAX_PICK).join('\\n')", ".filter((r) => picked.has(pickKey(r))).map(pickKey).slice(0, MAX_PICK).join(' ')", 'preview links not one per line'],
  [T, C, "const rel = (g: Group) => (g.Releases ?? []).filter((r) => https(r.URL));", 'const rel = (g: Group) => g.Releases ?? [];', 'non-https releases selectable'],
  [T, C, "return n === 0 ? 'none' : n === rs.length ? 'all' : 'some';", "return n === 0 ? 'none' : 'all';", 'a partly picked group reads all'],
  [T, C, 'export const MAX_PICK = 50;', 'export const MAX_PICK = 500;', 'no cap on picks'],
  [T, C, "else if (next.size >= MAX_PICK) refused = true;", "else if (next.size >= MAX_PICK) continue;", 'a refused pick is silent'],
  [T, C, '.map(pickKey).slice(0, MAX_PICK)', '.map(pickKey)', 'preview text not capped'],
  [TD, D, "export const REGION_KEY = 'antra.free.discover.region';", "export const REGION_KEY = 'antra.free.region';", 'region stored under the wrong key'],
  [TD, D, "return v && /^(global|[a-z]{2})$/.test(v) ? v : 'global';", "return v || 'global';", 'junk region used'],
  [TD, D, "const gp = source === 'apple' && gk !== genreKey ?", 'const gp = gk !== genreKey ?', 'genres asked for Spotify'],
  [TD, D, "      if (mine !== seq) return;\n      // a partial", '      // a partial', 'stale Discover answer lands'],
  [TD, D, "const bad = !result || isEmpty(result);", "const bad = !result || isEmpty(result) || !!message;", 'a partial answer is hidden'],
  [TD, D, "catch { message = t('discover.failed'); }", 'catch (e) { message = String(e); }', 'raw error text shown'],
  [TD, D, "if (row.URL?.startsWith('https://')) openLink(row.URL);", 'openLink(row.URL);', 'non-https card opened'],
];

const run = (f) => cp.spawnSync(process.execPath, [f], { cwd: __dirname, timeout: 30000 }).status;
const files = [...new Set(SAB.map((s) => s[1]))];
for (const f of files) { const keep = path.join(__dirname, f) + '.negctl-pristine'; if (fs.existsSync(keep)) { fs.writeFileSync(path.join(__dirname, f), fs.readFileSync(keep)); fs.unlinkSync(keep); console.log('restored leftover', f); } }
const before = Object.fromEntries(files.map((f) => [f, md5(path.join(__dirname, f))]));
for (const t of [T, TD]) if (run(t) !== 0) { console.log('baseline not green:', t); process.exit(2); }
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
const green = [T, TD].every((t) => run(t) === 0);
console.log(`${SAB.length} sabotages: ${caught} caught, ${missed} missed, ${noop} no-op; restored: ${restored}; green after: ${green}`);
process.exit(missed || noop || !restored || !green ? 1 : 0);
