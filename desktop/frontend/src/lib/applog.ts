// The log panel's pure part (adapted from Antra-GO's lib/applog.ts). Go keeps the redacted lines (internal/applog,
// C6-R11); this parses LogTail answers and keeps what the panel shows. Tested in test_applog.cjs.
import { t } from './i18n';

export const LOG_POLL_MS = 1000;
export const LOG_MAX = 2000; // Go's ring holds the same

/** Go's LogTail answer ({next, lines}), or null when it is not one. */
export function parseTail(r: any): { lines: string[]; next: number } | null {
  if (!r || typeof r !== 'object' || !(r.lines === null || Array.isArray(r.lines)) || !Number.isInteger(r.next) || r.next < 0) return null;
  return { lines: (r.lines ?? []).filter((l: unknown) => typeof l === 'string'), next: r.next };
}

/** The shown lines after new ones arrive: newest last, at most `max`. */
export const mergeLines = (prev: string[], add: string[], max = LOG_MAX): string[] => (add.length ? [...prev, ...add].slice(-max) : prev);

/** LogSave's answer (a basename, '' = cancelled or failed) as a toast text, or null for nothing to say. */
export function saveText(name: string | undefined): string | null {
  const base = (name || '').split(/[\\/]/).pop() || '';
  return base ? t('downloads.log.saved', { name: base }) : null;
}
