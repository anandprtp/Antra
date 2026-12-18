/* Settings catalog (src/lib/settingsCatalog.ts) against the Go source: one row per JSON key of Settings
   (desktop/app_download.go), app-only rows listed apart, every choice row carries exactly the values normalize()
   keeps, naming defaults match naming.Defaults(), and the Settings view shows the "next download" note.
   Overrides (for test_settings_negctl.cjs): SETTINGS_CATALOG, SETTINGS_GO. Run: node test_settings.cjs (from frontend) */
const fs = require('fs'), path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const D = path.join(__dirname, '..');
const read = (p) => fs.readFileSync(p, 'utf8');
const catalogPath = process.env.SETTINGS_CATALOG || path.join(__dirname, 'src/lib/settingsCatalog.ts');
const goPath = process.env.SETTINGS_GO || path.join(D, 'app_download.go');

const out = esbuild.buildSync({ entryPoints: [catalogPath], bundle: true, format: 'cjs', platform: 'node', write: false, absWorkingDir: __dirname, logLevel: 'silent' });
const g = { module: { exports: {} }, console, Object, Array, String };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const C = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const same = (a, b) => JSON.stringify([...a].sort()) === JSON.stringify([...b].sort());

// Go: Settings struct tags, field -> json key
const goSrc = read(goPath);
const struct = goSrc.match(/type Settings struct \{([\s\S]*?)\n\}/)[1];
const field2key = {};
for (const m of struct.matchAll(/^\s*(\w+)\s+[\w\[\].]+\s+`json:"([^",]+)/gm)) field2key[m[1]] = m[2];
const goKeys = Object.values(field2key);
ok('read the Go struct', goKeys.length > 40, goKeys.length);

const APP = ['theme', 'custom_colours', 'artwork_theme', 'font', 'motion', 'sounds', 'sound_volume'];
const rows = C.CATALOG;
const goRows = rows.filter((r) => r.kind !== 'app');
const appRows = rows.filter((r) => r.kind === 'app');
const keys = goRows.map((r) => r.key);
ok('one row per Go key, none extra', same(keys, goKeys), { missing: goKeys.filter((k) => !keys.includes(k)), extra: keys.filter((k) => !goKeys.includes(k)) });
ok('no Go key twice', new Set(keys).size === keys.length);
ok('app-only rows are exactly the localStorage settings', same(appRows.map((r) => r.key), APP), appRows.map((r) => r.key));
ok('app rows live in Appearance', appRows.every((r) => r.area === 'appearance'));
ok('no app row shadows a Go key', !appRows.some((r) => goKeys.includes(r.key)));

const AREAS = C.AREAS.map((a) => a.id);
ok('areas as briefed', same(AREAS, ['download', 'sources', 'files', 'playlists', 'tags', 'lyrics', 'after', 'appearance', 'account', 'about']));
const KINDS = ['switch', 'segmented', 'select', 'number', 'text', 'template', 'path', 'app', 'multiselect', 'time', 'days'];
for (const r of rows) ok(`${r.key}: area, label, kind`, AREAS.includes(r.area) && typeof r.label === 'string' && r.label.trim() !== '' && KINDS.includes(r.kind), r);

// allowed values: every oneOf(...) list in app_download.go and naming.go, minus aliases normalize maps away
const naming = read(path.join(D, 'internal/naming/naming.go'));
const ALIASES = ['keep', 'hyphen', 'rename', 'keep_both', 'tags_only', 'retag'];
const allowed = {};
const sourcesGo = read(path.join(D, 'app_sources.go')); // source_mode's oneOf (custom source order)
for (const src of [goSrc, naming, sourcesGo]) {
  for (const m of src.matchAll(/oneOf\(\w+\.(\w+),([^)]*)\)/g)) {
    const key = field2key[m[1]];
    if (!key) continue;
    allowed[key] = [...new Set([...m[2].matchAll(/"([^"]*)"/g)].map((x) => x[1]))].filter((v) => !ALIASES.includes(v));
  }
}
for (const a of ALIASES) ok(`alias ${a} is still in the Go source`, naming.includes(`"${a}"`));
const fmt = read(path.join(D, 'internal/format/format.go')).match(/const \(([\s\S]*?)\)/)[1];
allowed.format = [...fmt.matchAll(/Format = "([^"]+)"/g)].map((m) => m[1]);
allowed.disabled_tags = [...read(path.join(D, 'internal/tag/tag.go')).match(/var Toggles = \[\]string\{([^}]*)\}/)[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
// source_order offers exactly Go's format.Sources, in its order (Qobuz is not a v3 source)
const goSources = [...read(path.join(D, 'internal/format/format.go')).match(/var Sources = \[\]string\{([^}]*)\}/)[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
const so = rows.find((r) => r.key === 'source_order');
ok('source_order values are format.Sources in order', so && JSON.stringify(so.values) === JSON.stringify(goSources) && !goSources.includes('qobuz'), { row: so && so.values, go: goSources });
ok('found the choice lists', Object.keys(allowed).length >= 16, Object.keys(allowed));
for (const [key, vals] of Object.entries(allowed)) {
  const r = goRows.find((x) => x.key === key);
  ok(`${key}: values are exactly what normalize keeps`, r && Array.isArray(r.values) && same(r.values, vals), { row: r && r.values, go: vals });
}
// C7 Task 1 keys: one row each in area sources, with the kind the plan names (their Go side lands in Task 1)
const SRC = { source_mode: 'segmented', source_order: 'multiselect', disabled_sources: 'multiselect', auto_sync_enabled: 'switch', auto_sync_hour: 'time', auto_sync_minute: 'time', auto_sync_days: 'days', apple_storefront: 'select' };
for (const [k, kind] of Object.entries(SRC)) { const rs = rows.filter((r) => r.key === k); ok(`${k}: one catalog row, area sources, kind ${kind}`, rs.length === 1 && rs[0].area === 'sources' && rs[0].kind === kind, rs); }
for (const r of goRows) if ((r.kind === 'segmented' || r.kind === 'select') && (key_in(allowed, r.key) || (r.values && r.values.length))) ok(`${r.key}: a choice row has Go's list`, key_in(allowed, r.key));
function key_in(o, k) { return Object.prototype.hasOwnProperty.call(o, k); }
for (const k of Object.keys(allowed)) { const r = goRows.find((x) => x.key === k); ok(`${k}: a Go choice is a switch, select or segmented row, never text`, r && ['switch', 'select', 'segmented'].includes(r.kind), r && r.kind); }
ok('segmented rows have 2-4 values', goRows.filter((r) => r.kind === 'segmented').every((r) => r.values.length >= 2 && r.values.length <= 4));
ok('every tag toggle has a label', same(C.TAGS.map((t) => t[0]), allowed.disabled_tags));

// naming defaults (Restore defaults) = naming.Defaults()
const def = naming.match(/func Defaults\(\) Prefs \{[\s\S]*?return Prefs\{([\s\S]*?)\n\t\}/)[1];
const goDef = {};
for (const m of def.matchAll(/(\w+):\s*("[^"]*"|\d+|true|false)/g)) goDef[field2key[m[1]]] = JSON.parse(m[2]);
for (const [k, v] of Object.entries(goDef)) ok(`default ${k}`, C.NAMING_DEFAULTS[k] === v, { ts: C.NAMING_DEFAULTS[k], go: v });
for (const [k, v] of Object.entries(C.NAMING_DEFAULTS)) ok(`default ${k} is a Go key with its zero or Go value`, goKeys.includes(k) && (k in goDef || v === false || v === ''), k);

// jump targets
ok('parseTarget area#key', JSON.stringify(C.parseTarget('files#title_casing')) === '{"area":"files","key":"title_casing"}');
ok('parseTarget unknown area falls back', C.parseTarget('nope').area === 'download' && C.parseTarget(undefined).key === '');

// the view: note while a job runs, no HTML from data
const view = read(path.join(__dirname, 'src/views/Settings/Settings.svelte'));
const strings = JSON.parse(read(path.join(__dirname, 'src/locales/en/settings.json')));
// I1: a waiting job keeps the settings it was added with, so the note must not promise "the next download"
ok('the note text', strings.applies_next === 'Changes apply to downloads you add from now on. Downloads already in the queue keep their settings.', strings.applies_next);
ok('the note shows while any job waits or runs', /\{#if pending\}[\s\S]*?t\('settings\.applies_next'\)/.test(view));
ok('pending = any unfinished job from the shared queue poll (no second poller)', /from '\.\.\/Downloads\/store'/.test(view) && /const pending = \$derived\(\$queue\.jobs\.some\(\(j\) => !finished\(j\)\)\)/.test(view) && !/DownloadStatus/.test(view));
ok('renders from the catalog', /CATALOG/.test(view));
ok('Appearance area mounts Task 8\'s component', /<Appearance\b/.test(view));
ok('preview comes from Go', /NamingPreview/.test(view) && !/preview\.ts/.test(view));
// WCAG 2.5.3: a named switch's accessible name still contains its visible On/Off text
const sw = read(path.join(__dirname, 'src/components/ui/Switch.svelte'));
ok('switch name keeps the visible state', /aria-label=\{name \? `\$\{name\}, \$\{label\}` : undefined\}/.test(sw) && !/aria-label=\{name \|\| undefined\}/.test(sw));
for (const f of fs.readdirSync(path.join(__dirname, 'src/views/Settings'))) ok(`${f}: no {@html}`, !read(path.join(__dirname, 'src/views/Settings', f)).includes('{@html'));

console.log(fail ? `settings: ${fail} of ${n} FAILED` : `settings: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
