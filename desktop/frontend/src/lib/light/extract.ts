/* The light of a cover: pure maths, no DOM, so it runs in the worker and in Node tests.
   Ported from Antra-Web artwork-theme.js (OKLCH, chroma-weighted hue histogram) and aurora.js
   paletteFrom (four aurora colours), unified into one pass. Lightness never comes from the cover:
   the accent sits at L 0.72 and is only raised when its contrast on #000 would drop below 4.5:1. */

export type Oklch = [l: number, c: number, h: number];

export interface Light {
  l: number;          // accent lightness (0..1), >= 0.72, raised until 4.5:1 on black holds
  c: number;          // accent chroma, sRGB-safe at l
  h: number;          // main hue, degrees
  h2: number;         // second hue, degrees
  aurora: Oklch[];    // 4 colours for the aurora field, each sRGB-safe
  achromatic: boolean;
  dominant: string;   // #rrggbb mean colour, for placeholders
}

export const ACCENT_L = 0.72;
export const MIN_CONTRAST = 4.5;

export const NEUTRAL: Light = {
  l: 0.9, c: 0, h: 250, h2: 250, achromatic: true, dominant: '#1a1a1a',
  aurora: [[0.3, 0, 250], [0.42, 0, 250], [0.36, 0, 250], [0.6, 0, 250]],
};

/* ── colour conversion ─────────────────────────────────────────────── */

const toLin = (c8: number) => { const c = c8 / 255; return c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4); };
const toGamma = (c: number) => (c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055);

export function rgbToOklch(r8: number, g8: number, b8: number): Oklch {
  const r = toLin(r8), g = toLin(g8), b = toLin(b8);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s;
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  let H = (Math.atan2(B, A) * 180) / Math.PI;
  if (H < 0) H += 360;
  return [L, Math.sqrt(A * A + B * B), H];
}

/** OKLCH -> linear sRGB (unclamped: values outside 0..1 mean out of gamut). */
export function oklchToLinear(L: number, C: number, H: number): [number, number, number] {
  const hr = (H * Math.PI) / 180, A = C * Math.cos(hr), B = C * Math.sin(hr);
  const l = (L + 0.3963377774 * A + 0.2158037573 * B) ** 3;
  const m = (L - 0.1055613458 * A - 0.0638541728 * B) ** 3;
  const s = (L - 0.0894841775 * A - 1.291485548 * B) ** 3;
  return [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ];
}

/** OKLCH -> sRGB 0..1 (gamma encoded, clamped). */
export function oklchToRgb(L: number, C: number, H: number): [number, number, number] {
  const [r, g, b] = oklchToLinear(L, C, H);
  const f = (v: number) => Math.min(1, Math.max(0, toGamma(Math.min(1, Math.max(0, v)))));
  return [f(r), f(g), f(b)];
}

const inGamut = (L: number, C: number, H: number) => oklchToLinear(L, C, H).every((v) => v >= -1e-4 && v <= 1 + 1e-4);

/** Largest chroma at (L, H) that stays inside sRGB. */
export function maxChroma(L: number, H: number): number {
  let lo = 0, hi = 0.4;
  for (let i = 0; i < 18; i++) { const mid = (lo + hi) / 2; if (inGamut(L, mid, H)) lo = mid; else hi = mid; }
  return lo;
}

/** WCAG contrast of an OKLCH colour (gamut-clamped) against #000. */
export function contrastOnBlack(L: number, C: number, H: number): number {
  const [r, g, b] = oklchToLinear(L, Math.min(C, maxChroma(L, H)), H).map((v) => Math.min(1, Math.max(0, v)));
  return (0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05) / 0.05;
}

/** Raise L (never drop the chroma to grey) until the colour holds `min`:1 on black. */
export function ensureContrast(L: number, C: number, H: number, min = MIN_CONTRAST): { l: number; c: number } {
  let l = L;
  while (contrastOnBlack(l, C, H) < min && l < 0.99) l = Math.min(0.99, l + 0.01);
  return { l, c: Math.min(C, maxChroma(l, H)) };
}

export function hex(r: number, g: number, b: number): string {
  return '#' + [r, g, b].map((v) => Math.round(Math.min(1, Math.max(0, v)) * 255).toString(16).padStart(2, '0')).join('');
}

export const arc = (a: number, b: number) => { const d = Math.abs(a - b) % 360; return d > 180 ? 360 - d : d; };

/* ── extraction ────────────────────────────────────────────────────── */

const BUCKETS = 24; // 15 degrees each

interface Hist { w: Float64Array; cnt: Float64Array; sx: Float64Array; sy: Float64Array; n: number }

function histogram(lch: Oklch[], minC: number, minL: number, maxL: number): Hist | null {
  const w = new Float64Array(BUCKETS), cnt = new Float64Array(BUCKETS), sx = new Float64Array(BUCKETS), sy = new Float64Array(BUCKETS);
  let n = 0;
  for (const [L, C, H] of lch) {
    if (C < minC || L < minL || L > maxL) continue;
    const b = Math.min(BUCKETS - 1, Math.floor((H / 360) * BUCKETS)), rad = (H * Math.PI) / 180;
    // weighted by chroma: a flat wall of near-grey cannot outvote a smaller colourful region
    w[b] += C; cnt[b] += 1; sx[b] += Math.cos(rad) * C; sy[b] += Math.sin(rad) * C; n++;
  }
  return n ? { w, cnt, sx, sy, n } : null;
}

const bucketHue = (h: Hist, i: number) => { const a = (Math.atan2(h.sy[i], h.sx[i]) * 180) / Math.PI; return a < 0 ? a + 360 : a; };

/** Mean chroma of real covers' main bucket sits at ~0.03-0.15; map that onto a light that stays calm. */
const lightChroma = (art: number) => 0.07 + (Math.min(0.15, Math.max(0.03, art)) - 0.03) / 0.12 * 0.12;

const AURORA_L = [0.46, 0.56, 0.52, 0.68];

/** RGBA pixels (a 64x64 copy of the cover) -> the light. */
export function extractLight(px: ArrayLike<number>): Light {
  const lch: Oklch[] = [];
  let sr = 0, sg = 0, sb = 0;
  for (let i = 0; i + 3 < px.length; i += 4) {
    if (px[i + 3] < 125) continue; // transparent
    lch.push(rgbToOklch(px[i], px[i + 1], px[i + 2]));
    sr += toLin(px[i]); sg += toLin(px[i + 1]); sb += toLin(px[i + 2]);
  }
  const total = lch.length;
  if (!total) return NEUTRAL;
  const dominant = hex(toGamma(sr / total), toGamma(sg / total), toGamma(sb / total));

  // strict pass, then a relaxed one for covers that are nearly all dark, blown out or muted
  const hist = histogram(lch, 0.04, 0.25, 0.9) || histogram(lch, 0.015, 0.1, 0.96);
  // under 3% colourful pixels (a B/W photo, maybe with a tiny logo): neutral white light, on purpose
  if (!hist || hist.n < total * 0.03) return { ...NEUTRAL, dominant };

  const order = Array.from({ length: BUCKETS }, (_, i) => i).filter((i) => hist.w[i] > 0).sort((a, b) => hist.w[b] - hist.w[a]);
  const best = order[0], h = bucketHue(hist, best);
  const artC = hist.w[best] / hist.cnt[best];

  // second hue: the strongest other bucket at least 25 degrees away with real weight, else a neighbour
  const other = order.find((i) => i !== best && hist.w[i] >= hist.w[best] * 0.15 && arc(bucketHue(hist, i), h) >= 25);
  const h2 = other !== undefined ? bucketHue(hist, other) : (h + 330) % 360;

  const { l, c } = ensureContrast(ACCENT_L, lightChroma(artC), h); // also clamps chroma to sRGB at the final L

  // aurora: up to 4 distinct strong hues, padded with neighbours of the main one
  const hues: number[] = [];
  for (const i of order) {
    const hh = bucketHue(hist, i);
    if (hues.length < 4 && hist.w[i] >= hist.w[best] * 0.05 && hues.every((x) => arc(x, hh) >= 20)) hues.push(hh);
  }
  const pad = [0, 18, -18, 30];
  while (hues.length < 4) hues.push((h + pad[hues.length] + 360) % 360);
  const aurora = hues.map((hh, k): Oklch => {
    const L = AURORA_L[k];
    return [L, Math.min(c * 1.15, maxChroma(L, hh)), hh];
  });

  return { l, c, h, h2, aurora, achromatic: false, dominant };
}

export const cssOklch = ([l, c, h]: Oklch) => `oklch(${l.toFixed(3)} ${c.toFixed(3)} ${h.toFixed(1)})`;
