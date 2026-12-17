<script lang="ts">
  // The command palette (C6-R4), on Antra-GO's omnibox frame: a surface that grows in under the title strip, a field,
  // a listbox, a footer line. A pasted link offers "Preview this link"; anything else is a fuzzy command search over
  // navigation, format, theme, font, motion, sound and every settings row. Esc closes and gives focus back.
  import { onMount, tick } from 'svelte';
  import Icon from '../ui/Icon.svelte';
  import { t } from '../../lib/i18n';
  import { toast } from '../../lib/toast';
  import { go } from '../../lib/route';
  import { CATALOG } from '../../lib/settingsCatalog';
  import { buildCommands, optionsFor, paletteKey, move, runIndex, firstSel, pendingLink, flashSetting, pendingCmd, pendingView, setSound, setSoundVol, getSound, getSoundVol, type Acts } from '../../lib/palette';
  import { setThemePref } from '../../lib/theme';
  import { setMotionPref } from '../../lib/motion';
  import { setFont } from '../../lib/fonts';
  import { setArtworkTheme } from '../../lib/artworkTheme';
  import { preview } from '../../lib/sfx';
  import { FORMATS, getSettings, saveSettings, signOut } from '../../lib/account';
  import { RunAutoSync } from '../../lib/api';
  import { syncAdded } from '../../lib/mylibrary';

  let { onclose, onsignout }: { onclose: () => void; onsignout?: () => void } = $props();

  let field: HTMLInputElement, panel: HTMLDivElement;
  let text = $state(''), sel = $state(-1);
  const back = document.activeElement as HTMLElement | null;

  const acts: Acts = {
    go: (n, id) => go(n, id),
    setTheme: (id) => setThemePref(id),
    setFont: (id) => setFont(id),
    setMotion: (id) => void setMotionPref(id),
    setArtwork: (on) => setArtworkTheme(on),
    setSound: (id) => { const n = setSound(id); if (n !== 'off') preview(n, getSoundVol()); },
    setVolume: (v) => { setSoundVol(v); const n = getSound(); if (n !== 'off') preview(n, v); },
    setFormat: (id) => void getSettings().then((p) => saveSettings({ ...p, format: id })).catch(() => toast(t('palette.format_failed'), { tone: 'error' })),
    signOut: () => (onsignout ? onsignout() : void signOut().finally(() => location.reload())),
    event: (cmd) => { pendingCmd.set(cmd); go('download'); },
    jump: (r) => { flashSetting.set(r.key); go('settings', r.area); },
    view: (c) => { pendingView.set(c); go(c === 'clear-history' ? 'history' : 'mylibrary'); },
    syncNow: () => void RunAutoSync().then((r) => {
      if (r?.Skipped) { toast(t('palette.sync_skipped')); return; }
      const n = syncAdded({ ...r, Scheduled: true }, ''); // the same count the scheduled toast uses
      toast(n ? t('shell.autosync_added', { count: n }) : t('palette.sync_none'), n ? { action: { label: t('shell.autosync_view'), run: () => go('download') } } : undefined);
    }, () => toast(t('palette.sync_failed'), { tone: 'error' })),
  };
  const cmds = buildCommands(acts, t, CATALOG, FORMATS);
  const opts = $derived(optionsFor(cmds, text, (link) => { pendingLink.set(link); go('download'); }, t));
  $effect(() => { sel = firstSel(text, opts.length); }); // reruns on text/opts only, so arrows keep their place

  function done() { onclose(); back?.focus?.(); }

  function key(e: KeyboardEvent) {
    if (e.key === 'Tab') { e.preventDefault(); field.focus(); return; } // the field owns the keys
    const k = paletteKey(e);
    if (!k) return;
    e.preventDefault(); e.stopPropagation();
    if (k === 'close') { done(); return; }
    if (k === 'run') { const o = opts[runIndex(sel, opts)]; if (o) { o.run(); done(); } return; }
    sel = move(sel, k, opts.length);
    void tick().then(() => panel.querySelector(`#pal-opt-${sel}`)?.scrollIntoView({ block: 'nearest' }));
  }

  onMount(() => {
    field.focus();
    const out = (e: PointerEvent) => { if (!panel.contains(e.target as Node)) done(); };
    addEventListener('pointerdown', out, true);
    return () => removeEventListener('pointerdown', out, true);
  });
</script>

<div class="pal" bind:this={panel} role="dialog" aria-modal="true" aria-label={t('palette.placeholder')} tabindex="-1" onkeydown={key}>
  <div class="in">
    <Icon name={opts[0]?.key === 'link' ? 'link' : 'search'} size={18} />
    <input bind:this={field} bind:value={text} class="t-16" type="text" spellcheck="false" autocomplete="off" maxlength="2048"
      placeholder={t('palette.placeholder')} role="combobox" aria-expanded={opts.length > 0} aria-controls="pal-list" aria-autocomplete="list"
      aria-activedescendant={sel >= 0 && opts[sel] ? `pal-opt-${sel}` : undefined} aria-label={t('palette.placeholder')} />
    <button class="esc t-12" onclick={done} aria-label={t('palette.close')}>Esc</button>
  </div>
  <div class="body scroll">
    {#if !text.trim()}<p class="say t-14 ink-2">{t('palette.teach')}</p>{/if}
    {#if opts.length}
      <div id="pal-list" role="listbox" aria-label={t('palette.placeholder')}>
        {#each opts as o, i (o.key)}
          <!-- svelte-ignore a11y_click_events_have_key_events (the field owns the keys: up, down, Enter) -->
          <div id="pal-opt-{i}" class="opt" class:on={i === sel} role="option" aria-selected={i === sel} tabindex="-1"
            onpointermove={() => (sel = i)} onclick={() => { o.run(); done(); }}>
            <span class="glyph" aria-hidden="true"><Icon name={o.icon ?? 'search'} size={16} /></span>
            <span class="tt"><span class="ti t-14">{o.title}</span>{#if o.sub || (o.group && !o.title.startsWith(o.group))}<span class="su t-12">{[o.title.startsWith(o.group) ? '' : o.group, o.sub].filter(Boolean).join(' · ')}</span>{/if}</span>
          </div>
        {/each}
      </div>
    {:else}<p class="say t-14 ink-2" role="status">{t('palette.none')}</p>{/if}
  </div>
  <p class="foot t-12">{t('palette.foot')}</p>
</div>

<style>
  /* It floats over the page: the one surface (with menus) that casts a shadow. It grows in, never flies. */
  .pal {
    position: fixed; z-index: 70; left: 50%; top: 12vh; width: min(560px, calc(100vw - 32px)); margin-left: calc(min(560px, 100vw - 32px) / -2);
    display: flex; flex-direction: column; max-height: min(520px, calc(100vh - 80px));
    border-radius: 16px; background: var(--surface); box-shadow: 0 24px 64px rgb(0 0 0 / .6);
    transform-origin: 50% 20px; animation: grow var(--t-2, 200ms) var(--ease-out, ease) both;
  }
  :global(:root[data-theme='light']) .pal { background: var(--ground); box-shadow: 0 24px 64px rgb(0 0 0 / .18); }
  @keyframes grow { from { opacity: 0; transform: scale(.96, .9); } }
  :global(:root[data-motion='still']) .pal { animation-name: fade; }
  @keyframes fade { from { opacity: 0; } }
  .in { display: flex; align-items: center; gap: 12px; height: 52px; padding: 0 10px 0 18px; color: var(--ink-3); flex: none; }
  input { flex: 1; min-width: 0; height: 100%; background: transparent; border: 0; color: var(--ink); }
  input::placeholder { color: var(--ink-3); }
  input:focus-visible { outline: none; box-shadow: none; }
  .esc { padding: 3px 8px; border-radius: 6px; background: var(--raised); color: var(--ink-2); }
  .esc:hover { color: var(--ink); }
  .body { flex: 1; min-height: 0; padding: 0 8px 4px; }
  .say { padding: 10px 12px 14px; }
  .opt { display: flex; align-items: center; gap: 12px; height: 48px; padding: 0 12px 0 8px; border-radius: 10px; cursor: pointer; }
  .opt.on { background: var(--hover); }
  :global(:root:not([data-theme='light'])) .opt.on { background: var(--raised); }
  .glyph { width: 32px; height: 32px; display: grid; place-items: center; color: var(--ink-3); flex: none; }
  .tt { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .ti { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .su { color: var(--ink-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .foot { flex: none; padding: 10px 18px 12px; color: var(--ink-3); }
</style>
