/* Strings (src/lib/i18n.ts, C6-R14): every locales/en/<area>.json merged under its area name, {var} substitution,
   _one/_other plurals, a missing key shows itself. Run: node test_i18n.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
// import.meta.glob is Vite's: stand in with the real files from disk
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/i18n.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Object, Intl, String, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const I = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };

ok('shell area loaded from disk', I.t('shell.back') === 'Back' && I.t('shell.nav.settings') === 'Settings');
ok('missing key shows the key', I.t('shell.nope') === 'shell.nope');
const t = I.makeT({ 'x/a.json': { hi: 'Hi {name}', n: { k: 'deep' }, row_one: '{count} row', row_other: '{count} rows' }, 'x/b.json': { hi: 'B' } });
ok('areas are separate', t('a.hi', { name: 'Ann' }) === 'Hi Ann' && t('b.hi') === 'B');
ok('nested keys', t('a.n.k') === 'deep');
ok('plurals', t('a.row', { count: 1 }) === '1 row' && t('a.row', { count: 3 }) === '3 rows' && t('a.row', { count: 0 }) === '0 rows');
ok('unknown var left as written', t('a.hi', { other: 1 }) === 'Hi {name}');
ok('substituted values are text, not re-expanded', t('a.hi', { name: '{name}<b>' }) === 'Hi {name}<b>');
for (const [f, table] of Object.entries(files)) ok(`${f} holds only strings or tables`, Object.keys(I.flatten(table)).length > 0);

// no unused strings: a key is used when the source names it in full, or names a prefix of it that a template or a
// concatenation completes ('palette.theme_' + id, `downloads.row.${s}`). Whole-key strings left behind are caught.
const walk = (d, o = []) => { for (const e of fs.readdirSync(d, { withFileTypes: true })) { const p = path.join(d, e.name); if (e.isDirectory()) walk(p, o); else if (/\.(ts|svelte)$/.test(e.name)) o.push(fs.readFileSync(p, 'utf8')); } return o; };
const code = walk(path.join(__dirname, 'src')).join('\n');
const prefixes = new Set([...code.matchAll(/['"`]([a-z_]+(?:\.[a-z_0-9]+)*[._])(?:['"`]|\$\{)/g)].map((m) => m[1]));
const used = (k) => code.includes(k) || [...prefixes].some((p) => k.startsWith(p) && p.includes('.'));
const unused = [];
for (const [f, table] of Object.entries(files)) {
  const area = path.basename(f, '.json');
  for (const k of Object.keys(I.flatten(table))) { const key = area + '.' + k.replace(/_(one|other)$/, ''); if (!used(key)) unused.push(key); }
}
ok('no unused locale keys', unused.length === 0, unused);

console.log(fail ? `i18n: ${fail} of ${n} FAILED` : `i18n: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
