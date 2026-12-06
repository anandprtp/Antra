/* Motion system (HANDOFF_ui §6): tokens, springs, tiers with auto-detect, View Transition helper,
   and a debug ?t=0..1 freeze for screenshots. Pair with styles/motion.css. */
import { writable, get } from 'svelte/store';

export const durations = { t1: 120, t2: 200, t3: 320, t4: 480, t5: 900 } as const;
export const easings = {
  out: 'cubic-bezier(.16,1,.3,1)',
  inOut: 'cubic-bezier(.65,0,.35,1)',
  press: 'cubic-bezier(.3,1.4,.6,1)',
} as const;

/** Options for Svelte 5 `new Spring(value, springs.soft)` from 'svelte/motion'. */
export const springs = {
  snappy: { stiffness: 0.22, damping: 0.78 }, // drags, scrubbing
  soft: { stiffness: 0.08, damping: 0.86 },   // lyric scroll, cover follow
  heavy: { stiffness: 0.05, damping: 0.9 },   // the shared cover landing
} as const;

/** CSS linear() easing that traces a Svelte spring (same per-frame integration as svelte/motion),
 *  normalised to the time it takes to settle; the caller picks the duration (e.g. --t-4). */
export function springEasing(o: { stiffness: number; damping: number }, points = 24): string {
  const xs: number[] = [];
  let last = 0, cur = 0;
  for (let f = 0; f < 2000; f++) {
    xs.push(cur);
    const v = cur - last, d = v + (o.stiffness * (1 - cur) - o.damping * v);
    if (Math.abs(d) < 0.001 && Math.abs(1 - cur) < 0.001) break;
    last = cur; cur += d;
  }
  xs.push(1);
  const n = xs.length - 1, out: string[] = [];
  for (let i = 0; i <= points; i++) out.push(+xs[Math.round((i / points) * n)].toFixed(4) + '');
  out[points] = '1';
  return `linear(${out.join(', ')})`;
}

/* ── tiers ─────────────────────────────────────────────────────────── */

export type Tier = 'full' | 'calm' | 'still';
export type MotionPref = 'auto' | Tier;
export interface TierEnv { reducedMotion: boolean; ua: string; batterySaver?: boolean; fps?: number | null }

/** Linux webkit2gtk: AppleWebKit on X11/Wayland Linux that is not a Chromium. */
export const isWebKitGTK = (ua: string) => /Linux/.test(ua) && /AppleWebKit/.test(ua) && !/Chrome|Chromium|Edg|Android/.test(ua);

export function pickTier(env: TierEnv): Tier {
  if (env.reducedMotion) return 'still';
  if (isWebKitGTK(env.ua) || env.batterySaver) return 'calm';
  if (env.fps != null && env.fps < 55) return 'calm';
  return 'full';
}

/** Frames per second over `ms` of requestAnimationFrame (runs only for that window, once). */
export function probeFps(raf: (cb: (t: number) => void) => unknown = requestAnimationFrame, ms = 1000): Promise<number> {
  return new Promise((res) => {
    let first = -1, n = 0;
    const step = (t: number) => {
      if (first < 0) first = t;
      else n++;
      if (t - first >= ms) res((n * 1000) / (t - first));
      else raf(step);
    };
    raf(step);
  });
}

/** Battery saver as far as the web can tell: on battery and at or below 20%. Absent API = false. */
export async function batterySaver(nav: { getBattery?: () => Promise<{ charging: boolean; level: number }> } = navigator as never): Promise<boolean> {
  try {
    if (!nav.getBattery) return false;
    const b = await nav.getBattery();
    // shortcut: no web API exposes the OS saver flag; upgrade if Wails ever reports it
    return !b.charging && b.level <= 0.2;
  } catch { return false; }
}

const PREF_KEY = 'antra.free.motion';
export const tier = writable<Tier>('calm'); // calm until detection settles: no GL work during startup

export function getMotionPref(): MotionPref {
  try { const v = localStorage.getItem(PREF_KEY); if (v === 'full' || v === 'calm' || v === 'still') return v; } catch {}
  return 'auto';
}

function applyTier(t: Tier): Tier {
  tier.set(t);
  try { document.documentElement.dataset.motion = t; } catch {}
  return t;
}

// the last probe's answer: the next launch starts on it and re-probes once the app is idle (a probe under startup load reads low)
const DETECTED_KEY = 'antra.free.motion.detected';
function lastDetected(): Tier | null {
  try { const v = localStorage.getItem(DETECTED_KEY); if (v === 'full' || v === 'calm') return v; } catch {}
  return null;
}
const idle = () => new Promise<void>((r) => {
  const w = globalThis as { requestIdleCallback?: (f: () => void, o?: { timeout: number }) => void; setTimeout?: (f: () => void, ms: number) => void };
  if (w.requestIdleCallback) w.requestIdleCallback(() => r(), { timeout: 4000 }); else if (w.setTimeout) w.setTimeout(r, 1500); else r();
});

let detected: Promise<Tier> | null = null;
async function detect(): Promise<Tier> {
  const mq = typeof matchMedia === 'function' ? matchMedia('(prefers-reduced-motion: reduce)') : null;
  const base: TierEnv = { reducedMotion: !!mq?.matches, ua: typeof navigator === 'object' ? navigator.userAgent : '' };
  if (pickTier(base) !== 'full') return pickTier(base); // no probe when the answer is already known
  const last = lastDetected();
  if (last) { applyTier(last); await idle(); }
  base.batterySaver = await batterySaver();
  if (base.batterySaver) return 'calm';
  // a hidden, minimised or locked window gets a few frames a second: that reads the throttle, not this computer
  let fps = 0;
  for (let i = 0; i < 4 && fps < THROTTLED_FPS; i++) {
    if (i) await idle();
    await visible();
    fps = await probeFps();
  }
  if (fps < THROTTLED_FPS) return last ?? 'calm'; // never measured: nothing stored
  const t = pickTier({ ...base, fps });
  try { localStorage.setItem(DETECTED_KEY, t); } catch {}
  return t;
}
/** Below this the window is being throttled (hidden, locked screen), not slow: the probe is taken again. */
export const THROTTLED_FPS = 20;
const visible = () => new Promise<void>((r) => {
  const d = (globalThis as { document?: Document }).document;
  if (!d || d.visibilityState !== 'hidden') return r();
  const on = () => { if (d.visibilityState !== 'hidden') { d.removeEventListener('visibilitychange', on); r(); } };
  d.addEventListener('visibilitychange', on);
});

/** Resolve the tier (stored preference, else auto-detect) and keep it current. Call once at startup. */
export function initMotion(): Promise<Tier> {
  try {
    document.documentElement.style.setProperty('--ease-heavy', springEasing(springs.heavy));
    matchMedia('(prefers-reduced-motion: reduce)').addEventListener('change', () => { detected = null; void setMotionPref(getMotionPref()); });
  } catch {}
  return setMotionPref(getMotionPref());
}

export async function setMotionPref(p: MotionPref): Promise<Tier> {
  try { if (p === 'auto') localStorage.removeItem(PREF_KEY); else localStorage.setItem(PREF_KEY, p); } catch {}
  if (p !== 'auto') return applyTier(p);
  detected ??= detect();
  const t = await detected;
  return getMotionPref() === 'auto' ? applyTier(t) : get(tier); // a choice made while the probe ran wins

}

/* ── View Transitions ──────────────────────────────────────────────── */

type Update = () => void | Promise<void>;
interface VT { ready: Promise<void>; finished: Promise<void> }

/** Run `update` inside a View Transition when the engine has one and the tier allows travel;
 *  otherwise run `fallback(update)` (e.g. a Svelte crossfade) or just the update. */
export function startViewTransition(update: Update, opts: { fallback?: (u: Update) => void | Promise<void> } = {}): Promise<void> {
  const doc = document as unknown as { startViewTransition?: (u: Update) => VT };
  if (get(tier) === 'still' || typeof doc.startViewTransition !== 'function') {
    return Promise.resolve().then(() => (opts.fallback ? opts.fallback(update) : update())).then(() => {});
  }
  const vt = doc.startViewTransition(update);
  vt.ready.then(() => { if (frozen !== null) freezeAt(frozen); }, () => {}); // ready rejects when skipped; harmless
  return vt.finished;
}

/* ── debug freeze: ?t=0..1 ─────────────────────────────────────────── */

/** The ?t= freeze value, or null. */
export function freezeParam(search: string): number | null {
  const v = new URLSearchParams(search).get('t');
  if (v === null || v === '') return null;
  const n = Number(v);
  return Number.isFinite(n) && n >= 0 && n <= 1 ? n : null;
}

/** Pause every running animation at progress t (0..1) of its active duration. */
export function freezeAt(t: number, doc: { getAnimations?: () => Animation[] } = document): number {
  let n = 0;
  for (const a of doc.getAnimations?.() ?? []) {
    const ct = a.effect?.getComputedTiming();
    if (!ct) continue;
    const delay = Number(ct.delay) || 0, active = Number(ct.activeDuration);
    if (!Number.isFinite(active)) continue; // infinite loops are not choreography
    a.pause();
    a.currentTime = delay + t * active;
    n++;
  }
  return n;
}

let frozen: number | null = null;
/** Debug only: with ?t= in the URL, every animation that starts is frozen at that progress. */
export function installFreeze(search = typeof location === 'object' ? location.search : ''): boolean {
  frozen = freezeParam(search);
  if (frozen === null) return false;
  const t = frozen;
  const loop = () => { freezeAt(t); requestAnimationFrame(loop); }; // debug builds only, never without ?t=
  requestAnimationFrame(loop);
  return true;
}
