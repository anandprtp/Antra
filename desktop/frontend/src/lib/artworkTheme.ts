// Artwork theme (C6-R5): the accent (--light-*) and the title-strip tint follow the cover of the running job (or, with
// none running, the last finished one: the caller's getCover decides). It never touches the ground colours. Off, or no
// cover, or a cover that cannot be read: the inline light is removed and the default light of ui.css shows.
import { writable } from 'svelte/store';
import { setRoomLight } from './light/room';
import type { Light } from './light/extract';

export const ARTWORK_KEY = 'antra.free.artworktheme';
const read = (): boolean => { try { return localStorage.getItem(ARTWORK_KEY) !== 'off'; } catch { return true; } };
export const artworkTheme = writable<boolean>(read());
let on = read();

const PROPS = ['--light-l', '--light-c', '--light-h', '--light-h2'];
const deps = {
  light: (u: string): Promise<Light | null> => import('./light').then((m) => m.lightFor(u)),
  apply: (l: Light) => setRoomLight(l),
  clear: () => { try { PROPS.forEach((p) => document.documentElement.style.removeProperty(p)); } catch { /* no document */ } },
  every: (f: () => void, ms: number): unknown => setInterval(f, ms),
  stopEvery: (h: unknown) => clearInterval(h as ReturnType<typeof setInterval>),
};
/** Tests only. */
export function _setDeps(d: Partial<typeof deps>): void { Object.assign(deps, d); }

let timer: unknown, getter: (() => string | undefined) | null = null, shown: string | undefined | null = null, seq = 0;

async function tick(): Promise<void> {
  const url = on && getter ? getter() || undefined : undefined;
  if (url === shown) return;
  shown = url;
  const mine = ++seq;
  if (!url) { deps.clear(); return; }
  const l = await deps.light(url);
  if (mine !== seq) return; // a newer cover took over while this one was read
  if (l) deps.apply(l); // an achromatic cover arrives as the neutral light (c = 0)
  else deps.clear();
}

/** Follow the cover `getCover` returns (checked every 1.5 s, applied only on a change). */
export function startArtworkTheme(getCover: () => string | undefined): void {
  stop();
  getter = getCover;
  shown = null;
  timer = deps.every(() => void tick(), 1500);
  void tick();
}

export function stop(): void {
  if (timer !== undefined) deps.stopEvery(timer);
  timer = undefined; getter = null; shown = null; seq++;
  deps.clear();
}

export function setArtworkTheme(v: boolean): void {
  on = v;
  try { localStorage.setItem(ARTWORK_KEY, v ? 'on' : 'off'); } catch { /* this session only */ }
  artworkTheme.set(v);
  shown = null;
  if (getter) void tick(); else if (!v) deps.clear();
}
