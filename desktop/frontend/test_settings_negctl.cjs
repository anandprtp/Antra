/* Negative control for test_settings.cjs: each sabotage of the catalog (or a new Go field) must make it fail,
   and the untouched files must pass. Run: node test_settings_negctl.cjs (from frontend) */
const fs = require('fs'), os = require('os'), path = require('path'), { spawnSync } = require('child_process');
const cat = fs.readFileSync(path.join(__dirname, 'src/lib/settingsCatalog.ts'), 'utf8');
const go = fs.readFileSync(path.join(__dirname, '..', 'app_download.go'), 'utf8');
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'settings-negctl-'));
function run(catalog, goSrc) {
  const c = path.join(tmp, 'catalog.ts'), g = path.join(tmp, 'app_download.go');
  fs.writeFileSync(c, catalog); fs.writeFileSync(g, goSrc);
  return spawnSync(process.execPath, [path.join(__dirname, 'test_settings.cjs')], { env: { ...process.env, SETTINGS_CATALOG: c, SETTINGS_GO: g }, encoding: 'utf8' }).status;
}
const sub = (a, b) => { if (!cat.includes(a)) throw new Error('anchor gone: ' + a); return cat.replace(a, b); };
const goSub = (a, b) => { if (!go.includes(a)) throw new Error('Go anchor gone: ' + a); return go.replace(a, b); };
const CASES = [
  ['a choice row written as text keeping its values', sub("label: 'Date format', kind: 'segmented', values: ['iso', 'year', 'dmy', 'mdy']", "label: 'Date format', kind: 'text', values: ['iso', 'year', 'dmy', 'mdy']"), go],
  ['a Go key loses its row', sub(/\n  \{ key: 'sidecar_nfo'[^\n]*/.exec(cat)[0], ''), go],
  ['a row appears twice', sub("  // Playlists", "  { key: 'replaygain', area: 'lyrics', label: 'x', kind: 'switch' },\n  // Playlists"), go],
  ['a choice loses a value', sub("'opus', 'mp3'], help: 'What", "'opus'], help: 'What"), go],
  ['an alias leaks in', sub("values: ['preserve', 'underscore', 'dash']", "values: ['preserve', 'underscore', 'dash', 'keep']"), go],
  ['a choice row turned into text', sub("label: 'Date format', kind: 'segmented', values: ['iso', 'year', 'dmy', 'mdy']", "label: 'Date format', kind: 'text'"), go],
  ['a naming default drifts', sub("track_number_padding: 2,", "track_number_padding: 3,"), go],
  ['an app row goes missing', sub(/\n  \{ key: 'sound_volume'[^\n]*/.exec(cat)[0], ''), go],
  ['a row in an unknown area', sub("area: 'download', label: 'Strict matching'", "area: 'misc', label: 'Strict matching'"), go],
  // C7 Task 12: the Sources & sync rows
  ['the source list turned into text', sub("key: 'disabled_sources', area: 'sources', label: 'Sources to skip', kind: 'multiselect'", "key: 'disabled_sources', area: 'sources', label: 'Sources to skip', kind: 'text'"), go],
  ['the sync time turned into a number', sub("key: 'auto_sync_hour', area: 'sources', label: 'Check at (hour)', kind: 'time'", "key: 'auto_sync_hour', area: 'sources', label: 'Check at (hour)', kind: 'number'"), go],
  ['the sync days turned into text', sub("key: 'auto_sync_days', area: 'sources', label: 'Check on', kind: 'days'", "key: 'auto_sync_days', area: 'sources', label: 'Check on', kind: 'text'"), go],
  ['a sync row moved out of Sources & sync', sub("key: 'auto_sync_enabled', area: 'sources'", "key: 'auto_sync_enabled', area: 'download'"), go],
  ['the storefront row goes missing', sub(/\n  \{ key: 'apple_storefront'[^\n]*/.exec(cat)[0], ''), go],
  ['the download-from choice loses Custom', sub("kind: 'segmented', values: ['auto', 'custom']", "kind: 'segmented', values: ['auto', 'any']"), go],
  ['the source priority drops Qobuz', sub("values: ['tidal', 'qobuz', 'amazon', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn']", "values: ['tidal', 'amazon', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn']"), go],
  ['the source priority out of Go order', sub("values: ['tidal', 'qobuz', 'amazon', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn']", "values: ['qobuz', 'tidal', 'amazon', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn']"), go],
  ['the source priority row goes missing', sub(/\n  \{ key: 'source_order'[^\n]*/.exec(cat)[0], ''), go],
  ['a new Go field without a row', cat, goSub('PostCommandTimeout   int    `json:"post_command_timeout"`', 'PostCommandTimeout   int    `json:"post_command_timeout"`\n\tNewThing bool `json:"new_thing"`')],
];
let fail = 0;
if (run(cat, go) !== 0) { fail++; console.log('FAIL baseline does not pass'); }
for (const [label, c, g] of CASES) { const s = run(c, g); if (s === 0) { fail++; console.log('MISSED', label); } }
fs.rmSync(tmp, { recursive: true, force: true });
console.log(fail ? `settings negctl: ${fail} FAILED` : `settings negctl: ${CASES.length}/${CASES.length} caught`);
process.exit(fail ? 1 : 0);
