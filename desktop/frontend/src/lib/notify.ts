// Notification bell (top right of the title strip): new Antra releases and events worth coming back to (a download job
// that finished, an auto-sync that queued tracks). Kept in localStorage, newest 30; the dot counts what arrived since the
// panel was last opened. Entries hold a copy key + values, never raw error text. Pure helpers are exported for tests.
import { writable } from 'svelte/store';
import type { UpdateInfo } from './update';
import type { Job } from './downloads';

export type Note = { id: string; key: string; vars?: Record<string, string | number>; at: number; go?: 'download' | 'settings' };
export const NOTES_KEY = 'antra.free.notes';
export const SEEN_KEY = 'antra.free.notes.seen';
export const MAX_NOTES = 30;

type Store = Pick<Storage, 'getItem' | 'setItem'>;
function storage(): Store | undefined { try { return localStorage; } catch { return undefined; } }

const isNote = (n: unknown): n is Note => !!n && typeof n === 'object' && typeof (n as Note).id === 'string'
  && typeof (n as Note).key === 'string' && (n as Note).key.startsWith('shell.bell.') && Number.isFinite((n as Note).at);

export function loadNotes(st: Store | undefined = storage()): Note[] {
  try { const v = JSON.parse(st?.getItem(NOTES_KEY) ?? '[]'); return Array.isArray(v) ? v.filter(isNote).slice(0, MAX_NOTES) : []; } catch { return []; }
}
export function loadSeen(st: Store | undefined = storage()): number {
  try { return Number(st?.getItem(SEEN_KEY)) || 0; } catch { return 0; }
}

/** The list with n first; an entry with the same id is replaced (it moves up only if it is newer). */
export function addNote(list: Note[], n: Note): Note[] {
  const old = list.find((x) => x.id === n.id);
  if (old && old.at >= n.at) return list;
  return [n, ...list.filter((x) => x.id !== n.id)].sort((a, b) => b.at - a.at).slice(0, MAX_NOTES);
}
export const unread = (list: Note[], seenAt: number): number => list.filter((n) => n.at > seenAt).length;

/** A release on offer (or downloaded, waiting for a restart) is a note, once per version. */
export function fromUpdate(i: UpdateInfo | null, now = Date.now()): Note | null {
  if (!i || !i.latest || (i.state !== 'available' && i.state !== 'ready')) return null;
  return { id: 'update:' + i.latest, key: 'shell.bell.update', vars: { version: i.latest }, at: now, go: 'settings' };
}

/** A finished job is a note with its counts; a stopped one only when something was saved. */
export function fromJob(j: Job, now = Date.now()): Note | null {
  const saved = j.counts.done + j.counts.skipped;
  if (j.state !== 'done' && !(j.state === 'stopped' && saved > 0)) return null;
  const name = (j.name || '').slice(0, 120);
  return { id: 'job:' + j.id, key: j.counts.failed ? 'shell.bell.job_partly' : 'shell.bell.job_done',
    vars: { name, done: saved, failed: j.counts.failed }, at: now, go: 'download' };
}

export const notes = writable<Note[]>(loadNotes());
export const seenAt = writable<number>(loadSeen());

export function notify(n: Note | null, st: Store | undefined = storage()): void {
  if (!n) return;
  notes.update((l) => {
    const next = addNote(l, n);
    if (next !== l) { try { st?.setItem(NOTES_KEY, JSON.stringify(next)); } catch { /* private mode */ } }
    return next;
  });
}
export function markSeen(now = Date.now(), st: Store | undefined = storage()): void {
  try { st?.setItem(SEEN_KEY, String(now)); } catch { /* private mode */ }
  seenAt.set(now);
}
export function clearNotes(st: Store | undefined = storage()): void {
  try { st?.setItem(NOTES_KEY, '[]'); } catch { /* private mode */ }
  notes.set([]);
}
