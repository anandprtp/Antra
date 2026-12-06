// Sponsor toast (C6-R8): at most once every 7 days, after the 3rd finished job since the last toast, never while a
// job runs. Stored as antra.free.sponsor {count, last}. Showing the toast resets the counter; Not now does too.
import { toast } from './toast';
import { t } from './i18n';
import { OpenExternal } from './api';
import { PATREON_URL } from './links';

export const SPONSOR_KEY = 'antra.free.sponsor';
const JOBS = 3, GAP = 7 * 86400000;
type Store = Pick<Storage, 'getItem' | 'setItem'>;
type State = { count: number; last: number };

export function createSponsor(o: { storage?: Store; now?: () => number } = {}) {
  const now = o.now ?? Date.now;
  let st = o.storage;
  if (!st) try { st = localStorage; } catch { /* none */ }
  const load = (): State => {
    try { const j = JSON.parse(st?.getItem(SPONSOR_KEY) ?? ''); return { count: Number(j.count) || 0, last: Number(j.last) || 0 }; } catch { return { count: 0, last: 0 }; }
  };
  const save = (s: State) => { try { st?.setItem(SPONSOR_KEY, JSON.stringify(s)); } catch { /* private mode */ } };
  const reset = () => save({ count: 0, last: now() });
  return {
    finished() { const s = load(); s.count++; save(s); },
    due(running: boolean): boolean { const s = load(); return !running && s.count >= JOBS && (s.last === 0 || now() - s.last >= GAP); },
    shown: reset,
    notNow: reset,
  };
}

const shared = createSponsor();
/** Call when a whole job ends; `running` = another job is still going. Shows the toast when due. */
export function jobFinished(running: boolean): void {
  shared.finished();
  checkSponsor(running);
}
export function checkSponsor(running: boolean): void {
  if (!shared.due(running)) return;
  shared.shown(); // showing counts as the ask; dismissing it (Not now) leaves the reset in place
  toast(t('start.sponsor'), { action: { label: t('start.sponsor_support'), run: () => void OpenExternal(PATREON_URL).catch(() => {}) }, ms: 12000 });
}
