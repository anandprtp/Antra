/* Custom colours (src/lib/usertheme.ts): only `--token: value;` for ui.css :root tokens, colours or lengths; anything
   hostile refuses the whole text; applied as one <style> by textContent; saved under antra.free.usertheme.
   Run: node test_usertheme.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const code = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/usertheme.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
const box = { module: { exports: {} }, console, RegExp, String, JSON, Set, parseFloat };
vm.runInNewContext(code, box);
const UT = box.module.exports;
const results = [];
const expect = (name, cond) => results.push([name, !!cond]);
const accepts = (txt) => UT.parseTheme(txt).errors.length === 0;

expect('saved under antra.free.usertheme', UT.THEME_KEY === 'antra.free.usertheme');
const rootBlock = /:root\s*\{([^}]*)\}/.exec(fs.readFileSync(path.join(__dirname, 'src/styles/ui.css'), 'utf8'))[1];
const tokens = new Set([...rootBlock.matchAll(/(--[a-z0-9-]+)\s*:/g)].map((m) => m[1]));
[...UT.COLOR_TOKENS, ...UT.RADIUS_TOKENS].forEach((tk) => expect(`${tk} is defined in ui.css :root`, tokens.has(tk)));

const good = UT.parseTheme('--ground: #0b0b10;\n--ink-2: oklch(.8 .02 250);\n--surface: rgb(10, 20, 30);\n--raised: hsl(210 20% 12% / .9);\n--r-cover-m: 4px;\n--r-pill: 0;');
expect('six good lines parse', good.errors.length === 0 && good.decls.length === 6);
expect('value kept trimmed', good.decls[1][1] === 'oklch(.8 .02 250)');
expect('all hex lengths', ['#fff', '#ffff', '#a1b2c3', '#a1b2c3d4'].every((h) => accepts(`--ink: ${h};`)));
expect('rgba, oklab, deg', ['rgba(1,2,3,.5)', 'oklab(.5 .1 -.1)', 'hsl(120deg 50% 50%)'].every((v) => accepts(`--ink: ${v};`)));
expect('blank text is fine and empty', accepts('') && accepts(' \n ') && UT.parseTheme('').decls.length === 0);
expect('an exported file re-imports', UT.parseTheme(UT.fileOf(good.decls)).decls.length === 6);
expect('css is one high-specificity :root rule', UT.cssOf(good.decls).startsWith(':root:root:root{--ground:#0b0b10;') && UT.cssOf([]) === '');

const HOSTILE = [
  '--ground: url(https://evil.example/x.png);', '--ground: URL( "x" );', '--ground: #000; } body { display: none; } :root {',
  '@import url(x);', '@font-face { src: url(x) }', '--ground: expression(alert(1));', '--ground: #000;</style><script>alert(1)</script>',
  '</STYLE><img src=x onerror=alert(1)>', '--ground: \23 000;', '--ground: #000 !important;', '--ground: red;', '--ground: var(--ink);',
  '--ground: rgb(var(--x), 0, 0);', '--ground: calc(1px + 1px);', '--ground: #00g;', '--ground: #0000000;', 'color: red;',
  '--light: #f00;', '--font: Comic Sans;', '--fs-14: 40px;', '--r-cover-m: #fff;', '--r-cover-m: 2000px;', '--ink: 10px;',
  '--ground: #000', '--ground #000;', '--ground: #000; --ground: #111;', '--ground: /* c */ #000;', "--ground: '#000';",
  '--ground: #000; tail', '--ground: rgb(1,2);', '--ground: rgb(1,2,3,4,5);', 'z'.repeat(9000),
];
HOSTILE.forEach((h) => { const r = UT.parseTheme(h); expect(`refuses ${h.slice(0, 40)}`, r.errors.length > 0 && r.decls.length === 0); });
expect('one bad line drops the good ones', UT.parseTheme('--ground: #000;\n--ink: url(x);').decls.length === 0);
expect('error names the token', UT.parseTheme('--nope: #000;').errors[0].includes('--nope'));

function doc() {
  const byId = new Map(), head = { kids: [], appendChild(e) { this.kids.push(e); byId.set(e.id, e); } };
  return { head, getElementById: (id) => byId.get(id) || null,
    createElement: () => ({ id: '', textContent: '', remove() { byId.delete(this.id); head.kids = head.kids.filter((k) => k !== this); } }) };
}
function store(v) { const m = new Map(v === undefined ? [] : [[UT.THEME_KEY, v]]); return { m, getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, x) => m.set(k, String(x)), removeItem: (k) => m.delete(k) }; }
const d = doc(), s = store();
expect('save applies and stores', UT.saveUserTheme('--ground: #101010;', s, d).length === 0 && d.getElementById(UT.STYLE_ID).textContent === ':root:root:root{--ground:#101010;}' && s.m.get(UT.THEME_KEY) === '--ground: #101010;');
expect('a refused save changes nothing', UT.saveUserTheme('--ground: url(x);', s, d).length > 0 && s.m.get(UT.THEME_KEY) === '--ground: #101010;');
UT.saveUserTheme('--ink: #eee;', s, d);
expect('one style element only', d.head.kids.length === 1);
UT.resetUserTheme(s, d);
expect('reset removes style and storage', !d.getElementById(UT.STYLE_ID) && !s.m.has(UT.THEME_KEY));
const d2 = doc(); UT.applyUserTheme(store('--surface: #222;'), d2);
expect('startup applies a clean saved text', d2.getElementById(UT.STYLE_ID)?.textContent === ':root:root:root{--surface:#222;}');
const d3 = doc(); UT.applyUserTheme(store('--surface: #222;} body{display:none'), d3);
expect('startup ignores a tampered saved text', !d3.getElementById(UT.STYLE_ID));

const bad = results.filter(([, p]) => !p);
bad.forEach(([n]) => console.log('FAIL', n));
console.log(bad.length ? `usertheme: ${bad.length} of ${results.length} FAILED` : `usertheme: ${results.length}/${results.length} ok`);
process.exit(bad.length ? 1 : 0);
