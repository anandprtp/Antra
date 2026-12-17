/* C6 Task 9 wiring: the shell routes signed-out/first-run to Get started, runs the one queue poll, feeds the sponsor toast,
 * the cover light and the sidebar count, and the palette hand-overs reach their views. Source checks plus a sabotage pass
 * (each sabotage must turn a check red). */
const fs = require('fs'), path = require('path');
const R = (p) => fs.readFileSync(path.join(__dirname, p), 'utf8');
const files = { app: 'src/App.svelte', dl: 'src/views/Downloads/Downloads.svelte', set: 'src/views/Settings/Settings.svelte',
  dot: 'src/components/shell/GatewayDot.svelte', main: 'src/main.ts', win: 'src/lib/api/window.ts', start: 'src/views/Start/Start.svelte',
  group: 'src/components/downloads/Group.svelte' };

function walk(d, out = []) {
  for (const e of fs.readdirSync(d, { withFileTypes: true })) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) walk(p, out); else if (/\.(ts|svelte)$/.test(e.name)) out.push(p);
  }
  return out;
}

function checks(src) {
  const c = [];
  const ok = (name, v) => c.push([name, !!v]);
  const all = walk(path.join(__dirname, 'src')).map((p) => [path.relative(__dirname, p).split(path.sep).join('/'), fs.readFileSync(p, 'utf8')]);
  ok('old views gone', !/SignIn|UsageChip|legacy\.css/.test(src.app) && !all.some(([p]) => /Stub\.svelte$|SignIn\.svelte$|UsageChip|legacy\.css/.test(p)));
  // C7 Task 13: every route mounts its real view; no stub is left anywhere
  ok('every C7 route mounts its view', ['Search', 'Discover', 'MyLibrary', 'Local', 'History', 'Tools'].every((v) => new RegExp(`import ${v} from './views/${v}/${v}\\.svelte'`).test(src.app) && new RegExp(`<${v} />`).test(src.app)) && !/Stub/.test(src.app));
  ok('another artist reloads the picker', /\{#key \$route\.id\}<Artist id=\{\$route\.id\} \/>\{\/key\}/.test(src.app));
  ok('the import prompt is mounted once, at start', (src.app.match(/<ImportPrompt auto ondone=\{refresh\} \/>/g) || []).length === 1 && all.filter(([, s]) => /<ImportPrompt auto/.test(s)).length === 1);
  ok('file drop registered with Wails (T11-A)', /OnFileDrop\(\(\) => \{\}, false\)/.test(src.app));
  ok('a pasted artist link opens the artist route (C7-R15)', /const open = \(\) => go\('artist', artists\[0\]\)/.test(src.dl) && /!releases\.length && !linkErrors\.length\) \{ text = ''; open\(\);/.test(src.dl) && /r\.Releases \|\| r\.Junk \|\| r\.Errors \|\| r\.Artists/.test(src.dl));
  ok('a podcast previews in the episode picker', /\{#if r\.Kind === 'podcast'\}<EpisodePicker release=\{r\}/.test(src.dl));
  ok('signed out or first run shows Get started', /const inApp = \$derived\(!!acct\?\.signedIn && !firstRun\)/.test(src.app) && /\{#if !inApp \|\| \$route\.name === 'start'\}/.test(src.app));
  ok('first run decided by needsFirstRun', /firstRun = needsFirstRun\(/.test(src.app));
  ok('Get started hands back to the shell', /<Start ondone=\{refresh\}/.test(src.app) && /ondone\(\)/.test(src.start));
  ok('palette only signed in, with sign out', /\{#if paletteOpen && inApp\}<Palette .*onsignout=\{leave\}/.test(src.app));
  ok('one queue poll, started by the shell', /downloads\.start\(\)/.test(src.app) && !/downloads\.start\(/.test(src.set) && all.filter(([, s]) => /\bDownloadStatus\(/.test(s)).map(([p]) => p).join() === 'src/views/Downloads/store.ts');
  ok('job ends feed the sponsor toast', /downloads\.onEnd\([\s\S]*?jobFinished\(busy\)/.test(src.app));
  ok('cover light takes only https art (M9)', /return art\.startsWith\('https:\/\/'\) \? art : undefined/.test(src.app));
  ok('the minute account refresh skips a hidden window (M11)', /setInterval\(\(\) => \{ if \(!document\.hidden\) void refresh\(\); \}, 60_000\)/.test(src.app));
  ok('BrowserOpenURL is used only by account.ts (M5)', all.filter(([, s]) => /BrowserOpenURL/.test(s)).map(([p]) => p).sort().join() === 'src/lib/account.ts,src/lib/api/index.ts');
  ok('only jobs that saved something feed the sponsor toast (I3)', /if \(sponsorWorthy\(j\)\) jobFinished\(busy\)/.test(src.app));
  ok('a failed enqueue goes through queueErrorCopy and can pick a folder (I4)', /const c = queueErrorCopy\(e\)/.test(src.dl) && /c\.folder \?/.test(src.dl) && /pickLibrary\(\)/.test(src.dl));
  ok('no_library banner offers the folder picker (I3)', /b\.reason === 'no_library'\}<button[^\n]*chooseFolder/.test(src.dl));
  ok('cover light follows the running or newest finished job', /startArtworkTheme\(\(\) => \{[\s\S]*?state === 'running'[\s\S]*?find\(finished\)/.test(src.app));
  ok('sidebar counts unfinished jobs', /<Sidebar downloads=\{waiting\}/.test(src.app) && /!finished\(j\)\)\.length/.test(src.app));
  ok('gateway dot in the title strip only in the app', /\{#snippet status\(\)\}\{#if inApp\}<GatewayDot \/>/.test(src.app));
  ok('gateway asked at most every 30 s and only while visible', /visibilityState !== 'visible' \|\| Date\.now\(\) - last < 29_000/.test(src.dot) && /GatewayStatus\(\)/.test(src.dot));
  ok('Downloads takes the palette link and commands', /pendingLink\.subscribe\(\(l\) => \{ if \(l\) \{ pendingLink\.set\(null\); text = l; preview\(\);/.test(src.dl) && /pendingCmd\.subscribe/.test(src.dl) && /logOpen = true/.test(src.dl));
  ok('Settings takes the palette flash', /flashSetting\.subscribe/.test(src.set) && /const k = flashKey \?\? where\.key/.test(src.set));
  ok('fonts applied at start', /initFont\(\)/.test(src.main));
  ok('frameless window draws its buttons', /export const FRAMELESS = true/.test(src.win));
  ok('nothing listens to download:* events', !all.some(([, s]) => /EventsOn\(['"]download:/.test(s)));
  ok('cover light stopped on teardown', /return \(\) => \{[^}]*stopArtworkTheme\(\)/.test(src.app));
  ok('gateway dot uses theme colours', !/#[0-9a-f]{3,6}/i.test(src.dot) && /var\(--positive\)/.test(src.dot) && /var\(--caution\)/.test(src.dot));
  ok('gateway guard below the timer period', /last < 29_000/.test(src.dot) && /setInterval\(ask, 30_000\)/.test(src.dot));
  ok('a step change focuses the new heading', /shownStep !== step\) void tick\(\)\.then\(\(\) => document\.getElementById\('fr-step'\)\?\.focus\(\)\)/.test(src.start) && (src.start.match(/id="fr-step" class="t-20" tabindex="-1"/g) || []).length === 2);
  ok('an all-skipped job reads already in library', /job\.counts\.done === 0 && job\.counts\.skipped > 0 \? t\('downloads\.job\.in_library'\)/.test(src.group));
  return c;
}

const src = Object.fromEntries(Object.entries(files).map(([k, p]) => [k, R(p)]));
const base = checks(src);
let fail = 0;
for (const [n, v] of base) { if (!v) { fail++; console.log('FAIL', n); } }
const sab = [
  ['app', '!!acct?.signedIn && !firstRun', '!!acct?.signedIn'],
  ['app', 'jobFinished(busy)', 'void busy'],
  ['app', 'if (sponsorWorthy(j)) jobFinished(busy)', 'jobFinished(busy)'],
  ['dl', 'const c = queueErrorCopy(e)', 'const c = { text: "x", folder: false }'],
  ['app', 'downloads.start();', ''],
  ['app', "find((j) => j.state === 'running')", 'find(() => false)'],
  ['dot', "visibilityState !== 'visible' || ", ''],
  ['dl', 'pendingLink.set(null); text = l; preview();', 'pendingLink.set(null);'],
  ['set', 'flashKey ?? where.key', 'where.key'],
  ['main', 'initFont()', ''], // no newline in the anchor: checkouts may be CRLF
  ['app', '{#if paletteOpen && inApp}', '{#if paletteOpen}'],
  ['app', 'offEnd(); stopArtworkTheme();', 'offEnd();'],
  ['dot', 'var(--positive)', '#3fbf7f'],
  ['dot', 'last < 29_000', 'last < 30_000'],
  ['start', "shownStep !== step) void tick()", "shownStep !== step && false) void tick()"],
  ['group', "? t('downloads.job.in_library')", "? t('downloads.job.saved')"],
  ['set', 'void load(); return', 'void load(); downloads.start(); return'],
  ['app', "<Search />", '<SearchStub />'],
  ['app', '{#key $route.id}<Artist id={$route.id} />{/key}', '<Artist id={$route.id} />'],
  ['app', '<ImportPrompt auto ondone={refresh} />', ''],
  ['app', 'OnFileDrop(() => {}, false);', ''],
  ['dl', "const open = () => go('artist', artists[0]);", 'const open = () => {};'],
  ['dl', ' || r.Artists) show(r)', ') show(r)'],
  ['dl', "{#if r.Kind === 'podcast'}<EpisodePicker", "{#if false}<EpisodePicker"],
];
let caught = 0;
for (const [k, a, b] of sab) {
  if (!src[k].includes(a)) { fail++; console.log('NO-OP sabotage', a); continue; }
  const red = checks({ ...src, [k]: src[k].replace(a, b) }).some(([, v]) => !v);
  if (red) caught++; else { fail++; console.log('MISSED sabotage', a); }
}
console.log(fail ? `shell wiring: ${fail} FAILED` : `shell wiring: ${base.length}/${base.length} ok, ${caught}/${sab.length} sabotages caught`);
process.exit(fail ? 1 : 0);
