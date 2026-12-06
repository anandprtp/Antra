/* Writes a light onto the page as custom properties. light.css registers them with @property so a
   change eases over --t-5; without @property (old webkit2gtk) the swap is instant. */
import type { Light } from './extract';

/** The hue to write so an eased number takes the short way round: 350 -> 10 becomes 350 -> 370. */
export function unwrapHue(prev: number | null, next: number): number {
  if (prev === null || !Number.isFinite(prev)) return next;
  const d = ((((next - prev) % 360) + 540) % 360) - 180;
  const v = prev + d;
  // shortcut: re-centre only after ten full turns; that one change eases the long way once
  return Math.abs(v) > 3600 ? ((v % 360) + 360) % 360 : v;
}

interface Styled { style: { setProperty(k: string, v: string): void; getPropertyValue(k: string): string }; setAttribute?(k: string, v: string): void }

function write(el: Styled, light: Light): void {
  const s = el.style, num = (k: string) => { const v = parseFloat(s.getPropertyValue(k)); return Number.isFinite(v) ? v : null; };
  s.setProperty('--light-l', light.l.toFixed(3));
  s.setProperty('--light-c', light.c.toFixed(4));
  // an achromatic light keeps the previous hue so the room does not spin through the wheel on its way to white
  if (!light.achromatic || num('--light-h') === null) {
    s.setProperty('--light-h', unwrapHue(num('--light-h'), light.h).toFixed(2));
    s.setProperty('--light-h2', unwrapHue(num('--light-h2'), light.h2).toFixed(2));
  }
}

/** The playing track's light, for the whole room. */
export function setRoomLight(light: Light, root: Styled = document.documentElement): void { write(root, light); }

/** A page's own tint (release header). `data-light` makes light.css recompute --light/--light-dim/--light-tint here. */
export function localLight(el: Styled, light: Light): void { write(el, light); el.setAttribute?.('data-light', ''); }
