// The sidebar folded to its icon rail by choice (operator 2026-12-01: "the panel keeps a lot of space"), remembered on this
// device. It sets `data-rail` on the root, which makes --side-w 64px (styles/ui.css): the sidebar, the title strip's brand
// and the content column all follow from that one value. Width never forces it (a forced rail made the fold button do
// nothing on a 150%-scaled screen, owner 2026-12-19); a narrow window only picks the first state when none is stored.
import { writable, type Readable } from 'svelte/store';

export const RAIL_KEY = 'antra.free.rail';
type Store = Pick<Storage, 'getItem' | 'setItem'>;

export function createRail(o: { storage?: Store | null; root?: { dataset: DOMStringMap } | null; narrow?: boolean } = {}) {
  const st = o.storage;
  let on = !!o.narrow;
  try { const v = st?.getItem(RAIL_KEY); if (v === '1' || v === '0') on = v === '1'; } catch { /* blocked: the width default */ }
  const s = writable(on);
  const apply = (v: boolean) => { if (o.root) { if (v) o.root.dataset.rail = ''; else delete o.root.dataset.rail; } };
  apply(on);
  function set(v: boolean) {
    on = v; s.set(v); apply(v);
    try { st?.setItem(RAIL_KEY, v ? '1' : '0'); } catch { /* not remembered: still applied now */ }
  }
  return { rail: s as Readable<boolean>, set, toggle: () => set(!on) };
}

const doc = typeof document !== 'undefined' ? document : null;
const one = createRail({ storage: (() => { try { return window.localStorage; } catch { return null; } })(), root: doc?.documentElement ?? null,
  narrow: typeof window !== 'undefined' && window.innerWidth < 1100 });
export const rail = one.rail;
export const toggleRail = one.toggle;
