// Discover (C7 Task 9): charts per region from Spotify or Apple Music, Apple genres. Pure logic: the view passes in the
// Go bindings, so this file never imports wailsjs.
import { t } from './i18n';
import type { Row } from './catalog';

export const REGION_KEY = 'antra.free.discover.region';
export const SOURCE_KEY = 'antra.free.discover.source';

export interface Result { TopAlbums: Row[] | null; TopPlaylists: Row[] | null; GenrePlaylists: Row[] | null; CachedAt: string; Error: string }
export interface Genre { ID: string; Name: string }
export interface DiscoverState { status: 'loading' | 'done' | 'error'; source: string; region: string; genre: string; result: Result | null; genres: Genre[]; message: string }

type Store = Pick<Storage, 'getItem'> & Partial<Pick<Storage, 'setItem'>>;
const read = (st: Store | undefined, k: string) => { try { return st?.getItem(k) ?? null; } catch { return null; } };
const write = (st: Store | undefined, k: string, v: string) => { try { st?.setItem?.(k, v); } catch { /* lasts this run */ } };

export function loadRegion(st: Store | undefined): string { const v = read(st, REGION_KEY); return v && /^(global|[a-z]{2})$/.test(v) ? v : 'global'; }
export const saveRegion = (st: Store | undefined, code: string) => write(st, REGION_KEY, code);
export function loadSource(st: Store | undefined): 'spotify' | 'apple' { return read(st, SOURCE_KEY) === 'apple' ? 'apple' : 'spotify'; }
export const saveSource = (st: Store | undefined, s: string) => write(st, SOURCE_KEY, s);

export const list = (r: Row[] | null | undefined) => r ?? [];
export const isEmpty = (r: Result | null) => !r || (!list(r.TopAlbums).length && !list(r.TopPlaylists).length && !list(r.GenrePlaylists).length);

/** Loads one chart page; genres are asked only for Apple (Spotify has none) and once per region; the newest load wins. */
export function createDiscover(api: { discover: (s: string, r: string, g: string) => Promise<Result>; genres: (s: string, r: string) => Promise<Genre[] | null> },
  onstate: (s: DiscoverState) => void) {
  let seq = 0, genreKey = '', genres: Genre[] = [];
  return {
    async load(source: string, region: string, genre: string) {
      const mine = ++seq;
      if (source !== 'apple') { genres = []; genreKey = ''; }
      onstate({ status: 'loading', source, region, genre, result: null, genres, message: '' });
      const gk = `${source}:${region}`;
      const gp = source === 'apple' && gk !== genreKey ? api.genres(source, region).then((g) => g ?? [], () => [] as Genre[]) : null;
      let result: Result | null = null, message = '';
      try { result = await api.discover(source, region, genre); if (result?.Error) message = result.Error; }
      catch { message = t('discover.failed'); }
      if (gp) { const g = await gp; if (mine === seq) { genres = g; genreKey = g.length ? gk : ''; } }
      if (mine !== seq) return;
      // a partial answer (some of it loaded) is shown with its message; only an empty one is an error
      const bad = !result || isEmpty(result);
      onstate({ status: bad ? 'error' : 'done', source, region, genre, result: bad ? null : result, genres, message: bad && !message ? t('discover.failed') : message });
    },
  };
}

export function openCard(row: Pick<Row, 'URL'>, openLink: (u: string) => void): void { if (row.URL?.startsWith('https://')) openLink(row.URL); }
