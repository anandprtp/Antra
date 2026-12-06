// The one download queue store for the app (lives across routes so a job that ends while Settings is open still plays
// its sound and keeps its summary for later). Real bindings through lib/api; logic in lib/downloads.ts.
import { writable } from 'svelte/store';
import { createDownloads, type Job } from '../../lib/downloads';
import { playJobEnd } from '../../lib/sfx';
import {
  DownloadStatus, DownloadPause, DownloadResume, DownloadCancel, DownloadCancelAll, DownloadClearFinished, DownloadRetry,
  DownloadRetryFailed, DownloadDismiss,
} from '../../lib/api';

export const downloads = createDownloads({
  status: () => DownloadStatus(), sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  pause: () => DownloadPause(), resume: () => DownloadResume(), cancel: (id) => DownloadCancel(id), cancelAll: () => DownloadCancelAll(),
  clearFinished: () => DownloadClearFinished(), retry: (id) => DownloadRetry(id), retryFailed: (id) => DownloadRetryFailed(id),
  dismiss: (id) => DownloadDismiss(id),
});

/** Ended jobs whose summary has not been seen yet, oldest first (the view shows the first). */
export const unseen = writable<string[]>([]);

downloads.onEnd((j: Job) => {
  playJobEnd(); // C6-R9: once per job, never per track
  unseen.update((l) => (l.includes(j.id) ? l : [...l, j.id]));
});
