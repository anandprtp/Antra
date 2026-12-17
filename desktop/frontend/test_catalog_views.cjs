/* Search / Artist / Discover views (C7 Task 9 fix round 1): the 50-release cap is wired into the picker, error texts are
   the right ones (a bad link vs a failed load), Try again cannot run twice while loading, the Discover ranks skeleton
   has its rows, the partial note offers Retry. Source checks on the real .svelte files plus the real strings.
   Run: node test_catalog_views.cjs (from frontend) */
const fs = require('fs'), path = require('path');
const src = (p) => fs.readFileSync(path.join(__dirname, 'src', p), 'utf8');
const S = src('views/Search/Search.svelte'), A = src('views/Artist/Artist.svelte'), D = src('views/Discover/Discover.svelte');
const L = JSON.parse(src('locales/en/search.json')), LD = JSON.parse(src('locales/en/discover.json'));
let fail = 0, n = 0;
const ok = (l, c) => { n++; if (!c) { fail++; console.log('FAIL', l); } };

// the cap
ok('artist picks go through togglePicks and keep its refusal', /togglePicks\([^)]*\)/.test(A) && /\.refused/.test(A));
ok('cap note shown from capNote', /capNote\(/.test(A) && /class="cap[^"]*"[^>]*role="status"/.test(A));
ok('select all is checked at the cap, not at the full total', /Math\.min\(total, MAX_PICK\)/.test(A));
// error texts
ok('a failed load says it failed', /catch \{[^}]*search\.artist\.failed/.test(A));
ok('a bad route id says the link could not be read', /who \? '' : t\('search\.artist\.bad_link'\)/.test(A));
ok('failed and bad_link differ', L.artist.failed && L.artist.bad_link && L.artist.failed !== L.artist.bad_link);
ok('failed reads as a load failure', /could not load/i.test(L.artist.failed));
// Try again disabled while loading
ok('artist retry disabled while busy', /disabled=\{busy\}[^>]*onclick=\{load\}|onclick=\{load\}[^>]*disabled=\{busy\}/.test(A));
// Search and Discover: a retry sets the loading state synchronously (createSearch/createDiscover call onstate first),
// and the retry buttons live only in the error/partial branches, so they unmount before a second click can land
ok('search retry only in the error branch', /\{:else if st\.status === 'error'\}[\s\S]{0,250}search\.retry\(\)[\s\S]{0,120}\{:else if st\.status === 'loading'\}/.test(S));
ok('discover retries only in error / done branches', /\{#if st\.status === 'done' && st\.message\}[^\n]*onclick=\{reload\}/.test(D) && /\{#if st\.status === 'error'\}\s*\n[^\n]*onclick=\{reload\}/.test(D));
// Discover skeleton and partial note
ok('ranks skeleton sets its rows', /class="ranks"[^>]*style:--rows=\{4\}/.test(D));
ok('partial note has Retry', /class="note[\s\S]{0,300}onclick=\{reload\}/.test(D));
ok('adjacent shelves share one card size', !/size="l"/.test(D));
// type sizes: no px font sizes outside the tokens
for (const [f, s] of [['Search', S], ['Artist', A], ['Discover', D]]) ok(`${f}: no raw font-size`, !/font-size:\s*(clamp|\d)/.test(s));
// wording
ok('group select-all names its group', /select_group/.test(A) && !/aria-label=\{t\('search\.artist\.select_group'/.test(A));
ok('marks visible while picking', /\.picking \.mark/.test(A));

console.log(fail ? `catalog views: ${fail} of ${n} FAILED` : `catalog views: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
