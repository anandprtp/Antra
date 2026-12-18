// Settings > Sources & sync, "Download from": Auto (each format's own source order, minus the sources switched off) or
// Custom (only the chosen sources, first tried first). Go keeps the rules (app_sources.go normalizeSources, format.Custom);
// this is the list editing. Pure: no window.go.

/** Go's format.Sources, in the order Settings lists them. Qobuz is not a v3 download source. */
export const CUSTOM_SOURCES = ['tidal', 'amazon', 'deezer', 'apple', 'netease', 'youtube', 'jiosaavn'];

/** Only known sources, once each, in order (what Go keeps). */
export function cleanOrder(order: unknown): string[] {
  const out: string[] = [];
  for (const id of Array.isArray(order) ? order : []) if (CUSTOM_SOURCES.includes(id) && !out.includes(id)) out.push(id);
  return out;
}

/** Move a chosen source one place up (-1) or down (+1); at either end nothing moves. */
export function moveSource(order: string[], id: string, dir: -1 | 1): string[] {
  const o = cleanOrder(order), i = o.indexOf(id), j = i + dir;
  if (i < 0 || j < 0 || j >= o.length) return o;
  [o[i], o[j]] = [o[j], o[i]];
  return o;
}

/** Choose a source (it goes last) or drop it. The last chosen source cannot be dropped: Custom never has an empty list. */
export function chooseSource(order: string[], id: string, on: boolean): string[] {
  const o = cleanOrder(order);
  if (on) return o.includes(id) || !CUSTOM_SOURCES.includes(id) ? o : [...o, id];
  return o.length <= 1 ? o : o.filter((x) => x !== id);
}

/** The list Custom starts from: the stored one, else the sources that can give the current format (Auto's choice). */
export function startOrder(order: unknown, offers: string[]): string[] {
  const o = cleanOrder(order);
  if (o.length) return o;
  const f = cleanOrder(offers);
  return f.length ? f : [CUSTOM_SOURCES[0]];
}

/** Chosen sources that cannot give the current format (Go explains them on the failed row too). `offers` null = unknown. */
export const cannotGive = (order: string[], offers: string[] | null): string[] => (offers ? order.filter((x) => !offers.includes(x)) : []);
