// Downloaded Music (C7 Task 10): the logic behind views/Local. Releases and tracks come from Go with opaque ids only
// (C7-R10); audio and art are served by the AssetServer under /local/a/<id> and /local/i/<id>. The player here is the
// view's own small one (not the C4 preview player): one <audio>, a list, play/prev/next/seek/volume.
import { writable, get } from 'svelte/store';

export interface Release { id: string; kind: string; title: string; artist: string; year: string; art_id: string; tracks: number; added_at: number }
export interface LocalTrack { id: string; title: string; artist: string; album: string; track: number; disc: number; duration_s: number; audio_id: string; has_lyrics: boolean; has_synced: boolean }
export interface LyricLine { ms: number; text: string }
export interface Lyrics { synced: LyricLine[]; plain: string }

export type Tab = 'albums' | 'playlists';
/** The route id: '' = albums, 'playlists', or 'r:<release id>' for an open release. */
export const tabOf = (id = ''): Tab => (id === 'playlists' ? 'playlists' : 'albums');
export const openOf = (id = ''): string => (id.startsWith('r:') ? id.slice(2) : '');

export const artURL = (id: string): string => (id ? '/local/i/' + encodeURIComponent(id) : '');
export const audioURL = (id: string): string => '/local/a/' + encodeURIComponent(id);

/** One tab's releases, newest kept first, then by title. */
export function byKind(rs: Release[], tab: Tab): Release[] {
  const want = tab === 'playlists' ? 'playlist' : 'album';
  return rs.filter((r) => r.kind === want).sort((a, b) => (b.added_at || 0) - (a.added_at || 0) || a.title.localeCompare(b.title));
}

const fold = (s: string) => s.toLocaleLowerCase().normalize('NFKD').replace(/\p{M}/gu, '');
/** Releases whose title, artist or year holds every word of the query. */
export function search(rs: Release[], q: string): Release[] {
  const words = fold(q).split(/\s+/).filter(Boolean);
  if (!words.length) return rs;
  return rs.filter((r) => { const hay = fold(`${r.title} ${r.artist} ${r.year}`); return words.every((w) => hay.includes(w)); });
}

/** 3:07, 1:02:03; '' for no length. */
export function clock(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '';
  const s = Math.floor(sec), h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60;
  const ss = String(r).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
}
export const totalSeconds = (ts: LocalTrack[]) => ts.reduce((a, t) => a + (t.duration_s > 0 ? t.duration_s : 0), 0);

/** Discs in the release, for a "Disc 2" heading only when there is more than one. */
export const multiDisc = (ts: LocalTrack[]) => new Set(ts.map((t) => t.disc || 1)).size > 1;

/** The synced line playing at ms: the last line whose time has come; -1 before the first. Lines are sorted by Go. */
export function lyricIndex(lines: LyricLine[], ms: number): number {
  let lo = 0, hi = lines.length - 1, at = -1;
  while (lo <= hi) { const mid = (lo + hi) >> 1; if (lines[mid].ms <= ms) { at = mid; lo = mid + 1; } else hi = mid - 1; }
  return at;
}

// ── the player ──
/** The part of HTMLAudioElement the player uses (a fake one in tests). */
export interface AudioLike { src: string; currentTime: number; duration: number; volume: number; paused: boolean; play(): Promise<void> | void; pause(): void }
export interface PlayerState { list: LocalTrack[]; i: number; playing: boolean; time: number; duration: number; volume: number; error: boolean }
export const current = (s: PlayerState): LocalTrack | null => s.list[s.i] ?? null;

const VOL_KEY = 'antra.free.local_volume';
function storedVolume(): number {
  try { const v = Number(localStorage.getItem(VOL_KEY)); return localStorage.getItem(VOL_KEY) !== null && v > 0 && v <= 1 ? v : 1; } catch { return 1; }
}

export function createPlayer(audio: AudioLike) {
  const st = writable<PlayerState>({ list: [], i: -1, playing: false, time: 0, duration: 0, volume: storedVolume(), error: false });
  audio.volume = get(st).volume;
  let last = get(st).volume; // the last non-zero volume, which unmute restores and which is kept as the start volume
  const set = (p: Partial<PlayerState>) => st.update((s) => ({ ...s, ...p }));

  function load(i: number) {
    const s = get(st), t = s.list[i];
    if (!t) return;
    audio.src = audioURL(t.audio_id || t.id);
    audio.currentTime = 0;
    set({ i, time: 0, duration: t.duration_s || 0, error: false, playing: true });
    try { void Promise.resolve(audio.play()).catch(() => set({ playing: false })); } catch { set({ playing: false }); }
  }
  const api = {
    subscribe: st.subscribe,
    /** Play `list` from track i. */
    playList(list: LocalTrack[], i = 0) { if (!list.length) return; st.update((s) => ({ ...s, list: [...list] })); load(Math.max(0, Math.min(i, list.length - 1))); },
    toggle() {
      const s = get(st);
      if (s.i < 0) return;
      if (audio.paused) { set({ playing: true }); try { void Promise.resolve(audio.play()).catch(() => set({ playing: false })); } catch { set({ playing: false }); } }
      else { audio.pause(); set({ playing: false }); }
    },
    next() { const s = get(st); if (s.i + 1 < s.list.length) load(s.i + 1); else { audio.pause(); audio.currentTime = 0; set({ playing: false, time: 0 }); } },
    /** Back to the start of the song after 3 s, else the previous song. */
    prev() { const s = get(st); if (s.i < 0) return; if (audio.currentTime > 3 || s.i === 0) { audio.currentTime = 0; set({ time: 0 }); } else load(s.i - 1); },
    seek(sec: number) { const s = get(st); const d = s.duration || audio.duration || 0; const v = Math.max(0, d ? Math.min(sec, d) : sec); audio.currentTime = v; set({ time: v }); },
    setVolume(v: number) {
      const x = Math.max(0, Math.min(1, v));
      audio.volume = x; set({ volume: x });
      if (x > 0) { last = x; try { localStorage.setItem(VOL_KEY, String(x)); } catch { /* none */ } }
    },
    /** Mute, or bring back the last volume; 0 is never kept as the start volume. */
    toggleMute() { if (get(st).volume > 0) { audio.volume = 0; set({ volume: 0 }); } else api.setVolume(last || 1); },
    stop() { audio.pause(); set({ playing: false }); },
    // the view forwards the element's events here
    onTime() { set({ time: audio.currentTime, duration: Number.isFinite(audio.duration) && audio.duration > 0 ? audio.duration : get(st).duration }); },
    onEnded() { api.next(); },
    onError() { set({ playing: false, error: true }); },
    onPause() { set({ playing: false }); },
    onPlay() { set({ playing: true }); },
  };
  return api;
}
export type Player = ReturnType<typeof createPlayer>;
