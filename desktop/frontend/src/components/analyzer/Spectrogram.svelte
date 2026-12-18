<script lang="ts" module>
  import { lut, paint, ticks, fmtHz, fmtSec, FULL, type MapName, type View } from '../../lib/spectrogram';

  export interface Colors { ground: string; ink: string; faint: string; light: string }
  const AX = { left: 54, bottom: 26, top: 10, right: 12 };

  /** Draw a spectrogram (and, unless compact, its axes and the cutoff mark) into ctx at css size W x H. */
  export function drawInto(ctx: CanvasRenderingContext2D, W: number, H: number, dpr: number, cols: Uint8Array[], maxHz: number, seconds: number,
    map: MapName, v: View, c: Colors, opts: { axes: boolean; cutoffHz?: number }) {
    const m = opts.axes ? AX : { left: 0, bottom: 0, top: 0, right: 0 };
    const pw = Math.max(1, Math.round((W - m.left - m.right) * dpr)), ph = Math.max(1, Math.round((H - m.top - m.bottom) * dpr));
    ctx.save();
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.fillStyle = c.ground;
    ctx.fillRect(0, 0, ctx.canvas.width, ctx.canvas.height);
    const img = ctx.createImageData(pw, ph);
    paint(img.data, pw, ph, cols, lut(map), v);
    ctx.putImageData(img, Math.round(m.left * dpr), Math.round(m.top * dpr));
    ctx.restore();
    if (!opts.axes) return;
    ctx.save();
    ctx.scale(dpr, dpr);
    const x0 = m.left, y0 = m.top, w = W - m.left - m.right, h = H - m.top - m.bottom;
    const lo = v.y0 * maxHz, hi = v.y1 * maxHz, t0 = v.x0 * seconds, t1 = v.x1 * seconds;
    ctx.font = '500 11px Geist, system-ui, sans-serif';
    ctx.fillStyle = c.faint;
    ctx.textBaseline = 'middle';
    ctx.textAlign = 'right';
    for (const f of ticks(lo, hi, Math.max(2, Math.floor(h / 48)))) {
      const y = y0 + h - ((f - lo) / (hi - lo)) * h;
      if (y < y0 + 4 || y > y0 + h - 2) continue;
      ctx.fillText(f >= 1000 ? `${+(f / 1000).toFixed(2)}k` : `${f}`, x0 - 8, y);
      ctx.fillRect(x0 - 4, Math.round(y), 3, 1);
    }
    ctx.textAlign = 'center';
    ctx.textBaseline = 'top';
    for (const s of ticks(t0, t1, Math.max(2, Math.floor(w / 90)))) {
      const x = x0 + ((s - t0) / (t1 - t0)) * w;
      if (x < x0 + 10 || x > x0 + w - 10) continue;
      ctx.fillText(fmtSec(s), x, y0 + h + 8);
      ctx.fillRect(Math.round(x), y0 + h + 1, 1, 4);
    }
    ctx.textAlign = 'left';
    ctx.fillText('Hz', 6, y0);
    const cut = opts.cutoffHz ?? 0;
    if (cut > lo && cut < hi) {
      const y = Math.round(y0 + h - ((cut - lo) / (hi - lo)) * h) + 0.5;
      ctx.strokeStyle = c.light;
      ctx.lineWidth = 1;
      ctx.setLineDash([4, 3]);
      ctx.beginPath(); ctx.moveTo(x0, y); ctx.lineTo(x0 + w, y); ctx.stroke();
      ctx.setLineDash([]);
      const label = fmtHz(cut);
      ctx.font = '600 11px Geist, system-ui, sans-serif';
      const tw = ctx.measureText(label).width + 12;
      ctx.fillStyle = c.ground;
      ctx.fillRect(x0 + w - tw - 6, y - 18, tw, 16);
      ctx.fillStyle = c.light;
      ctx.textBaseline = 'middle';
      ctx.fillText(label, x0 + w - tw, y - 10);
    }
    ctx.restore();
  }

  export function themeColors(el: Element): Colors {
    // resolved through a probe: custom properties built from var()/calc() are not something a canvas can parse
    const probe = document.createElement('span');
    probe.style.display = 'none';
    el.appendChild(probe);
    const v = (n: string, d: string) => { probe.style.color = d; probe.style.color = `var(${n})`; return getComputedStyle(probe).color || d; };
    const out = { ground: v('--surface', '#111'), ink: v('--ink', '#fff'), faint: v('--ink-3', '#949494'), light: v('--light', '#fff') };
    probe.remove();
    return out;
  }
  export { FULL };
</script>

<script lang="ts">
  // One file's spectrogram on a canvas (C7-R9): Go's quantised columns painted with the chosen colour map; zoom with
  // the wheel or +/−, drag or arrows to move, double-click or 0 to reset; the cell under the pointer is read out below.
  // `compact` is the gallery thumbnail: no axes, no input.
  import { onMount } from 'svelte';
  import { zoomAt, pan, readAt, isFull, decodeCols, type Reading } from '../../lib/spectrogram';
  import { t } from '../../lib/i18n';

  let { spec, map, name, cutoffHz = 0, compact = false, height = 300 }:
    { spec: { cols: unknown; maxHz: number; seconds: number }; map: MapName; name: string; cutoffHz?: number; compact?: boolean; height?: number } = $props();

  const cols = $derived(decodeCols(spec?.cols));
  let view = $state<View>(FULL);
  let width = $state(0);
  let canvas = $state<HTMLCanvasElement>();
  let box = $state<HTMLDivElement>();
  let reading = $state<Reading | null>(null);
  const uid = $props.id();

  // a new file starts at the whole picture
  $effect(() => { void spec; view = FULL; reading = null; });

  let frame = 0;
  function redraw() {
    cancelAnimationFrame(frame);
    frame = requestAnimationFrame(() => {
      if (!canvas || !box || !width) return;
      const dpr = Math.min(2, window.devicePixelRatio || 1);
      canvas.width = Math.round(width * dpr); canvas.height = Math.round(height * dpr);
      const ctx = canvas.getContext('2d');
      if (ctx) drawInto(ctx, width, height, dpr, cols, spec?.maxHz ?? 0, spec?.seconds ?? 0, map, view, themeColors(box), { axes: !compact, cutoffHz });
    });
  }
  $effect(() => { void cols; void map; void view; void width; void height; void cutoffHz; redraw(); });
  onMount(() => {
    const ro = new ResizeObserver(() => { width = box?.clientWidth ?? 0; });
    if (box) ro.observe(box);
    // a theme switch changes the ground and the axis ink
    const mo = new MutationObserver(redraw);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'data-palette', 'style'] });
    return () => { ro.disconnect(); mo.disconnect(); cancelAnimationFrame(frame); };
  });

  // plot-area fractions under a pointer event (null outside the picture)
  function at(e: { clientX: number; clientY: number }): [number, number] | null {
    if (!canvas) return null;
    const r = canvas.getBoundingClientRect();
    const px = (e.clientX - r.left - AX.left) / (r.width - AX.left - AX.right);
    const py = (e.clientY - r.top - AX.top) / (r.height - AX.top - AX.bottom);
    return px >= 0 && px <= 1 && py >= 0 && py <= 1 ? [px, py] : null;
  }
  const grid = () => ({ cols, maxHz: spec?.maxHz ?? 0, seconds: spec?.seconds ?? 0 });

  $effect(() => {
    if (compact || !canvas) return;
    const c = canvas;
    const wheel = (e: WheelEvent) => {
      const p = at(e);
      if (!p) return;
      e.preventDefault();
      view = zoomAt(view, p[0], p[1], Math.exp(-e.deltaY * (e.deltaMode === 1 ? 0.05 : 0.0018)), e.shiftKey ? 'x' : 'xy');
    };
    c.addEventListener('wheel', wheel, { passive: false });
    return () => c.removeEventListener('wheel', wheel);
  });

  let drag: { x: number; y: number; id: number } | null = null;
  function down(e: PointerEvent) {
    if (compact || e.button !== 0 || !at(e)) return;
    drag = { x: e.clientX, y: e.clientY, id: e.pointerId };
    canvas?.setPointerCapture(e.pointerId);
  }
  function move(e: PointerEvent) {
    if (compact) return;
    if (drag && canvas) {
      const r = canvas.getBoundingClientRect();
      view = pan(view, (e.clientX - drag.x) / (r.width - AX.left - AX.right), (e.clientY - drag.y) / (r.height - AX.top - AX.bottom));
      drag = { ...drag, x: e.clientX, y: e.clientY };
    }
    const p = at(e);
    reading = p ? readAt(view, p[0], p[1], grid()) : null;
  }
  function up(e: PointerEvent) { if (drag && canvas?.hasPointerCapture(e.pointerId)) canvas.releasePointerCapture(e.pointerId); drag = null; }
  function key(e: KeyboardEvent) {
    const step = 0.15;
    const k = e.key;
    let next: View | null = null;
    if (k === '+' || k === '=') next = zoomAt(view, 0.5, 0.5, 1.5);
    else if (k === '-' || k === '_') next = zoomAt(view, 0.5, 0.5, 1 / 1.5);
    else if (k === '0') next = FULL;
    else if (k === 'ArrowLeft') next = pan(view, step, 0);
    else if (k === 'ArrowRight') next = pan(view, -step, 0);
    else if (k === 'ArrowUp') next = pan(view, 0, step);
    else if (k === 'ArrowDown') next = pan(view, 0, -step);
    if (!next) return;
    e.preventDefault();
    view = next;
    reading = readAt(view, 0.5, 0.5, grid());
  }

  /** PNG of the whole spectrogram (full) or of what is on screen now. */
  export function toPNG(full: boolean): string {
    const W = full ? 1600 : Math.max(width, 600), H = full ? 640 : height;
    const c = document.createElement('canvas');
    c.width = W * 2; c.height = H * 2;
    const ctx = c.getContext('2d');
    if (!ctx || !box) return '';
    drawInto(ctx, W, H, 2, cols, spec?.maxHz ?? 0, spec?.seconds ?? 0, map, full ? FULL : view, themeColors(box), { axes: true, cutoffHz });
    return c.toDataURL('image/png');
  }

  const label = $derived(t('tools.analyzer.spec_label', { name, cut: cutoffHz > 0 ? t('tools.analyzer.spec_cut', { hz: fmtHz(cutoffHz) }) : '' }));
</script>

<div class="spec" class:compact bind:this={box}>
  {#if compact}
    <canvas bind:this={canvas} style:height="{height}px" aria-hidden="true"></canvas>
  {:else}
    <!-- an interactive picture: focusable so the keys work; its words are the label and the help line -->
    <canvas bind:this={canvas} style:height="{height}px" tabindex="0" aria-label={label} aria-describedby="{uid}-h"
      class:grab={!isFull(view)} onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up}
      onpointerleave={() => { if (!drag) reading = null; }} ondblclick={() => (view = FULL)} onkeydown={key}></canvas>
    <div class="under">
      <p class="t-12 num read" aria-hidden="true">
        {#if reading}<b>{fmtHz(reading.hz)}</b><span>{fmtSec(reading.sec)}</span><span>{reading.db.toFixed(0)} dB</span>
        {:else}<span class="idle">{t('tools.analyzer.readout_idle')}</span>{/if}
      </p>
      <p id="{uid}-h" class="t-12 ink-3 help">{t('tools.analyzer.spec_help')}<span class="sr-only"> {t('tools.analyzer.spec_keys')}</span></p>
      {#if !isFull(view)}<button class="btn quiet t-12 reset" onclick={() => (view = FULL)}>{t('tools.analyzer.reset')}</button>{/if}
    </div>
  {/if}
</div>

<style>
  .spec { min-width: 0; display: flex; flex-direction: column; gap: 8px; }
  canvas { display: block; width: 100%; border-radius: 12px; background: var(--surface); cursor: crosshair; touch-action: none; }
  canvas.grab { cursor: grab; }
  canvas:active.grab { cursor: grabbing; }
  canvas:focus-visible { outline: 2px solid var(--light); outline-offset: 2px; }
  .compact canvas { border-radius: 8px; cursor: inherit; }
  .under { display: flex; align-items: center; gap: 16px; min-height: 28px; }
  .read { display: flex; gap: 12px; min-width: 200px; color: var(--ink-2); }
  .read b { color: var(--ink); font-weight: 600; min-width: 64px; }
  .idle { color: var(--ink-3); }
  .help { flex: 1; min-width: 0; text-align: right; }
  .reset { height: 28px; }
  @container (max-width: 760px) { .help { display: none; } }
</style>
