<script lang="ts">
  // The 40px title strip (from Antra-GO's): drag region, history, the command palette trigger, a status slot, the
  // window buttons (only when the window is frameless). Signed out there is no palette trigger. In the app the Antra mark
  // folds and unfolds the sidebar (lib/rail) and sits on the rail's icon axis; the community links sit top right, then
  // (signed in, in the app: `user` is set) the notification bell and the account name, which opens Settings.
  import type { Snippet } from 'svelte';
  import Icon from '../ui/Icon.svelte';
  import Mark from './Mark.svelte';
  import { goBack, goForward, canBack, canForward, route } from '../../lib/route';
  import { minimise, toggleMaximise, isMaximised, quit, platform, FRAMELESS } from '../../lib/api/window';
  import { t } from '../../lib/i18n';
  import { rail, toggleRail } from '../../lib/rail';
  import { COMMUNITY } from '../../lib/links';
  import { OpenExternal } from '../../lib/api';
  import { onMount } from 'svelte';
  import Bell from './Bell.svelte';
  import { go } from '../../lib/route';

  let { onpalette, status, fold = false, user }: { onpalette?: () => void; status?: Snippet; fold?: boolean; user?: string } = $props();
  const foldLabel = $derived($rail ? t('shell.nav.unfold') : t('shell.nav.fold'));
  let os = $state('windows');
  let maxed = $state(false);
  const syncMax = () => void isMaximised().then((m) => (maxed = !!m));
  onMount(() => { void platform().then((p) => (os = p)); if (FRAMELESS) syncMax(); });
  const mac = $derived(os === 'darwin');
  const hint = $derived(mac ? '⌘K' : 'Ctrl K');
  let back = $state(false), ahead = $state(false);
  onMount(() => route.subscribe(() => { back = canBack(); ahead = canForward(); }));
</script>

<svelte:window onresize={() => FRAMELESS && syncMax()} />

<header class="strip" class:mac={mac && FRAMELESS} style="--wails-draggable: drag">
  {#if fold}
    <button class="brand fold" style="--wails-draggable: no-drag" onclick={toggleRail} aria-expanded={!$rail} aria-label={foldLabel} title={foldLabel}>
      <Mark />
      <span class="name t-14">{t('shell.name')}</span>
      <span class="fold-ic"><Icon name="panel-left-close" size={16} /></span>
    </button>
  {:else}
    <div class="brand">
      <Mark />
      <span class="name t-14">{t('shell.name')}</span>
    </div>
  {/if}
  <nav class="hist" style="--wails-draggable: no-drag" aria-label={t('shell.history')}>
    <button class="icon-btn sm" aria-label={t('shell.back')} disabled={!back} onclick={goBack}><Icon name="chevron-left" size={18} /></button>
    <button class="icon-btn sm" aria-label={t('shell.forward')} disabled={!ahead} onclick={goForward}><Icon name="chevron-right" size={18} /></button>
  </nav>
  {#if onpalette}<button class="omni t-14" style="--wails-draggable: no-drag" onclick={onpalette} aria-keyshortcuts={mac ? 'Meta+K' : 'Control+K'}>
    <Icon name="search" size={16} />
    <span class="ph">{t('shell.palette')}</span>
    <kbd class="t-12">{hint}</kbd>
  </button>{/if}
  <span class="grow"></span>
  <nav class="links" style="--wails-draggable: no-drag" aria-label={t('shell.links.label')}>
    {#each COMMUNITY as l}
      <button class="icon-btn sm" aria-label={t('shell.links.' + l.id)} title={t('shell.links.' + l.id)} onclick={() => void OpenExternal(l.url).catch(() => {})}><Icon name={l.icon} size={16} /></button>
    {/each}
  </nav>
  {#if user !== undefined}
    <div class="me" style="--wails-draggable: no-drag">
      <Bell />
      {#if user}<button class="who t-14" type="button" title={t('shell.account', { name: user })} aria-label={t('shell.account', { name: user })} onclick={() => go('settings')}>
        <Icon name="user" size={16} /><span class="nm">{user}</span>
      </button>{/if}
    </div>
  {/if}
  {#if status}<div class="slot" style="--wails-draggable: no-drag">{@render status()}</div>{/if}
  {#if FRAMELESS && !mac}
    <div class="win" style="--wails-draggable: no-drag">
      <button aria-label={t('shell.win.minimise')} onclick={minimise}><svg width="10" height="10" viewBox="0 0 10 10"><path d="M0 5h10" stroke="currentColor" /></svg></button>
      <button aria-label={maxed ? t('shell.win.restore') : t('shell.win.maximise')} onclick={() => { toggleMaximise(); setTimeout(syncMax, 120); }}>
        {#if maxed}<svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor"><rect x=".5" y="2.5" width="7" height="7" /><path d="M2.5 2.5V.5h7v7h-2" /></svg>
        {:else}<svg width="10" height="10" viewBox="0 0 10 10"><rect x=".5" y=".5" width="9" height="9" fill="none" stroke="currentColor" /></svg>{/if}
      </button>
      <button class="close" aria-label={t('shell.win.close')} onclick={quit}><svg width="10" height="10" viewBox="0 0 10 10"><path d="M0 0l10 10M10 0 0 10" stroke="currentColor" /></svg></button>
    </div>
  {:else}<span class="pad"></span>{/if}
</header>

<style>
  .strip { height: var(--title-h); flex: none; display: flex; align-items: center; gap: 8px; padding-left: 16px; background: var(--ground); }
  .strip.mac { padding-left: 84px; }
  .brand { display: flex; align-items: center; gap: 10px; width: calc(var(--side-w) - 16px - 8px); flex: none; }
  .mac .brand { width: calc(var(--side-w) - 84px - 8px); }
  .name { font-weight: 600; letter-spacing: -0.01em; }
  /* the mark on the icon column: open, the sidebar's icons start at 12 + 8px (Sidebar .side/.row padding) and the 20px
     mark at 12 + 7px, so both centre at 29px; folded, both centre on the 64px rail (10px pad + 44px button) */
  .strip:not(.mac):has(.fold) { padding-left: 12px; }
  .brand.fold { width: calc(var(--side-w) - 12px - 8px); height: 32px; padding: 0 6px 0 7px; border-radius: 8px; text-align: left; }
  .brand.fold:hover { background: var(--hover); }
  .fold-ic { margin-left: auto; display: grid; color: var(--ink-3); }
  .brand.fold:hover .fold-ic { color: var(--ink); }
  .links { display: flex; gap: 2px; }
  .links :global(.icon) { color: var(--ink-3); }
  .links button:hover :global(.icon) { color: var(--ink); }
  .hist { display: flex; gap: 2px; }
  .icon-btn.sm { width: 28px; height: 28px; }
  .icon-btn:disabled { opacity: .35; cursor: default; }
  .omni {
    display: flex; align-items: center; gap: 10px; width: min(480px, 42vw); height: 30px; padding: 0 8px 0 12px; margin-left: 8px;
    border-radius: var(--r-pill); background: var(--surface); color: var(--ink-3); transition: background-color var(--t-1, 120ms);
  }
  .omni:hover { background: var(--hover); color: var(--ink-2); }
  .ph { flex: 1; text-align: left; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  kbd { font-family: inherit; padding: 1px 6px; border-radius: 6px; background: var(--raised); color: var(--ink-2); }
  .grow { flex: 1; }
  .slot { display: flex; align-items: center; }
  .me { display: flex; align-items: center; gap: 4px; padding-left: 6px; margin-left: 2px; border-left: 1px solid var(--rule); }
  .who { display: flex; align-items: center; gap: 6px; height: 28px; max-width: 180px; padding: 0 10px 0 8px; border-radius: var(--r-pill); color: var(--ink-2); }
  .who:hover { background: var(--hover); color: var(--ink); }
  .who :global(.icon) { color: var(--ink-3); flex: none; }
  .nm { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .pad { width: 8px; flex: none; }
  .win { display: flex; height: 100%; }
  .win button { width: 46px; height: 100%; display: grid; place-items: center; color: var(--ink-2); }
  .win button:hover { background: var(--hover); color: var(--ink); }
  .win .close:hover { background: #c42b1c; color: #fff; }
  :global(:root[data-rail]) :is(.name, .fold-ic) { display: none; } /* folded sidebar (lib/rail): the mark alone above the icons */
  :global(:root[data-rail]) .strip:not(.mac):has(.fold) { padding-left: 10px; }
  :global(:root[data-rail]) .strip:not(.mac) .brand.fold { width: 44px; margin-right: 2px; padding: 0; justify-content: center; }
  .mac .brand.fold { width: calc(var(--side-w) - 84px - 8px); }
  :global(:root[data-rail]) .mac .brand.fold { width: auto; }
</style>
