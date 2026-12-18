<script lang="ts">
  // Sidebar (from Antra-GO's): plain labels, active = full ink (no pill, no bar), Settings pinned at the bottom.
  // Folds to a 64px icon rail by choice (its fold button above Settings or the Antra mark, lib/rail). Under the nav, as in
  // Dossier's panel: Settings, the light/dark switch, then the community links (labelled; in the rail they are the
  // title strip's icons instead).
  import Icon from '../ui/Icon.svelte';
  import type { IconName } from '../../lib/icons';
  import { route, go, type RName } from '../../lib/route';
  import { theme, toggleScheme } from '../../lib/theme';
  import { rail, toggleRail } from '../../lib/rail';
  import { COMMUNITY } from '../../lib/links';
  import { OpenExternal } from '../../lib/api';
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
  <!-- its own fold button above Settings (owner 2026-12-19); the Antra mark in the title strip does the same -->
  <button class="row" onclick={toggleRail} aria-expanded={!$rail} title={$rail ? t('shell.nav.unfold') : t('shell.nav.fold')}>
    <Icon name={$rail ? 'panel-left-open' : 'panel-left-close'} size={18} />
    <span class="label">{$rail ? t('shell.nav.unfold') : t('shell.nav.fold')}</span>
  </button>
  <div class="rule"></div>
  <button class="row foot" class:on={active('settings')} aria-current={active('settings') ? 'page' : undefined} onclick={() => go('settings')} title={t('shell.nav.settings')}>
    <Icon name="sliders" size={18} />
    <span class="label">{t('shell.nav.settings')}</span>
  </button>
  <div class="rule"></div>
  <button class="row" onclick={toggleScheme} title={$theme === 'dark' ? t('shell.scheme.to_light') : t('shell.scheme.to_dark')}>
    <Icon name={$theme === 'dark' ? 'sun' : 'moon'} size={18} />
    <span class="label">{$theme === 'dark' ? t('shell.scheme.to_light') : t('shell.scheme.to_dark')}</span>
  </button>
  <ul class="ext" aria-label={t('shell.links.label')}>
    {#each COMMUNITY as l}
      <li>
        <button class="row" onclick={() => void OpenExternal(l.url).catch(() => {})}>
          <Icon name={l.icon} size={18} />
          <span class="label">{t('shell.links.' + l.id)}</span>
          <Icon name="arrow-up-right" size={14} />
        </button>
      </li>
    {/each}
  </ul>
</nav>

<style>
  .side { width: var(--side-w); flex: none; display: flex; flex-direction: column; padding: 8px 12px 12px; min-height: 0; }
  ul { list-style: none; margin: 0; padding: 0; }
  .main { flex: 0 1 auto; min-height: 0; overflow-y: auto; scrollbar-width: none; }
  .rule { height: 1px; flex: none; margin: 6px 8px; background: var(--rule); }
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

  /* the icon rail: only by choice (lib/rail, data-rail on the root); width never forces it, or the fold buttons do nothing */
  :global(:root[data-rail]) .side { width: 64px; padding: 8px 10px; align-items: center; }
  :global(:root[data-rail]) .row { width: 44px; justify-content: center; padding: 0; position: relative; }
  :global(:root[data-rail]) :is(.label, .count, .ext) { display: none; }
  :global(:root[data-rail]) .rule { width: 28px; margin: 6px auto; }
</style>
