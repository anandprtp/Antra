/* The copied Antra-GO UI must not carry private bits into this public app (C6 Global Constraints).
   Walks src/** (or the dir given as argv[2]) and fails on any hit. Run: node test_public_clean.cjs [dir] */
const fs = require('fs'), path = require('path');
const root = path.resolve(process.argv[2] || path.join(__dirname, 'src'));

const RULES = [
  ['gateway route outside /go/v1/free/', /go\/v1\/(?!free\/)/],
  ['Antra-GO brand colour', /#37e2c2|#a7e954/i],
  ['private wording', /supporter|atmos|surround|relay|lidarr|subsonic|scrobbl/i],
  ['mock import', /from\s*['"][^'"]*\/mock\b|import\(\s*['"][^'"]*\/mock\b/],
];
const PATREON = /patreon\.com\//i;
// the community links (Star on GitHub, Telegram, Discord) live only in lib/links.ts too, like Patreon
const COMMUNITY = /(?<![\w.-])t\.me\/|discord\.(?:gg|com)\/|github\.com\/anandprtp\/Antra(?![\w-])/i;
// a storage key literal: any 'antra.' / 'antra-' string, or a literal handed straight to localStorage
const KEY_LIT = /['"`](antra[.-][\w.-]*)['"`]/g;
const LS_LIT = /localStorage\.(?:get|set|remove)Item\(\s*['"`]([^'"`]+)['"`]/g;

function walk(d, out = []) {
  if (!fs.existsSync(d)) return out;
  for (const e of fs.readdirSync(d, { withFileTypes: true })) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) walk(p, out); else out.push(p);
  }
  return out;
}

const hits = [];
for (const f of walk(root)) {
  if (!/\.(ts|js|svelte|css|json|html)$/.test(f)) continue;
  const rel = path.relative(root, f).replace(/\\/g, '/');
  const lines = fs.readFileSync(f, 'utf8').split(/\r?\n/);
  lines.forEach((ln, i) => {
    const at = `${rel}:${i + 1}`;
    for (const [what, re] of RULES) if (re.test(ln)) hits.push(`${at} ${what}`);
    if (PATREON.test(ln) && rel !== 'lib/links.ts') hits.push(`${at} patreon link outside lib/links.ts`);
    if (COMMUNITY.test(ln) && rel !== 'lib/links.ts') hits.push(`${at} community link outside lib/links.ts`);
    for (const re of [KEY_LIT, LS_LIT]) for (const m of ln.matchAll(re)) {
      const k = m[1];
      if (!k.startsWith('antra.free.')) hits.push(`${at} storage key "${k}" not antra.free.*`);
    }
  });
}

if (hits.length) { hits.forEach((h) => console.log('FAIL', h)); console.log(`${hits.length} FAILED`); process.exit(1); }
console.log(`ok (${root} clean)`);
