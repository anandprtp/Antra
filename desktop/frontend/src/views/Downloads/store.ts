// The one download queue store for the app (lives across routes so a job that ends while Settings is open still plays
// its sound and keeps its summary for later). Real bindings through lib/api; logic in lib/downloads.ts.
import { writable } from 'svelte/store';
import { createDownloads, type Job } from '../../lib/downloads';
import { playJobEnd } from '../../lib/sfx';
import { getSound, getSoundVol } from '../../lib/palette';
import {
  DownloadStatus, DownloadPause, DownloadResume, DownloadCancel, DownloadCancelAll, DownloadClearFinished, DownloadRetry,
  DownloadRetryFailed, DownloadDismiss,
} from '../../lib/api';

export const downloads = createDownloads({
  status: () => DownloadStatus(),
  sleep: (ms, signal) => new Promise((r) => { const id = setTimeout(r, ms); signal.addEventListener('abort', () => clearTimeout(id)); }),
  pause: () => DownloadPause(), resume: () => DownloadResume(), cancel: (id) => DownloadCancel(id), cancelAll: () => DownloadCancelAll(),
  clearFinished: () => DownloadClearFinished(), retry: (id) => DownloadRetry(id), retryFailed: (id) => DownloadRetryFailed(id),
  dismiss: (id) => DownloadDismiss(id),
});

/** Ended jobs whose summary has not been seen yet, oldest first (the view shows the first). */
export const unseen = writable<string[]>([]);

downloads.onEnd((jobs: Job[]) => {
  // v2 FEAT-13: an end that saved nothing (all skipped, all failed) stays silent
  if (jobs.some((j) => (j.summary?.Done ?? 0) > 0)) playJobEnd(getSound(), getSoundVol()); // C6-R9: once when jobs end (Cancel all ending several in one poll is still one sound), never per track
  unseen.update((l) => [...l, ...jobs.map((j) => j.id).filter((id) => !l.includes(id))]);
});
