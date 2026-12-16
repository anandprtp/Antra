// The app's one router (from Antra-GO's lib/route.ts, trimmed to the free routes). In memory: the app has no URL bar,
// but it is mirrored into location.hash so a screen can be opened (and screenshotted) directly. The Settings area is `id`.
import { writable, get } from 'svelte/store';

export type RName = 'download' | 'settings' | 'start' | 'search' | 'artist' | 'discover' | 'mylibrary' | 'local' | 'history' | 'tools';
export interface Route { name: RName; id?: string }

const KNOWN: RName[] = ['download', 'settings', 'start', 'search', 'artist', 'discover', 'mylibrary', 'local', 'history', 'tools'];

export function parseHash(h: string): Route {
  const [name, id, ...rest] = decodeURIComponent(h.replace(/^#\/?/, '')).split('/');
  const n = name as RName;
  if (!KNOWN.includes(n)) return { name: 'download' };
  return id ? { name: n, id: [id, ...rest].join('/') } : { name: n };
}
export const toHash = (r: Route) => '#/' + r.name + (r.id ? '/' + encodeURIComponent(r.id) : '');

export const route = writable<Route>(typeof location !== 'undefined' ? parseHash(location.hash) : { name: 'download' });
const back: Route[] = [];
const fwd: Route[] = [];
let nav: 'push' | 'back' | 'forward' = 'push';
/** How the current route was reached (scroll restore on back/forward). */
export const lastNav = () => nav;

export function go(name: RName, id?: string): void {
  const cur = get(route);
  if (cur.name === name && cur.id === id) return;
  back.push(cur);
  if (back.length > 60) back.shift();
  fwd.length = 0;
  nav = 'push';
  route.set({ name, id });
}
export function goBack(): void { const r = back.pop(); if (r) { fwd.push(get(route)); nav = 'back'; route.set(r); } }
export function goForward(): void { const r = fwd.pop(); if (r) { back.push(get(route)); nav = 'forward'; route.set(r); } }
export const canBack = () => back.length > 0;
export const canForward = () => fwd.length > 0;

if (typeof window !== 'undefined') {
  route.subscribe((r) => { const h = toHash(r); if (location.hash !== h) history.replaceState(null, '', h); });
  window.addEventListener('hashchange', () => { const r = parseHash(location.hash); const c = get(route); if (r.name !== c.name || r.id !== c.id) go(r.name, r.id); });
}
