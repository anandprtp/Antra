<script lang="ts">
  // One cover everywhere: static | tilt (a pointer tilt with a soft-light sheen). Still covers never move.
  // The placeholder is the cover's own dominant colour (passed in, or the room's dim light), never a grey box.
  import { peekLight } from '../../lib/light';
  import { untrack } from 'svelte';

  let {
    src = '', alt = '', size = 0, radius = 'var(--r-cover-s)', form = 'static', vt = '', placeholder = '', eager = false, class: cls = '',
  }: {
    src?: string; alt?: string; size?: number; radius?: string; form?: 'static' | 'tilt';
    vt?: string; placeholder?: string; eager?: boolean; class?: string;
  } = $props();

  let el: HTMLDivElement;
  let loaded = $state(false);
  let raf = 0;
  // Images never pop (HANDOFF_ux §4.1.4): a new src is fetched and decoded off screen while the old picture stays; only
  // then is it swapped in. With nothing shown yet, the placeholder colour waits and the picture fades in once decoded.
  let shown = $state(untrack(() => src));
  $effect(() => {
    const s = src;
    if (s === untrack(() => shown)) return;
    if (!s || !untrack(() => loaded)) { shown = s; loaded = false; instant = false; return; }
    const im = new Image();
    im.crossOrigin = 'anonymous';
    im.src = s;
    im.decode().then(() => { if (src === s) shown = s; }, () => { if (src === s) { shown = s; loaded = false; } });
  });
  const reveal = (img: HTMLImageElement) => { const s = img.src; void img.decode().catch(() => {}).then(() => { if (img.src === s && img.naturalWidth) loaded = true; }); };
  // a cached image can finish before the load listener exists: check once it is in the DOM; one already complete is
  // shown at once, without the fade (instant from cache)
  let instant = $state(false);
  const seen = (img: HTMLImageElement) => { if (img.complete && img.naturalWidth) { instant = true; loaded = true; } };

  const canTilt = () => form !== 'static' && matchMedia('(hover: hover) and (pointer: fine)').matches &&
    !matchMedia('(prefers-reduced-motion: reduce)').matches && document.documentElement.dataset.motion !== 'still';

  function move(e: PointerEvent) {
    if (!canTilt()) return;
    const x = e.clientX, y = e.clientY;
    cancelAnimationFrame(raf);
    raf = requestAnimationFrame(() => {
      if (!el) return; // a click on the cover can unmount it before this frame (no View Transition: the swap is instant)
      const r = el.getBoundingClientRect();
      const px = (x - r.left) / r.width, py = (y - r.top) / r.height;
      el.style.transform = `perspective(900px) rotateX(${((0.5 - py) * 9).toFixed(2)}deg) rotateY(${((px - 0.5) * 11).toFixed(2)}deg) scale(1.02)`;
      el.style.setProperty('--gx', `${(px * 100).toFixed(1)}%`);
      el.style.setProperty('--gy', `${(py * 100).toFixed(1)}%`);
      el.classList.add('tilting');
    });
  }
  $effect(() => () => cancelAnimationFrame(raf));
  function leave() { cancelAnimationFrame(raf); el.style.transform = ''; el.classList.remove('tilting'); }
</script>

<div
  bind:this={el}
  class="cover {cls}"
  class:loaded
  class:instant
  style:--r={radius}
  style:--ph={placeholder || peekLight(src)?.dominant || 'var(--light-dim)'}
  style:width={size ? `${size}px` : undefined}
  style:height={size ? `${size}px` : undefined}
  style:view-transition-name={vt || undefined}
  onpointermove={form === 'static' ? undefined : move}
  onpointerleave={form === 'static' ? undefined : leave}
  role="presentation"
>
  {#if shown}
    <img src={shown} {alt} crossorigin="anonymous" loading={eager ? 'eager' : 'lazy'} decoding="async" draggable="false" use:seen onload={(e) => reveal(e.currentTarget as HTMLImageElement)} onerror={() => (loaded = false)} />
  {/if}
  {#if form !== 'static'}<span class="sheen" aria-hidden="true"></span>{/if}
</div>

<style>
  .cover {
    position: relative; flex: none; aspect-ratio: 1; border-radius: var(--r); overflow: hidden;
    background: var(--ph); /* no preserve-3d: WebKit then stops clipping the rounded corners while tilted (grey corner, macOS beta 2026-12-03) */
    transition: transform var(--t-3, 320ms) var(--ease-out, ease);
  }
  .cover:global(.tilting) { transition: transform 80ms linear; }
  img { width: 100%; height: 100%; object-fit: cover; opacity: 0; transition: opacity var(--t-3, 320ms) var(--ease-out, ease); }
  .loaded img { opacity: 1; }
  .instant img { transition: none; }
  /* The sheen is light falling on this cover from the pointer: a picture effect, not decoration. */
  .sheen {
    position: absolute; inset: 0; pointer-events: none; opacity: 0; mix-blend-mode: soft-light;
    background: radial-gradient(circle at var(--gx, 50%) var(--gy, 50%), rgb(255 255 255 / .55), transparent 55%); /* taste-skill-ignore: light from the pointer falling on the cover (soft-light), shown only while tilting */
    transition: opacity var(--t-2, 200ms);
  }
  .cover:global(.tilting) .sheen { opacity: 1; }
</style>
