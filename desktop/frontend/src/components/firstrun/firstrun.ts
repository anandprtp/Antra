// First run: two steps, sign in then choose the music folder. The flag is per computer (localStorage, antra.free.firstrun).
export const FIRSTRUN_KEY = 'antra.free.firstrun';
export const STEPS = ['signin', 'folder'] as const;
export type Step = (typeof STEPS)[number] | 'done';
type Store = Pick<Storage, 'getItem' | 'setItem'>;
const ls = (): Store | undefined => { try { return localStorage; } catch { return undefined; } };

export function firstRunDone(st: Store | undefined = ls()): boolean {
  try { return st?.getItem(FIRSTRUN_KEY) === 'done'; } catch { return false; }
}
export function finishFirstRun(st: Store | undefined = ls()): void {
  try { st?.setItem(FIRSTRUN_KEY, 'done'); } catch { /* private mode */ }
}
export const stepFor = (signedIn: boolean, library: string): Step => (!signedIn ? 'signin' : !library ? 'folder' : 'done');
/** Skip exists only at the folder step, and only once signed in: free downloads need the account. */
export const canSkip = (step: Step, signedIn: boolean): boolean => signedIn && step === 'folder';
export const needsFirstRun = (signedIn: boolean, library: string, st: Store | undefined = ls()): boolean =>
  stepFor(signedIn, library) !== 'done' && !firstRunDone(st);
