/* Review Focus 4: nothing in src renders data as HTML. The only {@html} allowed is Icon.svelte drawing its own constant
   ICONS table (generated, shape elements only). Comments are skipped. Run: node test_nohtml.cjs [dir] */
const fs = require('fs'), path = require('path');
const root = path.resolve(process.argv[2] || path.join(__dirname, 'src'));
const ALLOWED = new Set(['components/ui/Icon.svelte|{@html ICONS[name]}']);
function walk(d, out = []) {
  for (const e of fs.readdirSync(d, { withFileTypes: true })) { const p = path.join(d, e.name); if (e.isDirectory()) walk(p, out); else out.push(p); }
  return out;
}
const hits = [];
let scanned = 0;
for (const f of walk(root)) {
  if (!/\.(svelte|ts|js)$/.test(f)) continue;
  scanned++;
  const rel = path.relative(root, f).split(path.sep).join('/');
  const text = fs.readFileSync(f, 'utf8').replace(/\/\*[\s\S]*?\*\//g, '').replace(/<!--[\s\S]*?-->/g, '');
  text.split(/\r?\n/).forEach((ln, i) => {
    const code = ln.replace(/(^|[^:'"`])\/\/.*$/, '$1');
    for (const m of code.matchAll(/\{@html[^}]*\}?/g)) if (!ALLOWED.has(`${rel}|${m[0]}`)) hits.push(`${rel}:${i + 1} ${m[0]}`);
    if (/\.innerHTML\s*=|insertAdjacentHTML|outerHTML\s*=/.test(code)) hits.push(`${rel}:${i + 1} raw HTML sink`);
  });
}
if (scanned < 10) { console.log(`nohtml: only ${scanned} files scanned, wrong dir?`); process.exit(1); }
if (hits.length) { console.log(hits.join('\n')); console.log(`nohtml: ${hits.length} hit(s)`); process.exit(1); }
console.log(`nohtml: ${scanned} files clean`);
