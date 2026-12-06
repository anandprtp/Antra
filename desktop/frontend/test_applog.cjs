/* The log panel's pure part (src/lib/applog.ts, adapted from Antra-GO): LogTail answers, merging and the cap, the save
   answer in words, and the panel wiring (polls only while open, Save button, never raw markup). Run: node test_applog.cjs */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const dir = path.join(__dirname, 'src/locales/en');
const files = Object.fromEntries(fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => ['../locales/en/' + f, JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'))]));
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/applog.ts')], bundle: true, format: 'cjs', platform: 'node', write: false,
  absWorkingDir: __dirname, logLevel: 'silent', define: { 'import.meta.glob': '__glob' } });
const g = { module: { exports: {} }, console, Object, Array, Number, String, Intl, __glob: () => files };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const M = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };

ok('a tail answer', JSON.stringify(M.parseTail({ lines: ['a', 'b'], next: 2 })) === '{"lines":["a","b"],"next":2}');
ok('null lines are none', JSON.stringify(M.parseTail({ lines: null, next: 0 })) === '{"lines":[],"next":0}');
ok('non-string lines dropped', M.parseTail({ lines: ['a', 3, null], next: 3 }).lines.length === 1);
for (const bad of [null, undefined, 'x', {}, { lines: 'a', next: 1 }, { lines: [], next: -1 }, { lines: [], next: 1.5 }]) ok(`not a tail: ${JSON.stringify(bad)}`, M.parseTail(bad) === null);
ok('appends in order', M.mergeLines(['a'], ['b', 'c']).join() === 'a,b,c');
ok('nothing new keeps the same array', (() => { const p = ['a']; return M.mergeLines(p, []) === p; })());
ok('caps to the newest', M.mergeLines(['a', 'b'], ['c', 'd'], 3).join() === 'b,c,d');
ok('default cap is Go ring size', M.LOG_MAX === 2000 && M.LOG_POLL_MS === 1000);
ok('saved names the file', M.saveText('antra-log.txt') === 'Log saved as antra-log.txt.');
ok('cancelled or failed says nothing', M.saveText('') === null && M.saveText(undefined) === null);
ok('a path is reduced to its name', M.saveText(['C:', 'Users', 'x', 'antra-log.txt'].join(String.fromCharCode(92))) === 'Log saved as antra-log.txt.');

const panel = fs.readFileSync(path.join(__dirname, 'src/components/downloads/LogPanel.svelte'), 'utf8');
ok('the panel polls only while open', /if \(!open\) return;/.test(panel) && /live = false/.test(panel));
ok('the panel has Save', /LogSave/.test(panel) && /downloads\.log\.save/.test(panel));
ok('the panel never shows raw markup', !/\{@html/.test(panel));

console.log(fail ? `applog: ${fail} of ${n} FAILED` : `applog: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
