// Album availability (Tools tab): a Spotify or Deezer album link goes to Go (AlbumAvailability), which answers per
// country. Each state reads by its words and its icon, never by colour alone.
import { t } from './i18n';
import type { IconName } from './icons';

export interface Country { code: string; name: string; state: string }
export interface Availability { title: string; artist: string; label: string; upc: string; artUrl: string; countries: Country[]; notes: string[] }
export interface Result { a: Availability | null; err: string }

export const UNSUPPORTED = t('tools.availability.unsupported');
export const FAILED = t('tools.availability.failed');

const LINK = /^(?:https?:\/\/)?(?:open\.spotify\.com\/(?:intl-[a-z]{2}(?:-[a-z]+)?\/)?album\/[A-Za-z0-9]{10,}|(?:www\.)?deezer\.com\/(?:[a-z]{2}\/)?album\/\d+)(?:[/?#]|$)/i;
export const supported = (link: string) => LINK.test((link ?? '').trim());

export type Tone = 'positive' | 'caution' | 'negative' | 'muted';
const STATES: Record<string, { label: string; icon: IconName; tone: Tone }> = {
  ok: { label: t('tools.availability.s_ok'), icon: 'check', tone: 'positive' },
  warn: { label: t('tools.availability.s_warn'), icon: 'alert-triangle', tone: 'caution' },
  muted: { label: t('tools.availability.s_muted'), icon: 'x', tone: 'negative' },
  missing: { label: t('tools.availability.s_missing'), icon: 'help', tone: 'muted' },
};
export const STATE_IDS = ['ok', 'warn', 'muted', 'missing'] as const;
export const stateInfo = (s: string) => (Object.hasOwn(STATES, s) ? STATES[s] : STATES.missing);
const norm = (s: string) => (Object.hasOwn(STATES, s) ? s : 'missing') as (typeof STATE_IDS)[number];

export function filterCountries(list: Country[], q: string, state: string): Country[] {
  const k = (q ?? '').trim().toLowerCase();
  return list
    .filter((c) => (state === 'all' || norm(c.state) === state) && (!k || c.name.toLowerCase().includes(k) || c.code.toLowerCase() === k))
    .sort((a, b) => a.name.localeCompare(b.name));
}

export function tally(list: Country[]) {
  const c = { ok: 0, warn: 0, muted: 0, missing: 0, total: list.length };
  for (const x of list) c[norm(x.state)]++;
  return c;
}

/** One lookup at a time from the UI's point of view: an answer to an older request comes back as null. */
export function createLookup(api: { AlbumAvailability(link: string): Promise<Result> }) {
  let seq = 0;
  return {
    async check(link: string): Promise<Result | null> {
      const l = (link ?? '').trim();
      const my = ++seq;
      if (!supported(l)) return { a: null, err: UNSUPPORTED };
      let r: Result;
      try { r = await api.AlbumAvailability(l); } catch { r = { a: null, err: FAILED }; }
      if (my !== seq) return null;
      if (!r?.a && r?.err) console.debug('[availability]', r.err); // raw backend text goes to the log, never the screen
      return r?.a ? { a: r.a, err: '' } : { a: null, err: FAILED };
    },
  };
}
