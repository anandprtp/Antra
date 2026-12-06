// Instant pages (HANDOFF_ux §4.1.3): the last result of each page, kept in memory for the session, shown at once on
// re-entry and back/forward while a silent refresh runs; plus each route's scroll position for back/forward.
const MAX = 40;
const pages = new Map<string, unknown>();
const scrolls = new Map<string, number>();

/** The cached value for `key`, or undefined. A hit counts as recently used. */
export function peek<T>(key: string): T | undefined {
  if (!pages.has(key)) return undefined;
  const v = pages.get(key) as T;
  pages.delete(key); pages.set(key, v);
  return v;
}

/** Store `next`; returns `prev` when it is the same data (so the page keeps its objects and nothing re-renders). */
export function put<T>(key: string, next: T, prev?: T | null): T {
  const keepPrev = prev != null && JSON.stringify(prev) === JSON.stringify(next);
  const v = keepPrev ? prev : next;
  pages.delete(key); pages.set(key, v);
  if (pages.size > MAX) pages.delete(pages.keys().next().value as string);
  return v;
}

export const saveScroll = (key: string, top: number) => { scrolls.set(key, top); if (scrolls.size > MAX) scrolls.delete(scrolls.keys().next().value as string); };
/** The position to show for `key`: the saved one on back/forward, else the top. */
export const scrollFor = (key: string, nav: 'push' | 'back' | 'forward') => (nav === 'push' ? 0 : scrolls.get(key) ?? 0);
