<script lang="ts">
  // Shell (from Antra-GO's App.svelte, trimmed to the free routes): title strip over a sidebar and the content column.
  // Signed out, or on the first run, Get started (sign in, music folder) takes the window under the title strip.
  import { onMount, tick } from 'svelte';
  import { get } from 'svelte/store';
  import TitleStrip from './components/shell/TitleStrip.svelte';
  import Sidebar from './components/shell/Sidebar.svelte';
  import Toast from './components/ui/Toast.svelte';
  import OfflineBar from './components/ui/OfflineBar.svelte';
  import UpdateBar from './components/ui/UpdateBar.svelte';
  import { startUpdatePoll, update } from './lib/update';
  import { notify, fromJob, fromUpdate } from './lib/notify';
  import Palette from './components/palette/Palette.svelte';
  import { paletteShown } from './lib/palette';
  import Downloads from './views/Downloads/Downloads.svelte';
  import Search from './views/Search/Search.svelte';
  import Artist from './views/Artist/Artist.svelte';
  import Discover from './views/Discover/Discover.svelte';
  import MyLibrary from './views/MyLibrary/MyLibrary.svelte';
  import Local from './views/Local/Local.svelte';
  import History from './views/History/History.svelte';
  import Tools from './views/Tools/Tools.svelte';
  import ImportPrompt from './components/import/ImportPrompt.svelte';
  import { AutoSyncScheduled, OnFileDrop } from './lib/api';
  import { syncAdded, SYNC_POLL_MS } from './lib/mylibrary';
  import { downloads } from './views/Downloads/store';
  import { finished, sponsorWorthy } from './lib/downloads';
  import { views, loadView, viewFor, preloadViews } from './lib/views';
  import { route, go, goBack, goForward, toHash, lastNav } from './lib/route';
  import { saveScroll, scrollFor } from './lib/pagecache';
  import { installTooltips } from './lib/tooltip';
  import { toast } from './lib/toast';
  import { t } from './lib/i18n';
  import { accountStatus, signOut, getLibrary, type Status } from './lib/account';
  import { needsFirstRun } from './components/firstrun/firstrun';
  import { jobFinished } from './lib/sponsor';
  import { startArtworkTheme, stop as stopArtworkTheme } from './lib/artworkTheme';

  let acct = $state<Status | null>(null);
  let firstRun = $state(false);
  async function refresh() {
    const s = await accountStatus();
    // keep the last good counts through a blip
    if (s.signedIn && !s.usageKnown && acct?.usageKnown) {
      s.usageKnown = true; s.tracksToday = acct.tracksToday; s.tracksPerDay = acct.tracksPerDay;
    }
    firstRun = needsFirstRun(s.signedIn, s.signedIn ? await getLibrary().catch(() => '') : '');
    acct = s;
  }
  async function leave() {
    try { await signOut(); } catch { toast(t('shell.signout_failed'), { tone: 'error', ms: 0 }); } finally { await refresh(); }
  }
  const inApp = $derived(!!acct?.signedIn && !firstRun);

  let paletteOpen = $state(false);
  const togglePalette = () => (paletteOpen = !paletteOpen);
  $effect(() => { paletteShown.set(paletteOpen && inApp); });

  // the one queue poll for the whole app (Downloads, Settings, the sidebar count and the cover light read it)
  const { queue } = downloads;
  const waiting = $derived($queue.jobs.filter((j) => !finished(j)).length);

  $effect(() => { const k = viewFor(inApp ? $route.name : 'start'); if (k) void loadView(k); });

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
    const stopUpdates = startUpdatePoll();
    const offBell = update.subscribe((i) => notify(fromUpdate(i))); // a new Antra release rings the bell, once per version
    downloads.start();
    const offEnd = downloads.onEnd((jobs) => {
      const busy = get(queue).jobs.some((j) => !finished(j));
      for (const j of jobs) if (sponsorWorthy(j)) jobFinished(busy); // C6-R8: a job that saved something counts; never shown during work
      for (const j of jobs) notify(fromJob(j)); // the bell keeps finished downloads
      void refresh(); // the day's usage moved
    });
    // C6-R5: the light follows the running job's cover, else the newest finished one
    startArtworkTheme(() => {
      const jobs = get(queue).jobs;
      const art = (jobs.find((j) => j.state === 'running') ?? [...jobs].reverse().find(finished))?.art ?? '';
      return art.startsWith('https://') ? art : undefined; // same rule as Group.svelte (M9)
    });
    const timer = setInterval(() => { if (!document.hidden) void refresh(); }, 60_000); // the /me call obeys the visibility rule (M11)
    // a scheduled auto-sync that queued something says so (C7-R7); the first answer is only the baseline
    let seenAt: string | null = null;
    const askSync = async () => {
      if (document.visibilityState !== 'visible' || !inApp) return;
      try {
        const r = await AutoSyncScheduled(); // the last scheduled run only: a Sync now in between cannot hide it
        const n = syncAdded(r, seenAt);
        seenAt = r?.At ?? '';
        if (n) toast(t('shell.autosync_added', { count: n }), { action: { label: t('shell.autosync_view'), run: () => go('download') } });
        if (n) notify({ id: 'sync:' + (r?.At ?? Date.now()), key: 'shell.bell.sync', vars: { count: n }, at: Date.now(), go: 'download' });
      } catch { /* the next tick asks again */ }
    };
    void askSync();
    const syncTimer = setInterval(askSync, SYNC_POLL_MS);
    // Wails delivers a file drop to Go only after the page registers for it (T11-A); the analyzer reads the files from Go by id
    OnFileDrop(() => {}, false);
    const idle = (window as { requestIdleCallback?: (f: () => void) => void }).requestIdleCallback ?? ((f: () => void) => setTimeout(f, 1200));
    idle(() => void preloadViews());
    const untip = installTooltips();
    const key = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); if (inApp) togglePalette(); }
      else if ((e.ctrlKey || e.metaKey) && e.key === ',') { e.preventDefault(); if (inApp) go('settings'); }
      else if (e.altKey && e.key === 'ArrowLeft') goBack();
      else if (e.altKey && e.key === 'ArrowRight') goForward();
    };
    const mouse = (e: MouseEvent) => { if (e.button === 3) goBack(); else if (e.button === 4) goForward(); };
    window.addEventListener('keydown', key);
    window.addEventListener('mouseup', mouse);
    return () => { stopUpdates(); offBell(); offEnd(); stopArtworkTheme(); clearInterval(timer); clearInterval(syncTimer); untip(); window.removeEventListener('keydown', key); window.removeEventListener('mouseup', mouse); };
  });
</script>

{#if acct === null}
  <p class="wait t-14 ink-3" role="status">{t('shell.loading')}</p>
{:else}
  <div class="app">
    <TitleStrip onpalette={inApp ? togglePalette : undefined} fold={inApp} user={inApp ? (acct.username ?? '') : undefined} />
    <div class="body">
      {#if inApp}<Sidebar downloads={waiting} />{/if}
      <div class="col">
        <main class="content scroll" aria-live="polite" bind:this={content}>
          <OfflineBar />
          <UpdateBar /><!-- also before sign-in: an update may be what fixes it -->
          <div class="page">
            {#if !inApp || $route.name === 'start'}{#if $views.start}{@const Start = $views.start}<Start ondone={refresh} />{/if}
            {:else if $route.name === 'download'}<Downloads />
            {:else if $route.name === 'search'}<Search />
            {:else if $route.name === 'artist'}{#key $route.id}<Artist id={$route.id} />{/key}
            {:else if $route.name === 'discover'}<Discover />
            {:else if $route.name === 'mylibrary'}<MyLibrary />
            {:else if $route.name === 'local'}<Local />
            {:else if $route.name === 'history'}<History />
            {:else if $route.name === 'tools'}<Tools />
            {:else if $route.name === 'settings'}{#if $views.settings}{@const Settings = $views.settings}<Settings area={$route.id} onsignout={leave} />{/if}
            {/if}
          </div>
        </main>
      </div>
    </div>
  </div>
  {#if paletteOpen && inApp}<Palette onclose={() => (paletteOpen = false)} onsignout={leave} />{/if}
  <ImportPrompt auto ondone={refresh} />
{/if}
<Toast />

<style>
  .app { height: 100%; display: flex; flex-direction: column; background: var(--ground); }
  .body { flex: 1; min-height: 0; display: flex; }
  .col { position: relative; flex: 1; min-width: 0; display: flex; flex-direction: column; padding-right: 8px; }
  .content { flex: 1; min-height: 0; border-radius: 14px; background: var(--ground); container-type: inline-size; }
  .page { padding: 16px var(--gutter) 48px; }
  .wait { text-align: center; padding-top: 30vh; }
</style>
