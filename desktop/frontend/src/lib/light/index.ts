/* Cover light, public API: lightFor(url) reads a 64x64 copy on the main thread (cheap) and does the
   maths in a worker; results are cached per URL (LRU). The image must be CORS-clean (crossorigin
   anonymous + Access-Control-Allow-Origin), else the canvas is tainted and the answer is null.
   Import './light.css' once (it registers the eased --light-* properties). */
import { extractLight, type Light } from './extract';
import { LRU } from './lru';
import LightWorker from './worker?worker';

export { NEUTRAL, cssOklch, oklchToRgb, type Light, type Oklch } from './extract';
export { setRoomLight, localLight, unwrapHue } from './room';

type Pixels = (url: string) => Promise<Uint8ClampedArray | null>;
type Compute = (px: Uint8ClampedArray) => Promise<Light>;

const done = new LRU<string, Light>(96);
const pending = new Map<string, Promise<Light | null>>();

async function readPixels(url: string): Promise<Uint8ClampedArray | null> {
  const img = new Image();
  img.crossOrigin = 'anonymous';
  img.decoding = 'async';
  img.src = url;
  try {
    await img.decode();
    const cv = document.createElement('canvas');
    cv.width = cv.height = 64;
    const cx = cv.getContext('2d', { willReadFrequently: true });
    if (!cx) return null;
    cx.drawImage(img, 0, 0, 64, 64);
    return cx.getImageData(0, 0, 64, 64).data; // throws on a tainted canvas
  } catch { return null; }
}

let worker: Worker | null | undefined, seq = 0;
const waiting = new Map<number, (l: Light) => void>();
function inWorker(px: Uint8ClampedArray): Promise<Light> {
  if (worker === undefined) {
    try {
      worker = new LightWorker();
      worker.onmessage = (e: MessageEvent<{ id: number; light: Light }>) => { waiting.get(e.data.id)?.(e.data.light); waiting.delete(e.data.id); };
    } catch { worker = null; }
  }
  if (!worker) return Promise.resolve(extractLight(px)); // no workers: 4096 pixels on the main thread is ~1 ms
  const id = ++seq, w = worker;
  return new Promise((res) => { waiting.set(id, res); w.postMessage({ id, pixels: px }, [px.buffer]); });
}

let deps: { pixels: Pixels; compute: Compute } = { pixels: readPixels, compute: inWorker };
/** Tests only: replace the pixel reader and the compute step. */
export function _setDeps(d: Partial<typeof deps>): void { deps = { ...deps, ...d }; }

/** The light for a cover URL (cached), or null when the image cannot be read. */
export function lightFor(url: string): Promise<Light | null> {
  const hit = done.get(url);
  if (hit) return Promise.resolve(hit);
  const inflight = pending.get(url);
  if (inflight) return inflight;
  const p = deps.pixels(url)
    .then((px) => (px ? deps.compute(px) : null))
    .catch(() => null)
    .then((l) => { pending.delete(url); if (l) done.set(url, l); return l; });
  pending.set(url, p);
  return p;
}

/** Synchronous cache peek, e.g. for a dominant-colour placeholder before the image loads. */
export const peekLight = (url: string): Light | undefined => done.get(url);
