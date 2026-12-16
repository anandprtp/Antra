<script lang="ts">
  // Sidebar (from Antra-GO's): plain labels, active = full ink (no pill, no bar), Settings pinned at the bottom.
  // Folds to a 64px icon rail by choice (lib/rail) or below 1100px.
  import Icon from '../ui/Icon.svelte';
  import type { IconName } from '../../lib/icons';
  import { route, go, type RName } from '../../lib/route';
  import { rail, toggleRail } from '../../lib/rail';
  import { t } from '../../lib/i18n';

  let { downloads = 0 }: { downloads?: number } = $props();

  const MAIN: [RName, string, IconName][] = [
    ['download', 'shell.nav.download', 'download'], ['search', 'shell.nav.search', 'search'], ['discover', 'shell.nav.discover', 'sparkles'],
    ['mylibrary', 'shell.nav.mylibrary', 'library'], ['local', 'shell.nav.local', 'disc'], ['history', 'shell.nav.history', 'history'], ['tools', 'shell.nav.tools', 'waveform'],
  ];
  const active = (n: RName) => $route.name === n;
</script>

<nav class="side" aria-label={t('shell.nav.main')}>
  <ul class="main">
    {#each MAIN as [n, label, icon]}
      <li>
        <button class="row" class:on={active(n)} aria-current={active(n) ? 'page' : undefined} onclick={() => go(n)} title={t(label)}>
          <Icon name={icon} size={18} />
          <span class="label">{t(label)}</span>
          {#if n === 'download' && downloads > 0}<span class="count num t-12" aria-label={t('shell.running', { count: downloads })}>{downloads}</span>{/if}
        </button>
      </li>
    {/each}
  </ul>
  <span class="grow"></span>
  <button class="row fold" onclick={toggleRail} aria-label={$rail ? t('shell.nav.unfold') : t('shell.nav.fold')} title={$rail ? t('shell.nav.unfold') : t('shell.nav.fold')}>
    <Icon name={$rail ? 'panel-left-open' : 'panel-left-close'} size={18} />
    <span class="label">{t('shell.nav.fold')}</span>
  </button>
  <button class="row foot" class:on={active('settings')} aria-current={active('settings') ? 'page' : undefined} onclick={() => go('settings')} title={t('shell.nav.settings')}>
    <Icon name="sliders" size={18} />
    <span class="label">{t('shell.nav.settings')}</span>
  </button>
</nav>

<style>
  .side { width: var(--side-w); flex: none; display: flex; flex-direction: column; padding: 8px 12px 12px; min-height: 0; }
  ul { list-style: none; margin: 0; padding: 0; }
  .grow { flex: 1; }
  .row {
    width: 100%; display: flex; align-items: center; gap: 12px; height: 36px; padding: 0 8px; border-radius: 8px;
    color: var(--nav); font-size: var(--fs-14); font-weight: 500; text-align: left; transition: color var(--t-1, 120ms);
  }
  .row :global(.icon) { color: var(--ink-3); transition: color var(--t-1, 120ms); }
  .row:hover { color: var(--ink); }
  .row:hover :global(.icon) { color: var(--ink-2); }
  .row.on { color: var(--ink); }
  .row.on :global(.icon) { color: var(--ink); }
  .label { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; transition: translate var(--t-2, 200ms) var(--ease-out, ease); }
  @media (hover: hover) and (pointer: fine) { .row:hover .label { translate: 2px 0; } }
  :global(:root[data-motion='still']) .label { translate: none !important; }
  .count { color: var(--light); }

  /* the icon rail: by choice (lib/rail, data-rail on the root) or forced below 1100px, where the fold button has nothing to do */
  :global(:root[data-rail]) .side { width: 64px; padding: 8px 10px; align-items: center; }
  :global(:root[data-rail]) .row { width: 44px; justify-content: center; padding: 0; position: relative; }
  :global(:root[data-rail]) :is(.label, .count) { display: none; }
  @media (max-width: 1100px) {
    .side { width: 64px; padding: 8px 10px; align-items: center; }
    .row { width: 44px; justify-content: center; padding: 0; position: relative; }
    .label, .count { display: none; }
    .fold { display: none; }
  }
</style>
