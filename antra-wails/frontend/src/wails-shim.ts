// Browser-side compatibility shim for the Wails Go backend and runtime APIs.
// Provides localStorage persistence, exact OKLCH custom theme math ported from
// antra-wails/custom_theme.go & artwork_theme.go, event bus support, and safe
// fallbacks for desktop-only native features (filesystem, Python downloader, OAuth).

const STORAGE_CONFIG = 'antra:web:config';
const STORAGE_HISTORY = 'antra:web:history';
const STORAGE_QUEUE = 'antra:web:queue';

// ── Event bus (Wails runtime) ───────────────────────────────────────────────

type ListenerEntry = {
  cb: (...args: any[]) => void;
  remaining: number; // -1 for infinite
};

const listeners = new Map<string, ListenerEntry[]>();

function eventsOnMultiple(eventName: string, callback: (...args: any[]) => void, maxCallbacks: number) {
  if (!eventName || typeof callback !== 'function') return () => {};
  const list = listeners.get(eventName) || [];
  const entry: ListenerEntry = { cb: callback, remaining: maxCallbacks };
  list.push(entry);
  listeners.set(eventName, list);
  return () => {
    const cur = listeners.get(eventName);
    if (!cur) return;
    const idx = cur.indexOf(entry);
    if (idx >= 0) cur.splice(idx, 1);
  };
}

function eventsEmit(eventName: string, ...args: any[]) {
  const list = listeners.get(eventName);
  if (!list || list.length === 0) return;
  const snapshot = [...list];
  for (const entry of snapshot) {
    try {
      entry.cb(...args);
    } catch (err) {
      console.error(`[wails-shim] listener error on "${eventName}"`, err);
    }
    if (entry.remaining > 0) {
      entry.remaining -= 1;
      if (entry.remaining === 0) {
        const cur = listeners.get(eventName);
        if (cur) {
          const idx = cur.indexOf(entry);
          if (idx >= 0) cur.splice(idx, 1);
        }
      }
    }
  }
}

function eventsOff(eventName: string, ...additionalEventNames: string[]) {
  for (const name of [eventName, ...additionalEventNames]) {
    if (name) listeners.delete(name);
  }
}

function eventsOffAll() {
  listeners.clear();
}

function emitLog(level: 'info' | 'warn' | 'warning' | 'error' | 'success', message: string) {
  eventsEmit('backend-event', {
    type: 'log',
    level,
    message,
  });
}

function openExternalSafe(url: string) {
  try {
    if (!url || !/^https?:\/\//i.test(url)) return;
    const a = document.createElement('a');
    a.href = url;
    a.target = '_blank';
    a.rel = 'noopener noreferrer';
    document.body.appendChild(a);
    a.click();
    a.remove();
  } catch {
    // Ignore navigation failures inside restricted sandboxes.
  }
}

function triggerDownload(filename: string, content: string, mime = 'text/plain;charset=utf-8') {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// ── Storage helpers ─────────────────────────────────────────────────────────

function readJSON<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return fallback;
    return JSON.parse(raw) as T;
  } catch {
    return fallback;
  }
}

function writeJSON(key: string, value: any) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Ignore storage quota or private mode failures.
  }
}

// ── Default Config (mirrors antra-wails/app_backend.go GetConfig) ───────────

function defaultConfig(): Record<string, any> {
  return {
    download_path: '~/Music',
    apple_enabled: false,
    apple_authorization_token: '',
    apple_music_user_token: '',
    apple_storefront: 'us',
    apple_wvd_path: '',
    amazon_enabled: false,
    amazon_direct_creds_json: '',
    amazon_wvd_path: '',
    amazon_region: 'us',
    qobuz_enabled: false,
    qobuz_email: '',
    qobuz_password: '',
    qobuz_app_id: '285473059',
    qobuz_app_secret: '',
    qobuz_user_auth_token: '',
    deezer_arl_token: '',
    deezer_bf_secret: 'g4el58wc0zvf9na1',
    soulseek_enabled: false,
    soulseek_username: '',
    soulseek_password: '',
    soulseek_seed_after_download: false,
    sources_enabled: [],
    first_run_complete: true,
    output_format: 'lossless',
    max_retries: 3,
    library_mode: 'smart_dedup',
    prefer_explicit: true,
    strict_matching: false,
    strict_format: true,
    prevent_lossy_transcode: true,
    write_antra_tags: true,
    folder_structure: 'standard',
    album_folder_structure: 'standard',
    playlist_folder_structure: 'standard',
    playlist_storage_mode: 'playlist_folder',
    playlist_renumber: true,
    playlist_prune_orphans: 'ask',
    single_track_structure: 'album_numbered',
    filename_format: 'default',
    single_track_filename_template: '{artist} - {title}',
    album_zip_name_template: '',
    album_track_filename_template: '{track} - {title}',
    folder_structure_template: '{album_artist}/{year} - {album}',
    multi_disc_handling: 'prefix',
    track_number_padding: 2,
    illegal_character_replacement: '_',
    whitespace_handling: 'preserve',
    filename_conflict_behavior: 'skip',
    fetch_lyrics: true,
    spotify_sp_dc: '',
    tidal_enabled: false,
    tidal_auth_mode: 'session_json',
    tidal_session_json: '',
    tidal_access_token: '',
    tidal_refresh_token: '',
    tidal_session_id: '',
    tidal_token_type: 'Bearer',
    tidal_country_code: '',
    antra_api_key: '',
    antra_device_token: '',
    theme: 'antra',
    mode: 'system',
    font: 'antra',
    language: '',
    custom_base: 'mist',
    custom_accent: 'teal',
    notify_sound: 'crystal',
    notify_volume: 70,
    preview_volume: 70,
    notify_batch_only: false,
    download_source: 'auto',
    download_sources: ['auto'],
    save_cover_art_sidecar: false,
    cover_image_template: 'cover',
    local_artwork_size: 0,
    local_artwork_format: 'jpg',
    jpeg_image_quality: 90,
    embedded_artwork_size: 1000,
    embedded_artwork_png: false,
    save_artist_image: false,
    artist_image_template: 'folder',
    disabled_tags: [],
    date_format: 'iso',
    write_id3v1: true,
    title_casing: 'nothing',
    artist_casing: 'nothing',
    remove_album_version: false,
    remove_duplicate_artists: true,
    featured_artists_mode: 'nothing',
    multi_artist_separator: 'default',
    album_various_artists: true,
    post_command_enabled: false,
    post_command_confirmed: false,
    post_command: '',
    post_command_mode: 'track',
    post_command_timeout: 30,
    replaygain_enabled: false,
    verify_audio_enabled: true,
    sidecar_cue: false,
    sidecar_nfo: false,
    sidecar_json: false,
    auto_sync_enabled: false,
    auto_sync_hour: 6,
    auto_sync_minute: 0,
    auto_sync_days: 127,
    tracked_playlists: [],
  };
}

function getConfig() {
  const saved = readJSON<Record<string, any> | null>(STORAGE_CONFIG, null);
  return { ...defaultConfig(), ...(saved || {}) };
}

function saveConfig(cfg: Record<string, any>) {
  writeJSON(STORAGE_CONFIG, { ...defaultConfig(), ...(cfg || {}) });
}

// ── Queue state ─────────────────────────────────────────────────────────────

interface QueueItemData {
  id: string;
  kind: string;
  urls?: string[];
  title: string;
  track_count?: number;
  state: string;
  added_at: string;
  interrupted?: boolean;
}

interface QueueState {
  items: QueueItemData[];
  paused: boolean;
  running_id: string;
  restored: boolean;
}

function loadQueue(): QueueState {
  return readJSON<QueueState>(STORAGE_QUEUE, {
    items: [],
    paused: false,
    running_id: '',
    restored: false,
  });
}

function saveQueue(q: QueueState) {
  writeJSON(STORAGE_QUEUE, q);
}

function desktopOnlyNotice(action: string) {
  emitLog('warn', `${action} requires the Antra desktop app backend and is unavailable in the web preview.`);
}

// ── OKLCH custom theme engine (ported from artwork_theme.go & custom_theme.go) ─

const ART_A1_L = 0.72;
const ART_A2_L = 0.79;
const ART_A2_C_RATIO = 0.8;
const ART_NCF_HI = 0.4;
const CUSTOM_TINTED_NCF = 1.18;
const CUSTOM_ACCENT_C_MAX = 0.2441;
const CUSTOM_DEFAULT_BASE = 'mist';
const CUSTOM_DEFAULT_ACCENT = 'teal';

const DARK_RAMP = { lBg0: 0.179, cBg0: 0.018, lBg1: 0.239, cBg1: 0.026 };
const LIGHT_RAMP = { lBg0: 0.974, cBg0: 0.009, lBg1: 0.93, cBg1: 0.016, a1Cap: 0.509, a2Cap: 0.611, aCF: 0.66 };

const CUSTOM_BASE_TABLE = [
  { id: 'neutral', label: 'Neutral', hue: 0, ncf: 0 },
  { id: 'stone', label: 'Stone', hue: 56.3, ncf: CUSTOM_TINTED_NCF },
  { id: 'taupe', label: 'Taupe', hue: 41.2, ncf: CUSTOM_TINTED_NCF },
  { id: 'olive', label: 'Olive', hue: 106.9, ncf: CUSTOM_TINTED_NCF },
  { id: 'mist', label: 'Mist', hue: 214.4, ncf: CUSTOM_TINTED_NCF },
  { id: 'zinc', label: 'Zinc', hue: 286.1, ncf: CUSTOM_TINTED_NCF },
  { id: 'mauve', label: 'Mauve', hue: 323.0, ncf: CUSTOM_TINTED_NCF },
];

const CUSTOM_ACCENT_TABLE = [
  { id: 'red', label: 'Red', hue: 27.518, c: 0.213 },
  { id: 'rose', label: 'Rose', hue: 16.935, c: 0.222 },
  { id: 'pink', label: 'Pink', hue: 3.958, c: 0.223 },
  { id: 'fuchsia', label: 'Fuchsia', hue: 323.949, c: 0.253 },
  { id: 'purple', label: 'Purple', hue: 301.924, c: 0.265 },
  { id: 'violet', label: 'Violet', hue: 292.581, c: 0.27 },
  { id: 'indigo', label: 'Indigo', hue: 277.023, c: 0.24 },
  { id: 'blue', label: 'Blue', hue: 264.376, c: 0.243 },
  { id: 'sky', label: 'Sky', hue: 242.749, c: 0.134 },
  { id: 'cyan', label: 'Cyan', hue: 223.128, c: 0.105 },
  { id: 'teal', label: 'Teal', hue: 186.391, c: 0.096 },
  { id: 'emerald', label: 'Emerald', hue: 165.612, c: 0.118 },
  { id: 'green', label: 'Green', hue: 150.069, c: 0.154 },
  { id: 'lime', label: 'Lime', hue: 128.85, c: 0.238 },
  { id: 'yellow', label: 'Yellow', hue: 91.936, c: 0.199 },
  { id: 'amber', label: 'Amber', hue: 48.998, c: 0.163 },
  { id: 'orange', label: 'Orange', hue: 38.402, c: 0.195 },
];

function artLinearToSrgb01(c: number): number {
  return c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055;
}

function artOklchToLinearRGB(L: number, C: number, H: number): [number, number, number] {
  const hr = (H * Math.PI) / 180;
  const A = C * Math.cos(hr);
  const B = C * Math.sin(hr);
  const lp = L + 0.3963377774 * A + 0.2158037573 * B;
  const mp = L - 0.1055613458 * A - 0.0638541728 * B;
  const sp = L - 0.0894841775 * A - 1.291485548 * B;
  const l = lp * lp * lp;
  const m = mp * mp * mp;
  const s = sp * sp * sp;
  const r = 4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s;
  const g = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s;
  const b = -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s;
  return [r, g, b];
}

function artInGamut(L: number, C: number, H: number): boolean {
  const eps = 1e-4;
  const [r, g, b] = artOklchToLinearRGB(L, C, H);
  return r >= -eps && r <= 1 + eps && g >= -eps && g <= 1 + eps && b >= -eps && b <= 1 + eps;
}

function artOklchToHex(L: number, C: number, H: number): string {
  const [r, g, b] = artOklchToLinearRGB(L, C, H);
  const conv = (v: number) => {
    const clamped = Math.max(0, Math.min(1, v));
    return Math.max(0, Math.min(255, Math.round(artLinearToSrgb01(clamped) * 255)))
      .toString(16)
      .padStart(2, '0');
  };
  return `#${conv(r)}${conv(g)}${conv(b)}`;
}

function artMaxChroma(L: number, H: number): number {
  let lo = 0;
  let hi = 0.45;
  if (!artInGamut(L, lo, H)) return 0;
  for (let i = 0; i < 24; i++) {
    const mid = (lo + hi) / 2;
    if (artInGamut(L, mid, H)) lo = mid;
    else hi = mid;
  }
  return lo;
}

function artClampChroma(c: number, lDark: number, lCap: number, aCF: number, h: number): number {
  let out = Math.max(0, c);
  out = Math.min(out, artMaxChroma(lDark, h));
  const lLight = Math.min(lDark, lCap);
  if (aCF > 0) {
    out = Math.min(out, artMaxChroma(lLight, h) / aCF);
  }
  return out;
}

function artRound(v: number, digits: number): number {
  const m = Math.pow(10, digits);
  return Math.round(v * m) / m;
}

function artFloorTo(v: number, digits: number): number {
  const m = Math.pow(10, digits);
  return Math.floor(v * m) / m;
}

function computeCustomSeed(baseID: string, accentID: string) {
  const normBase = (baseID || '').toLowerCase().trim();
  const normAccent = (accentID || '').toLowerCase().trim();
  const foundBase = CUSTOM_BASE_TABLE.find((b) => b.id === normBase);
  const foundAccent = CUSTOM_ACCENT_TABLE.find((a) => a.id === normAccent);
  const base = foundBase || CUSTOM_BASE_TABLE.find((b) => b.id === CUSTOM_DEFAULT_BASE)!;
  const accent = foundAccent || CUSTOM_ACCENT_TABLE.find((a) => a.id === CUSTOM_DEFAULT_ACCENT)!;

  const ah = artRound(accent.hue, 1);
  let nh = artRound(base.hue, 1);
  const c1 = artFloorTo(
    artClampChroma(Math.min(accent.c, CUSTOM_ACCENT_C_MAX), ART_A1_L, LIGHT_RAMP.a1Cap, LIGHT_RAMP.aCF, ah),
    4
  );
  const c2 = artFloorTo(
    artClampChroma(Math.min(c1 * ART_A2_C_RATIO, CUSTOM_ACCENT_C_MAX), ART_A2_L, LIGHT_RAMP.a2Cap, LIGHT_RAMP.aCF, ah),
    4
  );
  if (base.ncf === 0) nh = 0;
  const ncfHi = base.ncf === 0 ? 0 : ART_NCF_HI;

  return {
    known: Boolean(foundBase && foundAccent),
    seed: {
      h: nh,
      ah,
      h2: ah,
      c1,
      c2,
      l1: ART_A1_L,
      l2: ART_A2_L,
      n_cf: base.ncf,
      n_cf_hi: ncfHi,
      swatch: artOklchToHex(ART_A1_L, c1, ah),
      bg_dark: artOklchToHex(DARK_RAMP.lBg0, DARK_RAMP.cBg0 * base.ncf, nh),
      bg_light: artOklchToHex(LIGHT_RAMP.lBg0, LIGHT_RAMP.cBg0 * base.ncf, nh),
      bg_elev_dark: artOklchToHex(DARK_RAMP.lBg1, DARK_RAMP.cBg1 * base.ncf, nh),
      bg_elev_light: artOklchToHex(LIGHT_RAMP.lBg1, LIGHT_RAMP.cBg1 * base.ncf, nh),
      art_c: c1,
    },
  };
}

function buildCustomThemeTable() {
  const bases = CUSTOM_BASE_TABLE.map((b) => {
    const hue = b.ncf === 0 ? 0 : b.hue;
    return {
      id: b.id,
      label: b.label,
      hue,
      ncf: b.ncf,
      bg_dark: artOklchToHex(DARK_RAMP.lBg0, DARK_RAMP.cBg0 * b.ncf, hue),
      bg_light: artOklchToHex(LIGHT_RAMP.lBg0, LIGHT_RAMP.cBg0 * b.ncf, hue),
    };
  });
  const accents = CUSTOM_ACCENT_TABLE.map((ac) => {
    const { seed } = computeCustomSeed(CUSTOM_DEFAULT_BASE, ac.id);
    return {
      id: ac.id,
      label: ac.label,
      hue: artRound(ac.hue, 1),
      src_c: ac.c,
      swatch: seed.swatch,
      swatch_light: artOklchToHex(Math.min(ART_A1_L, LIGHT_RAMP.a1Cap), seed.c1 * LIGHT_RAMP.aCF, seed.h2),
    };
  });
  return {
    bases,
    accents,
    default_base: CUSTOM_DEFAULT_BASE,
    default_accent: CUSTOM_DEFAULT_ACCENT,
  };
}

// ── Install globals only when not running inside the Wails desktop shell ────

export function installWailsShim() {
  const win = window as any;

  if (!win.runtime) {
    win.runtime = {
      LogPrint: (m: string) => console.log(m),
      LogTrace: (m: string) => console.trace(m),
      LogDebug: (m: string) => console.debug(m),
      LogInfo: (m: string) => console.info(m),
      LogWarning: (m: string) => console.warn(m),
      LogError: (m: string) => console.error(m),
      LogFatal: (m: string) => console.error(m),
      EventsOnMultiple: eventsOnMultiple,
      EventsOn: (name: string, cb: (...args: any[]) => void) => eventsOnMultiple(name, cb, -1),
      EventsOff: eventsOff,
      EventsOffAll: eventsOffAll,
      EventsOnce: (name: string, cb: (...args: any[]) => void) => eventsOnMultiple(name, cb, 1),
      EventsEmit: eventsEmit,
      WindowReload: () => window.location.reload(),
      WindowReloadApp: () => window.location.reload(),
      WindowSetAlwaysOnTop: () => {},
      WindowSetSystemDefaultTheme: () => {},
      WindowSetLightTheme: () => {},
      WindowSetDarkTheme: () => {},
      WindowCenter: () => {},
      WindowSetTitle: (title: string) => {
        document.title = title;
      },
      WindowFullscreen: () => {},
      WindowUnfullscreen: () => {},
      WindowIsFullscreen: async () => Boolean(document.fullscreenElement),
      WindowGetSize: async () => ({ w: window.innerWidth, h: window.innerHeight }),
      WindowSetSize: () => {},
      WindowSetMaxSize: () => {},
      WindowSetMinSize: () => {},
      WindowSetPosition: () => {},
      WindowGetPosition: async () => ({ x: 0, y: 0 }),
      WindowHide: () => {},
      WindowShow: () => {},
      WindowMaximise: () => {},
      WindowToggleMaximise: () => {},
      WindowUnmaximise: () => {},
      WindowIsMaximised: async () => false,
      WindowMinimise: () => {},
      WindowUnminimise: () => {},
      WindowSetBackgroundColour: () => {},
      ScreenGetAll: async () => [
        { isCurrent: true, isPrimary: true, width: window.screen.width, height: window.screen.height },
      ],
      WindowIsMinimised: async () => false,
      WindowIsNormal: async () => true,
      BrowserOpenURL: openExternalSafe,
      Environment: async () => ({ buildType: 'web', platform: 'web', arch: 'wasm' }),
      Quit: () => {},
      Hide: () => {},
      Show: () => {},
      ClipboardGetText: async () => {
        try {
          return await navigator.clipboard.readText();
        } catch {
          return '';
        }
      },
      ClipboardSetText: async (text: string) => {
        try {
          await navigator.clipboard.writeText(String(text ?? ''));
          return true;
        } catch {
          return false;
        }
      },
      OnFileDrop: () => {},
      OnFileDropOff: () => {},
      CanResolveFilePaths: () => false,
      ResolveFilePaths: () => [],
      InitializeNotifications: async () => {},
      CleanupNotifications: async () => {},
      IsNotificationAvailable: async () => false,
      RequestNotificationAuthorization: async () => false,
      CheckNotificationAuthorization: async () => false,
      SendNotification: async () => {},
      SendNotificationWithActions: async () => {},
      RegisterNotificationCategory: async () => {},
      RemoveNotificationCategory: async () => {},
      RemoveAllPendingNotifications: async () => {},
      RemovePendingNotification: async () => {},
      RemoveAllDeliveredNotifications: async () => {},
      RemoveDeliveredNotification: async () => {},
      RemoveNotification: async () => {},
    };
  }

  if (!win.go?.main?.App) {
    win.go = win.go || {};
    win.go.main = win.go.main || {};
    win.go.main.App = {
      GetAppVersion: async () => '2.0.0',

      // Config
      GetConfig: async () => getConfig(),
      SaveConfig: async (cfg: Record<string, any>) => {
        saveConfig(cfg);
      },

      // History
      GetHistory: async () => readJSON<any[]>(STORAGE_HISTORY, []),
      AddHistory: async (item: any) => {
        const list = readJSON<any[]>(STORAGE_HISTORY, []);
        list.unshift(item);
        writeJSON(STORAGE_HISTORY, list.slice(0, 200));
      },
      ClearHistory: async () => {
        writeJSON(STORAGE_HISTORY, []);
      },

      // Queue
      GetQueue: async () => loadQueue(),
      EnqueueDownload: async (urls: string[], title: string) => {
        const q = loadQueue();
        const id = `q_${Date.now()}`;
        q.items.push({
          id,
          kind: 'url',
          urls: Array.isArray(urls) ? urls : [],
          title: title || (urls && urls[0]) || 'Queued link',
          track_count: Array.isArray(urls) ? urls.length : 0,
          state: 'paused',
          added_at: new Date().toISOString(),
        });
        q.paused = true;
        saveQueue(q);
        desktopOnlyNotice('Downloading tracks');
        return { id, started: false, position: q.items.length };
      },
      EnqueueImport: async (_path: string, title: string, trackCount: number) => {
        const q = loadQueue();
        const id = `q_${Date.now()}`;
        q.items.push({
          id,
          kind: 'import',
          title: title || 'Playlist import',
          track_count: trackCount || 0,
          state: 'paused',
          added_at: new Date().toISOString(),
        });
        q.paused = true;
        saveQueue(q);
        desktopOnlyNotice('Importing playlists');
        return { id, started: false, position: q.items.length };
      },
      EnqueuePreviewSelection: async (_previewId: string, indices: number[], title: string) => {
        const q = loadQueue();
        const id = `q_${Date.now()}`;
        q.items.push({
          id,
          kind: 'preview',
          title: title || 'Selected tracks',
          track_count: Array.isArray(indices) ? indices.length : 0,
          state: 'paused',
          added_at: new Date().toISOString(),
        });
        q.paused = true;
        saveQueue(q);
        desktopOnlyNotice('Downloading selected tracks');
        return { id, started: false, position: q.items.length };
      },
      RemoveQueueItem: async (id: string) => {
        const q = loadQueue();
        q.items = q.items.filter((it) => it.id !== id);
        if (q.running_id === id) q.running_id = '';
        saveQueue(q);
      },
      ClearQueue: async () => {
        saveQueue({ items: [], paused: false, running_id: '', restored: false });
      },
      ResumeQueue: async () => {
        desktopOnlyNotice('Resuming downloads');
        return false;
      },
      StartNextQueued: async () => false,
      SetQueueItemTitle: async (id: string, title: string) => {
        const q = loadQueue();
        const found = q.items.find((it) => it.id === id);
        if (found) found.title = title;
        saveQueue(q);
      },

      // Downloads & desktop-only operations
      StartDownload: async () => {
        desktopOnlyNotice('Downloading tracks');
      },
      StartImportDownload: async () => {
        desktopOnlyNotice('Importing playlists');
      },
      CancelDownload: async () => {},
      RetryTrackDownload: async () => {
        desktopOnlyNotice('Retrying track downloads');
      },
      DeletePlaylistOrphans: async () => ({
        deleted: 0,
        failed: 0,
        message: 'Local library management requires the desktop app.',
      }),
      RunAutoSync: async () => 'Auto-sync requires the Antra desktop app.',

      // Native pickers & file helpers
      PickDirectory: async () => '',
      PickPlaylistFile: async () => '',
      PickAnalyzerFiles: async () => [],
      ScanFolder: async () => [],
      SaveActivityLog: async (text: string, _count: number) => {
        const filename = `antra-activity-log-${new Date().toISOString().slice(0, 10)}.txt`;
        triggerDownload(filename, text || '');
        return filename;
      },
      SaveCoverArt: async (_url: string, _filename: string) => '',
      WriteFile: async (filename: string, content: string) => {
        const safeName = (filename || 'export.txt').split(/[\\/]/).pop() || 'export.txt';
        triggerDownload(safeName, content || '');
      },
      ExportPlaylist: async (_fmt: string, _name: string, _data: string) =>
        'Playlist export requires the desktop app library.',

      // Themes
      CustomThemeTable: async () => JSON.stringify(buildCustomThemeTable()),
      CustomThemeSeed: async (baseID: string, accentID: string) => {
        const { seed, known } = computeCustomSeed(baseID, accentID);
        return JSON.stringify({ ok: true, seed, known });
      },
      ExtractArtworkSeed: async () => JSON.stringify({ ok: false }),

      // Support banner (from antra-wails/support_status.example.json)
      GetSupportStatus: async () =>
        JSON.stringify({
          enabled: true,
          title: 'Support Antra',
          message: 'Solo-maintained by one developer. Help fund bug fixes, updates, and endpoint costs.',
          current: 86,
          goal: 200,
          currency: 'USD',
          link: 'https://patreon.com/AntraVerse',
        }),

      // Local library
      GetDownloadedMusicLibrary: async () =>
        JSON.stringify({ albums: [], playlists: [], error: '' }),
      GetDownloadedRelease: async () =>
        JSON.stringify({ error: 'Local audio files are only available in the desktop app.' }),
      GetTrackLyrics: async () =>
        JSON.stringify({ error: 'Local track lyrics require the desktop app.' }),

      // Audio analyzer & availability
      AnalyzeAudio: async () => ({
        error: 'Spectral audio analysis requires the desktop app.',
      }),
      GetAlbumAvailability: async () =>
        JSON.stringify({ error: 'Availability checking requires the desktop app backend.' }),
      DiagnoseNetwork: async () =>
        JSON.stringify({
          ok: false,
          summary: 'Network diagnostics require the desktop app backend.',
          checks: [],
        }),
      CheckSourceHealth: async () =>
        JSON.stringify({ ok: false, error: 'Source health checks require the desktop app.' }),
      GetSlskdWebUIInfo: async () => JSON.stringify({}),

      // Discovery, Search & Preview
      GetDiscoveryGenres: async () =>
        JSON.stringify({
          type: 'discovery_genres',
          data: [
            { id: '', name: 'All Genres' },
            { id: '21', name: 'Rock' },
            { id: '14', name: 'Pop' },
            { id: '18', name: 'Hip-Hop/Rap' },
            { id: '7', name: 'Electronic' },
            { id: '15', name: 'R&B/Soul' },
            { id: '20', name: 'Alternative' },
            { id: '11', name: 'Jazz' },
            { id: '5', name: 'Classical' },
          ],
        }),
      GetDiscoveryData: async () =>
        JSON.stringify({
          type: 'error',
          error: 'Live chart discovery requires the desktop app backend.',
        }),
      SearchArtists: async () =>
        JSON.stringify({ error: 'Catalog search requires the desktop app backend.' }),
      SearchCatalog: async () =>
        JSON.stringify({ error: 'Catalog search requires the desktop app backend.' }),
      GetArtistDiscography: async () =>
        JSON.stringify({ error: 'Artist discography lookup requires the desktop app backend.' }),
      PreviewRelease: async () =>
        JSON.stringify({ error: 'Link resolution requires the desktop app backend.' }),
      PreviewTrack: async () =>
        JSON.stringify({ error: 'Track preview requires the desktop app backend.' }),
      PreviewAlbum: async () =>
        JSON.stringify({ error: 'Album preview requires the desktop app backend.' }),

      // Account & Key management
      GetDeviceAccountStatus: async () => ({
        signed_in: false,
        valid: false,
        reachable: false,
        is_supporter: false,
      }),
      StartDeviceLogin: async () => ({
        device_code: '',
        user_code: '',
        verification_url: '',
        expires_in: 0,
        interval: 5,
        error: 'Device sign-in requires the desktop app backend.',
        can_diagnose: false,
      }),
      PollDeviceLogin: async () => ({
        status: 'error',
        error: 'Device sign-in requires the desktop app backend.',
      }),
      RenewDeviceTokenIfNeeded: async () => ({
        status: 'unavailable',
      }),
      SignOutDevice: async () => {
        const cfg = getConfig();
        cfg.antra_device_token = '';
        saveConfig(cfg);
        return 'ok';
      },
      GetKeyInfo: async () => ({
        valid: false,
        is_supporter: false,
        reachable: false,
      }),
      ValidateKey: async () => ({
        valid: false,
        is_supporter: false,
        reachable: false,
        error: 'Key validation requires the desktop app backend.',
      }),

      // Streaming account integrations (desktop browser capture / OAuth)
      GetSpotifyStatus: async () => JSON.stringify({ connected: false }),
      GetSpotifyLibrary: async () => JSON.stringify({ playlists: [], error: '' }),
      GetSpotifyPlaylists: async () => JSON.stringify({ playlists: [], error: '' }),
      GetAppleMusicLibrary: async () => JSON.stringify({ playlists: [], error: '' }),
      LoginSpotify: async () => JSON.stringify({ error: 'Spotify login requires the desktop app.' }),
      LogoutSpotify: async () => {
        const cfg = getConfig();
        cfg.spotify_sp_dc = '';
        saveConfig(cfg);
        return JSON.stringify({ ok: true });
      },
      SetSpotifyCookie: async (cookie: string) => {
        const cfg = getConfig();
        cfg.spotify_sp_dc = cookie || '';
        saveConfig(cfg);
        return JSON.stringify({ ok: true });
      },
      SetSpotifyToken: async () => JSON.stringify({ ok: true }),
      CaptureSpDC: async () => {
        eventsEmit('sp-dc-event', {
          type: 'error',
          message: 'Browser cookie capture requires the desktop app.',
        });
      },
      ValidateTidalAuth: async () =>
        JSON.stringify({ ok: false, error: 'TIDAL validation requires the desktop app.' }),
      StartTidalOAuthLogin: async () => {
        eventsEmit('tidal-oauth-event', {
          type: 'tidal_oauth_error',
          message: 'TIDAL OAuth login requires the desktop app.',
        });
      },
      StartAppleBrowserLogin: async () => {
        eventsEmit('apple-login-event', {
          type: 'apple_login_error',
          message: 'Apple Music browser login requires the desktop app.',
        });
      },
      StartAmazonBrowserLogin: async () => {
        eventsEmit('amazon-login-event', {
          type: 'amazon_login_error',
          message: 'Amazon Music browser login requires the desktop app.',
        });
      },
      ConfirmAmazonLogin: async () => {},
    };
  }
}

installWailsShim();
