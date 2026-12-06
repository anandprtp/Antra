<script lang="ts">
  // Shell (from Antra-GO's App.svelte, trimmed to the free routes): title strip over a sidebar and the content column.
  // Signed out, the sign-in view takes the whole window.
  import './styles/legacy.css'
  import { onMount, tick } from 'svelte';
  import TitleStrip from './components/shell/TitleStrip.svelte';
  import Sidebar from './components/shell/Sidebar.svelte';
  import Toast from './components/ui/Toast.svelte';
  import OfflineBar from './components/ui/OfflineBar.svelte';
  import PaletteStub from './components/palette/PaletteStub.svelte';
  import DownloadsStub from './views/DownloadsStub.svelte';
  import SignIn from './views/SignIn.svelte';
  import UsageChip from './components/UsageChip.svelte';
  import { views, loadView, viewFor, preloadViews } from './lib/views';
  import { route, go, goBack, goForward, toHash, lastNav } from './lib/route';
  import { saveScroll, scrollFor } from './lib/pagecache';
  import { installTooltips } from './lib/tooltip';
  import { toast } from './lib/toast';
  import { t } from './lib/i18n';
  import { accountStatus, signOut, type Status } from './lib/account';

  let status = $state<Status | null>(null);
  async function refresh() {
    const s = await accountStatus();
    // keep the last good counts through a blip
    if (s.signedIn && !s.usageKnown && status?.usageKnown) {
      s.usageKnown = true; s.tracksToday = status.tracksToday; s.tracksPerDay = status.tracksPerDay;
    }
    status = s;
  }
  async function leave() {
    try { await signOut(); } catch { toast(t('shell.signout_failed'), { tone: 'error', ms: 0 }); } finally { await refresh(); }
  }

  let paletteOpen = $state(false);
  const togglePalette = () => (paletteOpen = !paletteOpen);

  $effect(() => { const k = viewFor($route.name); if (k) void loadView(k); });

  // back/forward lands where you left the page; a new page starts at its top
  let content: HTMLElement | undefined = $state();
  let shownKey = '';
  onMount(() => route.subscribe((r) => {
    const k = toHash(r);
    if (k === shownKey) return;
    if (content && shownKey) saveScroll(shownKey, content.scrollTop);
    shownKey = k;
    void tick().then(() => content?.scrollTo(0, scrollFor(k, lastNav())));
  }));

  onMount(() => {
    void refresh();
    const timer = setInterval(refresh, 60_000);
    const idle = (window as { requestIdleCallback?: (f: () => void) => void }).requestIdleCallback ?? ((f: () => void) => setTimeout(f, 1200));
    idle(() => void preloadViews());
    const untip = installTooltips();
    const key = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); if (status?.signedIn) togglePalette(); }
      else if ((e.ctrlKey || e.metaKey) && e.key === ',') { e.preventDefault(); go('settings'); }
      else if (e.altKey && e.key === 'ArrowLeft') goBack();
      else if (e.altKey && e.key === 'ArrowRight') goForward();
    };
    const mouse = (e: MouseEvent) => { if (e.button === 3) goBack(); else if (e.button === 4) goForward(); };
    window.addEventListener('keydown', key);
    window.addEventListener('mouseup', mouse);
    return () => { clearInterval(timer); untip(); window.removeEventListener('keydown', key); window.removeEventListener('mouseup', mouse); };
  });
</script>

{#if status === null}
  <p class="wait t-14 ink-3" role="status">{t('shell.loading')}</p>
{:else if !status.signedIn}
  <div class="legacy full scroll"><SignIn onsignedin={refresh} /></div>
{:else}
  <div class="app">
    <TitleStrip onpalette={togglePalette}>
      {#snippet chip()}<span class="legacy"><UsageChip status={status!} /></span>{/snippet}
    </TitleStrip>
    <div class="body">
      <Sidebar downloads={0} />
      <div class="col">
        <main class="content scroll" aria-live="polite" bind:this={content}>
          <OfflineBar />
          <div class="page">
            {#if $route.name === 'download'}<DownloadsStub onfinished={refresh} />
            {:else if $route.name === 'settings'}{#if $views.settings}{@const Settings = $views.settings}<Settings area={$route.id} onsignout={leave} />{/if}
            {:else if $route.name === 'start'}{#if $views.start}{@const Start = $views.start}<Start />{/if}
            {/if}
          </div>
        </main>
      </div>
    </div>
  </div>
  {#if paletteOpen}<PaletteStub onclose={() => (paletteOpen = false)} />{/if}
{/if}
<Toast />

<style>
  .app { height: 100%; display: flex; flex-direction: column; background: var(--ground); }
  .body { flex: 1; min-height: 0; display: flex; }
  .col { position: relative; flex: 1; min-width: 0; display: flex; flex-direction: column; padding-right: 8px; }
  .content { flex: 1; min-height: 0; border-radius: 14px; background: var(--ground); container-type: inline-size; }
  .page { padding: 16px var(--gutter) 48px; }
  .full { height: 100%; }
  .wait { text-align: center; padding-top: 30vh; }
</style>
