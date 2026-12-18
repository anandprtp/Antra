/* Sidebar icon rail (src/lib/rail.ts): starts open, remembered under antra.free.rail, sets data-rail on the root,
   survives blocked storage. The Antra mark in the title strip folds it and sits on the rail's icon axis; the community
   links (lib/links.ts) sit top right and, labelled, under the sidebar's light/dark switch.
   Run: node test_rail.cjs (from frontend). ANTRA_SRC points at another src tree (test_rail_negctl.cjs). */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const SRC = process.env.ANTRA_SRC || path.join(__dirname, 'src');
const bundle = (contents) => esbuild.buildSync({ stdin: { contents, resolveDir: SRC, loader: 'ts' }, nodePaths: [path.join(__dirname, 'node_modules')],
  bundle: true, format: 'cjs', platform: 'node', write: false, logLevel: 'silent' }).outputFiles[0].text;
const box = { module: { exports: {} }, console, Object, Array, Set, Map, Promise, JSON, String };
vm.runInNewContext(bundle("export * from './lib/rail.ts'; export { get } from 'svelte/store';"), box);
const R = box.module.exports;
const results = [];
const expect = (name, cond) => results.push([name, !!cond]);
const memory = () => { const kv = {}; return { kv, getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } }; };
const src = (f) => fs.readFileSync(path.join(SRC, f), 'utf8').replace(/\r\n/g, '\n');

expect('key is antra.free.rail', R.RAIL_KEY === 'antra.free.rail');
const st = memory(), html = { dataset: {} };
const a = R.createRail({ storage: st, root: html });
expect('open by default, no attribute', R.get(a.rail) === false && html.dataset.rail === undefined);
a.toggle();
expect('folding sets the attribute and stores 1', R.get(a.rail) && html.dataset.rail === '' && st.kv[R.RAIL_KEY] === '1');
const html2 = { dataset: {} }, b = R.createRail({ storage: st, root: html2 });
expect('a restart comes back folded', R.get(b.rail) && html2.dataset.rail === '');
b.set(false);
expect('unfolding clears it and stores 0', html2.dataset.rail === undefined && st.kv[R.RAIL_KEY] === '0');
const deny = { getItem() { throw new Error('x'); }, setItem() { throw new Error('x'); } };
let crashed = false; const c = R.createRail({ storage: deny, root: { dataset: {} } });
try { c.toggle(); } catch { crashed = true; }
expect('blocked storage never throws and still folds', !crashed && R.get(c.rail));

const css = src('styles/ui.css');
expect('ui.css narrows --side-w under data-rail', css.includes(':root[data-rail] { --side-w: 64px; }'));
const side = src('components/shell/Sidebar.svelte'), strip = src('components/shell/TitleStrip.svelte'), app = src('App.svelte');
expect('labels, counts and the link rows hide in the rail', side.includes(':global(:root[data-rail]) :is(.label, .count, .ext) { display: none; }'));

// the mark is the fold button, only in the app, and says which way it goes
expect('App hands the fold to the title strip only in the app', app.includes('fold={inApp}'));
expect('the mark folds the sidebar', /<button class="brand fold"[^>]*onclick=\{toggleRail\}/.test(strip));
expect('the mark says expanded and its label follows the state', strip.includes('aria-expanded={!$rail} aria-label={foldLabel}')
  && strip.includes("const foldLabel = $derived($rail ? t('shell.nav.unfold') : t('shell.nav.fold'));"));
// on the icon axis: the rail's buttons are 44px after 10px of padding, so the mark's 44px button after 10px too
expect('sidebar rail rows are 44px after 10px padding', side.includes(':global(:root[data-rail]) .side { width: 64px; padding: 8px 10px; align-items: center; }')
  && side.includes(':global(:root[data-rail]) .row { width: 44px; justify-content: center;'));
expect('folded, the mark is a 44px centred button after 10px padding', strip.includes(':global(:root[data-rail]) .strip:not(.mac):has(.fold) { padding-left: 10px; }')
  && strip.includes(':global(:root[data-rail]) .strip:not(.mac) .brand.fold { width: 44px; margin-right: 2px; padding: 0; justify-content: center; }'));
// width never forces the rail: a forced rail made both fold buttons do nothing at 150% scaling (owner 2026-12-19)
expect('no width-forced rail anywhere', !/max-width:\s*1100px/.test(side) && !/max-width:\s*1100px/.test(strip));
const n1 = R.createRail({ storage: memory(), root: { dataset: {} }, narrow: true });
expect('a narrow window starts folded when nothing is stored', R.get(n1.rail) === true);
const st0 = memory(); st0.setItem(R.RAIL_KEY, '0');
expect('a stored choice beats the narrow default', R.get(R.createRail({ storage: st0, root: { dataset: {} }, narrow: true }).rail) === false);
const fb = side.indexOf('onclick={toggleRail}');
expect('the sidebar has its own fold button above Settings', fb > 0 && fb < side.indexOf("go('settings')") && side.indexOf("panel-left-open") > 0);
expect('open, mark and icons both centre at 29px (12 + 7 + 10, 12 + 8 + 9)', strip.includes('.strip:not(.mac):has(.fold) { padding-left: 12px; }')
  && strip.includes('padding: 0 6px 0 7px;') && side.includes('padding: 8px 12px 12px;') && side.includes('height: 36px; padding: 0 8px;'));

// the community links
box.module = { exports: {} };
vm.runInNewContext(bundle("export * from './lib/links.ts';"), box);
const L = box.module.exports;
const shell = JSON.parse(src('locales/en/shell.json'));
expect('four links in order: GitHub, Patreon, Telegram, Discord', JSON.stringify(L.COMMUNITY.map((l) => l.id)) === '["github","patreon","telegram","discord"]');
expect('the repo is anandprtp/Antra', L.GITHUB_URL === 'https://github.com/anandprtp/Antra');
expect('Patreon is the one PATREON_URL', L.COMMUNITY[1].url === L.PATREON_URL);
expect('Telegram and Discord are the v2 invites', L.TELEGRAM_URL === 'https://t.me/antraaverse' && L.DISCORD_URL === 'https://discord.gg/gAJ3QymUta');
expect('every link is plain https', L.COMMUNITY.every((l) => /^https:\/\/[a-z0-9.-]+\//.test(l.url)));
const icons = src('lib/icons.ts');
expect('every link has a label and an icon', L.COMMUNITY.every((l) => typeof shell.links?.[l.id] === 'string' && icons.includes(`"${l.icon}":`)));
for (const [name, s] of [['title strip', strip], ['sidebar', side]])
  expect(`the ${name} lists them and opens them through OpenExternal`, s.includes('{#each COMMUNITY as l}') && s.includes('onclick={() => void OpenExternal(l.url).catch(() => {})}'));

// the light/dark switch flips what shows now
const kv = {}, dataset = {};
const tbox = { module: { exports: {} }, console, document: { documentElement: { dataset } },
  localStorage: { getItem: (k) => (k in kv ? kv[k] : null), setItem: (k, v) => { kv[k] = String(v); } } };
vm.runInNewContext(bundle("export * from './lib/theme.ts';"), tbox);
const T = tbox.module.exports;
T.toggleScheme();
expect('dark (the default) switches to light', kv['antra.free.theme'] === 'light' && dataset.theme === 'light');
T.toggleScheme();
expect('light switches back to dark', kv['antra.free.theme'] === 'dark' && dataset.theme === 'dark');
T.setThemePref('plum'); T.toggleScheme();
expect('a light named theme switches to dark', kv['antra.free.theme'] === 'dark' && dataset.palette === undefined);
expect('the sidebar switch shows the scheme it goes to', side.includes("<Icon name={$theme === 'dark' ? 'sun' : 'moon'} size={18} />")
  && side.includes('onclick={toggleScheme}') && shell.scheme?.to_light && shell.scheme?.to_dark);

const bad = results.filter(([, p]) => !p);
bad.forEach(([n]) => console.log('FAIL', n));
console.log(bad.length ? `rail: ${bad.length} of ${results.length} FAILED` : `rail: ${results.length}/${results.length} ok`);
process.exit(bad.length ? 1 : 0);
