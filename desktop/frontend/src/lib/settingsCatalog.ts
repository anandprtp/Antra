// One table of every setting row (C6-R4): the settings screen renders from it and the command palette searches it.
// One row per JSON key of Go's Settings (desktop/app_download.go); `values` are exactly what normalize() keeps.
// Rows of kind 'app' live in localStorage (C6-R13); Task 8's Appearance component renders them.
// test_settings.cjs checks this table against the Go source.
export type SettingRow = {
  key: string; area: string; label: string;
  kind: 'switch' | 'segmented' | 'select' | 'number' | 'text' | 'template' | 'path' | 'app' | 'multiselect' | 'time' | 'days';
  values?: string[]; help?: string;
};

/** Settings areas, in screen order. */
export const AREAS = [
  { id: 'download', label: 'Download', lead: 'What to ask for and how strictly to match it.' },
  { id: 'sources', label: 'Sources & sync', lead: 'Which sources to use, and when tracked playlists are checked.' },
  { id: 'files', label: 'Files & names', lead: 'Where music goes and what the folders and files are called.' },
  { id: 'playlists', label: 'Playlists', lead: 'How playlist downloads are kept.' },
  { id: 'tags', label: 'Tags & covers', lead: 'What is written into each file, and the pictures saved beside it.' },
  { id: 'lyrics', label: 'Lyrics & extras', lead: 'Lyrics, loudness, checks and extra files.' },
  { id: 'after', label: 'After download', lead: 'Run your own command when a download finishes.' },
  { id: 'appearance', label: 'Appearance', lead: 'How Antra looks, moves and sounds.' },
  { id: 'account', label: 'Account', lead: 'Your sign-in and the connection to Antra.' },
  { id: 'about', label: 'About', lead: '' },
] as const;

/** Tag ids a user may switch off (Go tag.Toggles), with their labels. */
export const TAGS: [string, string][] = [
  ['title', 'Title'], ['artist', 'Artist'], ['album', 'Album'], ['album_artist', 'Album artist'], ['cover', 'Cover'],
  ['track_number', 'Track number'], ['track_total', 'Track total'], ['disc_number', 'Disc number'], ['date', 'Date'],
  ['year', 'Year'], ['genre', 'Genre'], ['label', 'Label'], ['composer', 'Composer'], ['isrc', 'ISRC'],
  ['barcode', 'Barcode'], ['iswc', 'ISWC'], ['spotify_id', 'Spotify id'], ['audio_traits', 'Audio traits'],
  ['advisory', 'Explicit flag'], ['lyrics', 'Lyrics'], ['synced_lyrics', 'Synced lyrics'],
];

/** Go naming.Defaults() plus remove_album_version (false): "Restore defaults" in Files & names sets these. */
export const NAMING_DEFAULTS: Record<string, string | number | boolean> = {
  folder_structure_template: '{album_artist}/{year} - {album}/',
  album_track_filename_template: '{track} - {title}',
  single_track_filename_template: '{artist} - {title}',
  single_track_structure: 'album',
  multi_disc_handling: 'prefix',
  track_number_padding: 2,
  illegal_character_replacement: '_',
  whitespace_handling: 'preserve',
  title_casing: 'nothing',
  artist_casing: 'nothing',
  featured_artists_mode: 'nothing',
  remove_album_version: false,
  remove_duplicate_artists: true,
  multi_artist_separator: 'default',
  album_various_artists: true,
  filename_conflict_behavior: 'skip',
};

/** Tokens the naming templates accept (Go naming's field map). */
export const TOKENS = ['artist', 'album_artist', 'album', 'title', 'track', 'disc', 'year', 'date', 'genre', 'label',
  'composer', 'isrc', 'upc', 'codec', 'quality', 'explicit', 'track_total', 'disc_total', 'playlist', 'position', 'owner',
  'main_artists', 'feat_artists', 'all_artists', 'type', 'today'];

const LABELS: Record<string, string> = {
  flac: 'FLAC (best available)', flac24: 'FLAC 24-bit', flac16: 'FLAC 16-bit', alac: 'ALAC (best available)', alac24: 'ALAC 24-bit', alac16: 'ALAC 16-bit', aac: 'AAC', opus: 'Opus', mp3: 'MP3',
  smart_dedup: 'Smart dedupe', full_albums: 'Full albums',
  skip: 'Skip it', overwrite: 'Overwrite', append_counter: 'Keep both', tag_only: 'Update tags only',
  album: 'Album folder', file: 'Just the file',
  prefix: 'Disc in the number (209)', dash: 'Disc dash number (2-09)', track_only: 'Track number only',
  offset: 'Count on across discs', folder: 'A folder per disc',
  preserve: 'Keep', underscore: 'Underscores', dash_ws: 'Dashes',
  nothing: 'As they are', lower: 'lower case', upper: 'UPPER CASE', start: 'Start Case', sentence: 'Sentence case',
  remove: 'Remove', move: 'Into the title',
  default: 'Default', comma: 'Comma', semicolon: 'Semicolon', slash: 'Slash',
  playlist_folder: 'Playlist folder', library: 'Into the library',
  ask: 'Ask', auto: 'Remove', off: 'Leave',
  iso: '2024-05-03', year: '2024', dmy: '03-05-2024', mdy: '05-03-2024',
  jpg: 'JPEG', png: 'PNG', both: 'Both',
  track: 'Each track', batch: 'Each download',
};

const CASING = ['nothing', 'lower', 'upper', 'start', 'sentence'];

export const CATALOG: SettingRow[] = [
  // Download
  { key: 'format', area: 'download', label: 'Format', kind: 'select', values: ['flac', 'flac24', 'flac16', 'alac', 'alac24', 'alac16', 'aac', 'opus', 'mp3'], help: 'What each track is saved as.' },
  { key: 'allow_16bit_fallback', area: 'download', label: 'Allow 16-bit', kind: 'switch', help: 'When 24-bit is asked for but only 16-bit exists, keep the 16-bit copy.' },
  { key: 'prefer_explicit', area: 'download', label: 'Prefer explicit versions', kind: 'switch', help: 'Pick the explicit version when both exist.' },
  { key: 'strict_matching', area: 'download', label: 'Strict matching', kind: 'switch', help: 'Skip a track rather than take a close match.' },
  // Files & names
  { key: 'library', area: 'files', label: 'Music folder', kind: 'path', help: 'Where downloads are saved.' },
  { key: 'library_mode', area: 'files', label: 'Library mode', kind: 'segmented', values: ['smart_dedup', 'full_albums'], help: 'Smart dedupe keeps one copy of a song; full albums keep every album whole.' },
  { key: 'filename_conflict_behavior', area: 'files', label: 'When a file exists', kind: 'select', values: ['skip', 'overwrite', 'append_counter', 'tag_only'] },
  { key: 'folder_structure_template', area: 'files', label: 'Folder template', kind: 'template', help: 'A "/" makes a folder. Empty means no folders.' },
  { key: 'album_track_filename_template', area: 'files', label: 'Album track name', kind: 'template' },
  { key: 'single_track_filename_template', area: 'files', label: 'Single name', kind: 'template' },
  { key: 'single_track_structure', area: 'files', label: 'Singles go', kind: 'segmented', values: ['album', 'file'] },
  { key: 'multi_disc_handling', area: 'files', label: 'Multi-disc albums', kind: 'select', values: ['prefix', 'dash', 'track_only', 'offset', 'folder'] },
  { key: 'track_number_padding', area: 'files', label: 'Track number digits', kind: 'number', help: '2 gives 09, 3 gives 009.' },
  { key: 'illegal_character_replacement', area: 'files', label: 'Replace illegal characters with', kind: 'text', help: 'Used for characters a file name cannot hold.' },
  { key: 'whitespace_handling', area: 'files', label: 'Spaces', kind: 'segmented', values: ['preserve', 'underscore', 'dash'] },
  { key: 'title_casing', area: 'files', label: 'Title case', kind: 'select', values: CASING },
  { key: 'artist_casing', area: 'files', label: 'Artist case', kind: 'select', values: CASING },
  { key: 'featured_artists_mode', area: 'files', label: 'Featured artists', kind: 'segmented', values: ['nothing', 'remove', 'move'] },
  { key: 'multi_artist_separator', area: 'files', label: 'Artist separator', kind: 'select', values: ['default', 'comma', 'semicolon', 'slash'] },
  { key: 'remove_duplicate_artists', area: 'files', label: 'Remove duplicate artists', kind: 'switch' },
  { key: 'remove_album_version', area: 'files', label: 'Remove "Album Version"', kind: 'switch' },
  { key: 'album_various_artists', area: 'files', label: 'Various Artists for compilations', kind: 'switch' },
  // Playlists
  { key: 'playlist_storage_mode', area: 'playlists', label: 'Playlist tracks go', kind: 'segmented', values: ['playlist_folder', 'library'] },
  { key: 'playlist_renumber', area: 'playlists', label: 'Renumber playlist files', kind: 'switch', help: 'Keep file numbers in playlist order.' },
  { key: 'playlist_prune_orphans', area: 'playlists', label: 'Tracks no longer in the playlist', kind: 'segmented', values: ['ask', 'auto', 'off'] },
  // Tags & covers
  { key: 'disabled_tags', area: 'tags', label: 'Tags to write', kind: 'switch', values: TAGS.map((t) => t[0]), help: 'Switch a tag off to leave it out.' },
  { key: 'date_format', area: 'tags', label: 'Date format', kind: 'segmented', values: ['iso', 'year', 'dmy', 'mdy'] },
  { key: 'write_id3v1', area: 'tags', label: 'Write ID3v1 (MP3)', kind: 'switch' },
  { key: 'write_antra_tags', area: 'tags', label: 'Write Antra tags', kind: 'switch', help: 'Where a track came from.' },
  { key: 'embedded_artwork_size', area: 'tags', label: 'Embedded cover size', kind: 'number', help: 'Pixels; 0 keeps the original size.' },
  { key: 'embedded_artwork_png', area: 'tags', label: 'Embed cover as PNG', kind: 'switch' },
  { key: 'jpeg_image_quality', area: 'tags', label: 'JPEG quality', kind: 'number', help: '50 to 100.' },
  { key: 'save_cover_art_sidecar', area: 'tags', label: 'Save a cover file', kind: 'switch' },
  { key: 'cover_image_template', area: 'tags', label: 'Cover file name', kind: 'text' },
  { key: 'local_artwork_size', area: 'tags', label: 'Cover file size', kind: 'number', help: 'Pixels; 0 keeps the original size.' },
  { key: 'local_artwork_format', area: 'tags', label: 'Cover file format', kind: 'segmented', values: ['jpg', 'png', 'both'] },
  { key: 'save_artist_image', area: 'tags', label: 'Save an artist image', kind: 'switch' },
  { key: 'artist_image_template', area: 'tags', label: 'Artist image name', kind: 'text' },
  // Sources & sync (C7 Task 1 keys)
  { key: 'source_mode', area: 'sources', label: 'Download from', kind: 'segmented', values: ['auto', 'custom'], help: 'Auto picks the order for each format. Custom uses only the sources you choose, in your order.' },
  { key: 'source_order', area: 'sources', label: 'Source priority', kind: 'multiselect', values: ['tidal', 'qobuz', 'amazon', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn'], help: 'Custom: the sources to try, first tried first.' },
  { key: 'disabled_sources', area: 'sources', label: 'Sources to skip', kind: 'multiselect', values: ['deezer', 'tidal', 'amazon', 'qobuz', 'apple', 'youtube', 'jiosaavn', 'netease', 'netease_flac'], help: 'Tick a source to leave it out of the search for each track.' },
  { key: 'auto_sync_enabled', area: 'sources', label: 'Check tracked playlists', kind: 'switch', help: 'While Antra is open, download what a tracked playlist gained.' },
  { key: 'auto_sync_hour', area: 'sources', label: 'Check at (hour)', kind: 'time', help: '0 to 23.' },
  { key: 'auto_sync_minute', area: 'sources', label: 'Check at (minute)', kind: 'time', help: '0 to 59.' },
  { key: 'auto_sync_days', area: 'sources', label: 'Check on', kind: 'days', help: 'Days of the week the check runs.' },
  { key: 'apple_storefront', area: 'sources', label: 'Apple Music country', kind: 'select', help: 'The storefront used for Apple lookups.' },
  { key: 'check_updates', area: 'about', label: 'Check for updates', kind: 'switch', help: 'Look for a new version at start and every few hours. Updates are signed and checked before they install.' },
  // Lyrics & extras
  { key: 'fetch_lyrics', area: 'lyrics', label: 'Lyrics', kind: 'switch', help: 'Find lyrics and keep them with each track.' },
  { key: 'replaygain', area: 'lyrics', label: 'ReplayGain', kind: 'switch', help: 'Measure loudness and write it to the tags.' },
  { key: 'verify_audio', area: 'lyrics', label: 'Check the audio', kind: 'switch', help: 'Fingerprint each file to catch the wrong song.' },
  { key: 'verify_audio_threshold', area: 'lyrics', label: 'Check strictness', kind: 'number', help: '0.20 (loose) to 0.45 (strict).' },
  { key: 'sidecar_cue', area: 'lyrics', label: 'CUE sheet', kind: 'switch' },
  { key: 'sidecar_nfo', area: 'lyrics', label: 'NFO file', kind: 'switch' },
  { key: 'sidecar_json', area: 'lyrics', label: 'JSON file', kind: 'switch' },
  // After download
  { key: 'post_command_enabled', area: 'after', label: 'Run a command', kind: 'switch' },
  { key: 'post_command', area: 'after', label: 'Command', kind: 'text', help: 'Runs on your computer for each finished file. Only use a command you trust.' },
  { key: 'post_command_confirmed', area: 'after', label: 'Command confirmed', kind: 'switch', help: 'Set when you confirm the command; changing it asks again.' },
  { key: 'post_command_mode', area: 'after', label: 'When', kind: 'segmented', values: ['track', 'batch'] },
  { key: 'post_command_timeout', area: 'after', label: 'Time limit', kind: 'number', help: 'Seconds, 1 to 600.' },
  // Appearance: app-only (localStorage), rendered by Task 8's Appearance component
  { key: 'theme', area: 'appearance', label: 'Theme', kind: 'app', help: 'Dark, Light, System or a colour theme: Oat & Plum, Cobalt Paper, Bordeaux, Teal & Coral, Forest, Midnight, Aubergine.' },
  { key: 'custom_colours', area: 'appearance', label: 'Custom colours', kind: 'app' },
  { key: 'artwork_theme', area: 'appearance', label: 'Artwork theme', kind: 'app' },
  { key: 'font', area: 'appearance', label: 'Font', kind: 'app' },
  { key: 'motion', area: 'appearance', label: 'Motion', kind: 'app' },
  { key: 'sounds', area: 'appearance', label: 'Sounds', kind: 'app' },
  { key: 'sound_volume', area: 'appearance', label: 'Sound volume', kind: 'app' },
];

/** `area#key` (a palette jump) -> its parts; an unknown area gives the first one. */
export function parseTarget(id: string | undefined): { area: string; key: string } {
  const [a = '', k = ''] = (id ?? '').split('#');
  return { area: AREAS.some((x) => x.id === a) ? a : AREAS[0].id, key: k };
}

/** Label for a choice value (the space-handling "dash" reads "Dashes"). */
export const choiceLabel = (row: SettingRow, v: string) =>
  (row.key === 'whitespace_handling' && v === 'dash' ? LABELS.dash_ws : LABELS[v]) ?? v;
