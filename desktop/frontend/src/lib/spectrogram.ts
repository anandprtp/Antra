// The analyzer's spectrogram maths (C7-R9): Go sends quantised columns (Cols[t][f], 0..255 = -100..0 dB, row 0 is
// 0 Hz, the top row maxHz), the UI paints them with a colour map, and zooms, pans and reads under the pointer.
// Pure functions only: the canvas work lives in components/analyzer/Spectrogram.svelte.

export type MapName = 'magma' | 'viridis' | 'grey';
export const MAPS: MapName[] = ['magma', 'viridis', 'grey'];

const STOPS: Record<MapName, string[]> = {
  magma: ['000004', '180f3d', '440f76', '721f81', '9e2f7f', 'cd4071', 'f1605d', 'fd9668', 'fcfdbf'],
  viridis: ['440154', '472d7b', '3b528b', '2c728e', '21918c', '28ae80', '5ec962', 'addc30', 'fde725'],
  grey: ['000000', 'ffffff'],
};
const rgb = (h: string) => [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16));

/** A 256-entry RGB lookup: 0 is the map's first stop, 255 its last, evenly interpolated between. */
export function lut(name: MapName): Uint8ClampedArray {
  const s = (STOPS[name] ?? STOPS.magma).map(rgb);
  const out = new Uint8ClampedArray(256 * 3);
  for (let v = 0; v < 256; v++) {
    const p = (v / 255) * (s.length - 1);
    const i = Math.min(Math.floor(p), s.length - 2), f = p - i;
    for (let c = 0; c < 3; c++) out[v * 3 + c] = Math.round(s[i][c] + (s[i + 1][c] - s[i][c]) * f);
  }
  return out;
}

export const isMap = (v: unknown): v is MapName => typeof v === 'string' && (MAPS as string[]).includes(v);

/** Go's [][]byte arrives as base64 strings (Wails' model says number[][]): accept both. */
export function decodeCols(cols: unknown): Uint8Array[] {
  if (!Array.isArray(cols)) return [];
  return cols.map((c) => {
    if (typeof c === 'string') {
      const b = atob(c);
      const u = new Uint8Array(b.length);
      for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i);
      return u;
    }
    if (c instanceof Uint8Array) return c;
    return Array.isArray(c) ? Uint8Array.from(c as number[]) : new Uint8Array(0);
  });
}

/** What part of the picture is shown, as fractions: x0..x1 of the time, y0..y1 of the frequency (y0 = low). */
export interface View { x0: number; x1: number; y0: number; y1: number }
export const FULL: View = { x0: 0, x1: 1, y0: 0, y1: 1 };
export const MAX_ZOOM = 64;

const span = (w: number) => Math.min(1, Math.max(1 / MAX_ZOOM, w));
const place = (lo: number, w: number) => Math.min(1 - w, Math.max(0, lo));

/** Zoom by `factor` (>1 in) about the point (px, py) of the canvas (0..1, py from the top): that point stays put. */
export function zoomAt(v: View, px: number, py: number, factor: number, axes: 'xy' | 'x' = 'xy'): View {
  const w = v.x1 - v.x0, h = v.y1 - v.y0;
  const dx = v.x0 + px * w, dy = v.y1 - py * h;
  const nw = span(w / factor), nh = axes === 'x' ? h : span(h / factor);
  const x0 = place(dx - px * nw, nw), y0 = place(dy - (1 - py) * nh, nh);
  return { x0, x1: x0 + nw, y0, y1: y0 + nh };
}

/** Drag by (dx, dy) canvas fractions (right and down positive): the picture follows the hand, never past its edges. */
export function pan(v: View, dx: number, dy: number): View {
  const w = v.x1 - v.x0, h = v.y1 - v.y0;
  const x0 = place(v.x0 - dx * w, w), y0 = place(v.y0 + dy * h, h);
  return { x0, x1: x0 + w, y0, y1: y0 + h };
}

export const isFull = (v: View) => v.x0 <= 0 && v.x1 >= 1 && v.y0 <= 0 && v.y1 >= 1;

export interface Grid { cols: Uint8Array[]; maxHz: number; seconds: number }
export interface Reading { col: number; row: number; sec: number; hz: number; db: number }

/** The cell under (px, py) and what it holds, read from the column grid (cell centres, not the raw pointer). */
export function readAt(v: View, px: number, py: number, g: Grid): Reading | null {
  const nc = g.cols.length, nr = g.cols[0]?.length ?? 0;
  if (!nc || !nr || px < 0 || px > 1 || py < 0 || py > 1) return null;
  const col = Math.min(nc - 1, Math.floor((v.x0 + px * (v.x1 - v.x0)) * nc));
  const row = Math.min(nr - 1, Math.max(0, Math.floor((v.y1 - py * (v.y1 - v.y0)) * nr)));
  return { col, row, sec: ((col + 0.5) / nc) * g.seconds, hz: ((row + 0.5) / nr) * g.maxHz, db: (g.cols[col][row] / 255) * 100 - 100 };
}

/** Paint the view into an RGBA buffer of w x h (nearest cell; top row is the highest frequency shown). */
export function paint(out: Uint8ClampedArray, w: number, h: number, cols: Uint8Array[], map: Uint8ClampedArray, v: View): void {
  const nc = cols.length, nr = cols[0]?.length ?? 0;
  if (!nc || !nr) { out.fill(0); return; }
  const rows = new Int32Array(h);
  for (let y = 0; y < h; y++) rows[y] = Math.min(nr - 1, Math.max(0, Math.floor((v.y1 - ((y + 0.5) / h) * (v.y1 - v.y0)) * nr)));
  for (let x = 0; x < w; x++) {
    const col = cols[Math.min(nc - 1, Math.floor((v.x0 + ((x + 0.5) / w) * (v.x1 - v.x0)) * nc))];
    for (let y = 0; y < h; y++) {
      const i = (y * w + x) * 4, m = col[rows[y]] * 3;
      out[i] = map[m]; out[i + 1] = map[m + 1]; out[i + 2] = map[m + 2]; out[i + 3] = 255;
    }
  }
}

/** Round tick values between lo and hi, about `target` of them (1, 2, 2.5 or 5 x 10^n apart). */
export function ticks(lo: number, hi: number, target: number): number[] {
  const range = hi - lo;
  if (!(range > 0) || target < 1) return [];
  const raw = range / target, mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? 10 * mag;
  const out: number[] = [];
  for (let v = Math.ceil(lo / step) * step; v <= hi + 1e-9; v += step) out.push(+v.toFixed(6));
  return out;
}

export const fmtHz = (hz: number) => (hz >= 1000 ? `${+(hz / 1000).toFixed(hz >= 10000 ? 1 : 2)} kHz` : `${Math.round(hz)} Hz`);
export function fmtSec(s: number): string {
  const t = Math.round(Math.max(0, s) * 10) / 10, m = Math.floor(t / 60), r = +(t - m * 60).toFixed(1);
  return `${m}:${r < 10 ? '0' : ''}${Number.isInteger(r) ? r : r.toFixed(1)}`;
}

/** A made-up picture for the empty screen: music-like energy up to wallHz, nothing above (an MP3's flat ceiling). */
export function example(wallHz: number, maxHz = 22050, nc = 240, nr = 96): { cols: Uint8Array[]; maxHz: number; seconds: number } {
  let seed = 11;
  const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  const cols: Uint8Array[] = [];
  for (let c = 0; c < nc; c++) {
    const col = new Uint8Array(nr), beat = c % 12 < 2 ? 28 : 0, swell = 12 * Math.sin(c / 19);
    for (let r = 0; r < nr; r++) {
      const hz = ((r + 0.5) / nr) * maxHz;
      const db = hz > wallHz ? -100 : -20 - hz / 1000 + (rnd() - 0.5) * 14 + beat * Math.exp(-hz / 2500) + swell;
      col[r] = Math.max(0, Math.min(255, Math.round(((db + 100) / 100) * 255)));
    }
    cols.push(col);
  }
  return { cols, maxHz, seconds: 30 };
}
