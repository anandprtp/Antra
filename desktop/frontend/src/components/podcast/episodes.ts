// Episode picker logic (C7-R6): newest first, a filter for long shows, and a first selection that never picks a
// whole back catalogue by itself.
export type Episode = { RowID: string; Title: string; Artist: string; Album: string; DurationMs: number; Date?: string };

/** Newest first by date (YYYY-MM-DD...); episodes with no date keep their feed order, after the dated ones. */
export function newestFirst<T extends Episode>(eps: T[]): T[] {
  return eps.map((e, i) => ({ e, i })).sort((a, b) => {
    const x = a.e.Date || '', y = b.e.Date || '';
    if (x && y && x !== y) return x < y ? 1 : -1;
    if (!x !== !y) return x ? -1 : 1;
    return a.i - b.i;
  }).map((v) => v.e);
}

/** One episode link: that episode. A show: only the newest. */
export const firstPick = (eps: Episode[]): string[] => (eps.length ? [newestFirst(eps)[0].RowID] : []);

const fold = (s: string) => s.toLocaleLowerCase().normalize('NFKD').replace(/\p{M}/gu, '');
export function matches(e: Episode, q: string): boolean {
  const f = fold(q.trim());
  return !f || fold(e.Title).includes(f);
}
