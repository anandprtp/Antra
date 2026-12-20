/* Negative controls for test_rail.cjs and the community-link rule of test_public_clean.cjs: each mutation of a COPY of
   src must make its test fail. A mutation whose anchor is gone is reported, never counted.
   Run: node test_rail_negctl.cjs (from frontend). */
const fs = require('fs'), os = require('os'), path = require('path'), cp = require('child_process');
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'railneg-'));
fs.cpSync(path.join(__dirname, 'src'), path.join(tmp, 'src'), { recursive: true });
const RAIL = 'test_rail.cjs', CLEAN = 'test_public_clean.cjs';
const MUT = [
  ['lib/rail.ts', 'the state is not remembered', "try { st?.setItem(RAIL_KEY, v ? '1' : '0'); }", 'try { }', RAIL],
  ['lib/rail.ts', 'folding no longer sets data-rail', 'if (v) o.root.dataset.rail = \'\';', 'if (v) {}', RAIL],
  ['App.svelte', 'the mark folds nothing in the app', ' fold={inApp} user=', ' user=', RAIL],
  ['components/shell/Sidebar.svelte', 'the sidebar fold button is gone', '<button class="row" onclick={toggleRail}', '<button class="row" onclick={() => {}}', RAIL],
  ['lib/rail.ts', 'the narrow default is ignored', 'let on = !!o.narrow;', 'let on = false;', RAIL],
  ['lib/rail.ts', 'the narrow default beats a stored choice', "if (v === '1' || v === '0') on = v === '1';", "if (v === '1') on = true;", RAIL],
  ['components/shell/Sidebar.svelte', 'width forces the rail again', '  :global(:root[data-rail]) .rule { width: 28px; margin: 6px auto; }', '  :global(:root[data-rail]) .rule { width: 28px; margin: 6px auto; }\n  @media (max-width: 1100px) { .label { display: none; } }', RAIL],
  ['components/shell/TitleStrip.svelte', 'the mark no longer toggles', 'onclick={toggleRail}', 'onclick={() => {}}', RAIL],
  ['components/shell/TitleStrip.svelte', 'no aria-expanded on the mark', 'aria-expanded={!$rail} ', '', RAIL],
  ['components/shell/TitleStrip.svelte', 'the folded mark is off the icon axis again', ':global(:root[data-rail]) .strip:not(.mac):has(.fold) { padding-left: 10px; }', '', RAIL],
  ['components/shell/TitleStrip.svelte', 'the open mark drifts left of the icons', 'padding: 0 6px 0 7px;', 'padding: 0 6px 0 0;', RAIL],
  ['components/shell/TitleStrip.svelte', 'the top-right links are gone', '{#each COMMUNITY as l}', '{#each [] as l}', RAIL],
  ['components/shell/Sidebar.svelte', 'the link rows stay in the rail', ':is(.label, .count, .ext) { display: none; }', ':is(.label, .count) { display: none; }', RAIL],
  ['components/shell/Sidebar.svelte', 'a link opened without OpenExternal', 'onclick={() => void OpenExternal(l.url).catch(() => {})}', 'onclick={() => window.open(l.url)}', RAIL],
  ['components/shell/Sidebar.svelte', 'the light/dark switch does nothing', 'onclick={toggleScheme}', 'onclick={() => {}}', RAIL],
  ['lib/theme.ts', 'the switch keeps the scheme', "=== 'dark' ? 'light' : 'dark'", "=== 'dark' ? 'dark' : 'light'", RAIL],
  ['lib/links.ts', 'a link loses https', "'https://t.me/antraaverse'", "'http://t.me/antraaverse'", RAIL],
  ['lib/links.ts', 'Patreon is its own copy, not PATREON_URL', "{ id: 'patreon', url: PATREON_URL,", "{ id: 'patreon', url: 'https://patreon.com/x',", RAIL],
  ['lib/links.ts', 'a link with no label', "{ id: 'discord',", "{ id: 'discord2',", RAIL],
  ['locales/en/shell.json', 'a link label is gone', '"telegram": "Join on Telegram",', '', RAIL],
  ['lib/icons.ts', 'a link icon is gone', '"messages-square":', '"messages-squar":', RAIL],
  ['views/Settings/About.svelte', 'a Discord invite outside lib/links.ts', '<script lang="ts">', '<script lang="ts">\n  // https://discord.gg/abc', CLEAN],
  ['views/Settings/About.svelte', 'a Telegram link outside lib/links.ts', '<script lang="ts">', '<script lang="ts">\n  // https://t.me/abc', CLEAN],
  ['views/Settings/About.svelte', 'the repo link outside lib/links.ts', '<script lang="ts">', '<script lang="ts">\n  // https://github.com/anandprtp/Antra', CLEAN],
];
const run = (test) => cp.spawnSync('node', test === CLEAN ? [path.join(__dirname, test), path.join(tmp, 'src')] : [path.join(__dirname, test)],
  { env: { ...process.env, ANTRA_SRC: path.join(tmp, 'src') }, encoding: 'utf8' });
let caught = 0, total = 0, bad = 0;
for (const [file, name, from, to, test] of MUT) {
  total++;
  const f = path.join(tmp, 'src', file);
  const orig = fs.readFileSync(f, 'utf8');
  const norm = orig.replace(/\r\n/g, '\n'); // the sources are CRLF on Windows checkouts; the anchors are written with \n
  if (!norm.includes(from)) { console.log('NO-OP (anchor missing):', name); bad++; continue; }
  fs.writeFileSync(f, norm.replace(from, to));
  const r = run(test);
  fs.writeFileSync(f, orig);
  if (r.status === 1) caught++; else { console.log('MISSED:', name, r.status === 0 ? '' : (r.stderr || '').split('\n')[0]); bad++; }
}
const green = run(RAIL).status === 0 && run(CLEAN).status === 0;
fs.rmSync(tmp, { recursive: true, force: true });
console.log(`rail negctl: ${caught}/${total} caught; green after: ${green}` + (bad ? `, ${bad} problem(s)` : ''));
process.exit(bad || !green ? 1 : 0);
