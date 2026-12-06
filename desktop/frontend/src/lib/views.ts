// Views that are not first paint load as their own chunks (from Antra-GO's lib/views.ts): fetched when the app is idle,
// and at the latest when their route opens. Wave B replaces each stub in place, so this table does not change.
import { writable } from 'svelte/store';
import type { Component } from 'svelte';

const LOADERS = {
  settings: () => import('../views/SettingsStub.svelte'),
  start: () => import('../views/StartStub.svelte'),
};
export type ViewKey = keyof typeof LOADERS;

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export const views = writable<Partial<Record<ViewKey, Component<any>>>>({});
const pending: Partial<Record<ViewKey, Promise<void>>> = {};

/** Loads one view's chunk once; a failed fetch is retried on the next call. */
export function loadView(k: ViewKey): Promise<void> {
  return (pending[k] ??= LOADERS[k]().then((m) => { views.update((v) => ({ ...v, [k]: m.default })); }, () => { delete pending[k]; }));
}

/** The lazy view a route shows, if any. */
export const viewFor = (name: string): ViewKey | null => (name in LOADERS ? (name as ViewKey) : null);

/** Fetch them all, one after another, so the idle preload never competes with itself. */
export async function preloadViews(): Promise<void> {
  for (const k of Object.keys(LOADERS) as ViewKey[]) await loadView(k);
}
