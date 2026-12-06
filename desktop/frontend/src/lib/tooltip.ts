// Tooltips (HANDOFF_ux §4.2): the app's own for every [title] (the native one is slow and unstyled). The first waits
// 400 ms; once one has shown, neighbours within 1 s show at once (the tooltip group). Pointer and keyboard focus.
export const FIRST = 400, GRACE = 1000;

/** How long the next tooltip waits: 0 while one is open or one closed less than GRACE ago. */
export const tipDelay = (open: boolean, closedAt: number | null, now: number): number =>
  open || (closedAt !== null && now - closedAt < GRACE) ? 0 : FIRST;

/** Moves an element's title into data-tip (so the native tooltip never shows) and returns the text. */
function take(el: Element): string {
  const t = el.getAttribute('title');
  if (t) {
    el.setAttribute('data-tip', t);
    el.removeAttribute('title');
    if (!el.hasAttribute('aria-label') && !el.textContent?.trim()) el.setAttribute('aria-label', t); // keep its name
  }
  return el.getAttribute('data-tip') || '';
}

export function installTooltips(doc: Document = document, now: () => number = () => performance.now()): () => void {
  const tip = doc.createElement('div');
  tip.className = 'tooltip t-12';
  tip.setAttribute('role', 'tooltip');
  tip.id = 'app-tooltip';
  doc.body.appendChild(tip);
  let target: Element | null = null, timer: ReturnType<typeof setTimeout> | undefined, open = false, closedAt: number | null = null;

  function show(el: Element) {
    const text = take(el);
    if (!text) return;
    tip.textContent = text;
    const r = el.getBoundingClientRect(), w = tip.offsetWidth, h = tip.offsetHeight, vw = doc.documentElement.clientWidth;
    const above = r.top - h - 8 >= 4;
    tip.style.left = `${Math.max(4, Math.min(vw - w - 4, r.left + r.width / 2 - w / 2))}px`;
    tip.style.top = `${above ? r.top - h - 8 : r.bottom + 8}px`;
    tip.dataset.side = above ? 'top' : 'bottom';
    tip.classList.toggle('instant', open || tipDelay(false, closedAt, now()) === 0);
    tip.classList.add('on');
    el.setAttribute('aria-describedby', tip.id);
    open = true;
  }
  function hide() {
    clearTimeout(timer);
    target?.removeAttribute('aria-describedby');
    target = null;
    if (open) { open = false; closedAt = now(); tip.classList.remove('on'); }
  }
  function enter(el: Element | null) {
    const t = el?.closest('[title],[data-tip]') ?? null;
    if (t === target) return;
    hide();
    if (!t) return;
    target = t;
    take(t);
    const d = tipDelay(false, closedAt, now());
    timer = setTimeout(() => { if (target === t && t.isConnected) show(t); }, d);
  }
  const over = (e: Event) => enter(e.target as Element);
  const focus = (e: FocusEvent) => { const el = e.target as Element; if (el.matches?.(':focus-visible')) enter(el); };
  const out = (e: PointerEvent) => { if (!(e.relatedTarget as Element | null)?.closest?.('[title],[data-tip]')) hide(); };
  const opts = { capture: true, passive: true };
  doc.addEventListener('pointerover', over, opts);
  doc.addEventListener('pointerout', out as EventListener, opts);
  doc.addEventListener('focusin', focus as EventListener, opts);
  doc.addEventListener('focusout', hide, opts);
  doc.addEventListener('pointerdown', hide, opts);
  doc.addEventListener('scroll', hide, opts);
  doc.addEventListener('keydown', hide, opts);
  return () => {
    hide(); tip.remove();
    for (const [t, f] of [['pointerover', over], ['pointerout', out], ['focusin', focus], ['focusout', hide], ['pointerdown', hide], ['scroll', hide], ['keydown', hide]] as const)
      doc.removeEventListener(t, f as EventListener, opts);
  };
}
