<script lang="ts">
  // My Library (C7 Task 12): the user's own Spotify and Apple Music libraries. Connecting goes through ConnectDialog
  // (browser login or paste, C7-R4); every release opens in Preview (C7-R14), artists open their discography, and
  // any playlist can be auto-synced (C7-R7). Credentials never reach this view: Go answers with names and lists only.
  import { onMount } from 'svelte';
  import { MyLibraryStatus, SpotifyLibrary, AppleLibrary, DisconnectSpotify, DisconnectApple, TrackedPlaylists, TrackPlaylist, SetTrackedEnabled } from '../../lib/api';
  import { SERVICES, SECTIONS, LIKED_URL, APPLE_SONGS_URL, serviceName, setSync, trackedFor,
    type Service, type ConnState, type SpotifyLib, type AppleLib, type Tracked } from '../../lib/mylibrary';
  import { openLink } from '../../lib/openLink';
  import { pendingView } from '../../lib/palette';
  import { toast } from '../../lib/toast';
  import { t } from '../../lib/i18n';
  import Segmented from '../../components/settings/Segmented.svelte';
  import Dialog from '../../components/ui/Dialog.svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import ConnectDialog from '../../components/mylibrary/ConnectDialog.svelte';
  import PlaylistRows from '../../components/mylibrary/PlaylistRows.svelte';
  import SpotifySections from '../../components/mylibrary/SpotifySections.svelte';
  import SyncToggle from '../../components/mylibrary/SyncToggle.svelte';

  const TAB_KEY = 'antra.free.mylibrary.tab';
  const readTab = (): Service => { try { return localStorage.getItem(TAB_KEY) === 'apple' ? 'apple' : 'spotify'; } catch { return 'spotify'; } };

  let service = $state<Service>(readTab());
  let status = $state<Record<Service, ConnState> | null>(null);
  let statusErr = $state(false);
  type Lib = { loading: boolean; err: string; sp?: SpotifyLib; ap?: AppleLib };
  let libs = $state<Record<Service, Lib>>({ spotify: { loading: false, err: '' }, apple: { loading: false, err: '' } });
  let section = $state<Record<Service, string>>({ spotify: 'liked', apple: 'songs' });
  let tracked = $state<Tracked[]>([]);
  let trackedOk = $state(false); // false until TrackedPlaylists answered: the sync switches wait for it
  let connectOpen = $state(false);
  let confirmOff = $state(false);
  let collBusy = $state(false);

  const conn = $derived(status?.[service]);
  const lib = $derived(libs[service]);

  function pick(s: Service) { service = s; try { localStorage.setItem(TAB_KEY, s); } catch { /* this session */ } if (status?.[s]?.Connected && !libs[s].sp && !libs[s].ap) void loadLib(s); }

  async function loadStatus() {
    statusErr = false;
    try {
      const s = await MyLibraryStatus();
      status = { spotify: s.Spotify, apple: s.Apple };
      for (const k of ['spotify', 'apple'] as Service[]) if (status[k].Connected && k === service) void loadLib(k);
    } catch { statusErr = true; }
  }
  async function loadLib(s: Service) {
    libs[s] = { ...libs[s], loading: true, err: '' };
    try {
      if (s === 'spotify') {
        const r = await SpotifyLibrary();
        libs.spotify = r.Err ? { loading: false, err: 'failed' } : { loading: false, err: '', sp: r.Lib as SpotifyLib };
      } else {
        const r = await AppleLibrary();
        libs.apple = r.Err ? { loading: false, err: 'failed' } : { loading: false, err: '', ap: r.Lib as AppleLib };
      }
    } catch { libs[s] = { loading: false, err: 'failed' }; }
  }
  async function loadTracked() {
    try { tracked = ((await TrackedPlaylists()) ?? []) as Tracked[]; trackedOk = true; }
    catch { trackedOk = false; toast(t('mylibrary.tracked_failed'), { tone: 'error' }); }
  }

  function connected(c: ConnState) {
    if (!status) status = { spotify: { Connected: false, Name: '', Err: '' }, apple: { Connected: false, Name: '', Err: '' } };
    status[service] = c;
    toast(c.Name && service === 'spotify' ? t('mylibrary.connected_as', { name: serviceName(service), who: c.Name }) : t('mylibrary.connected', { name: serviceName(service) }));
    void loadLib(service);
  }
  async function disconnect() {
    confirmOff = false;
    try {
      await (service === 'spotify' ? DisconnectSpotify() : DisconnectApple());
      if (status) status[service] = { Connected: false, Name: '', Err: '' };
      libs[service] = { loading: false, err: '' };
      toast(t('mylibrary.disconnected', { name: serviceName(service) }));
    } catch { toast(t('mylibrary.disconnect_failed'), { tone: 'error' }); }
  }

  const collUrl = $derived(service === 'spotify' ? LIKED_URL : APPLE_SONGS_URL);
  const collName = $derived(service === 'spotify' ? t('mylibrary.liked') : t('mylibrary.songs_title'));
  const collCount = $derived(service === 'spotify' ? lib.sp?.LikedCount ?? 0 : lib.ap?.SongsCount ?? 0);
  async function syncColl(on: boolean) {
    collBusy = true;
    try { await setSync(collUrl, on, tracked, { track: TrackPlaylist, setEnabled: SetTrackedEnabled }); await loadTracked(); }
    catch { toast(t('mylibrary.sync_failed', { name: collName }), { tone: 'error' }); }
    finally { collBusy = false; }
  }

  const playlists = $derived((service === 'spotify' ? lib.sp?.Playlists : lib.ap?.Playlists) ?? []);
  const counts = $derived<Record<string, number>>({
    liked: lib.sp?.LikedCount ?? 0, songs: lib.ap?.SongsCount ?? 0, playlists: playlists.length,
    albums: lib.sp?.Albums?.length ?? 0, artists: lib.sp?.Artists?.length ?? 0,
  });
  const ready = $derived(!!(lib.sp || lib.ap));

  onMount(() => {
    void loadStatus(); void loadTracked();
    // palette hand-over: "Connect Spotify / Apple Music" opens the connect dialog on that service
    return pendingView.subscribe((c) => { if (c === 'connect:spotify' || c === 'connect:apple') { pendingView.set(null); pick(c === 'connect:spotify' ? 'spotify' : 'apple'); connectOpen = true; } });
  });
</script>

<div class="ml">
  <header class="top">
    <h1 class="t-22">{t('mylibrary.title')}</h1>
    <Segmented label={t('mylibrary.service')} value={service} onchange={(v) => pick(v as Service)}
      options={SERVICES.map((s) => ({ id: s.id, label: s.name, dot: status ? { state: status[s.id].Connected ? 'resting' : 'off', tip: status[s.id].Connected ? t('mylibrary.dot_on') : t('mylibrary.dot_off') } : null }))} />
  </header>

  {#if statusErr}
    <section class="panel state" role="alert">
      <h2 class="t-16">{t('mylibrary.status_failed')}</h2>
      <button class="btn" onclick={loadStatus}><Icon name="retry" size={16} />{t('mylibrary.retry')}</button>
    </section>
  {:else if !status}
    <div class="panel" aria-busy="true" aria-label={t('mylibrary.loading')}>
      <div class="skel" style:width="38%" style:height="20px"></div>
      <div class="skel" style:width="62%"></div>
      <div class="skel" style:width="120px" style:height="36px" style:border-radius="999px"></div>
    </div>
  {:else if !conn?.Connected}
    <section class="panel hero" aria-labelledby="ml-connect">
      <div class="copy">
        <h2 id="ml-connect" class="t-22">{t('mylibrary.connect_title', { name: serviceName(service) })}</h2>
        <p class="t-16 ink-2">{t(`mylibrary.empty_lead.${service}`)}</p>
        <div class="acts">
          <button class="btn primary" onclick={() => (connectOpen = true)}>{t('mylibrary.connect_button', { name: serviceName(service) })}</button>
        </div>
        <p class="t-12 ink-3">{t('mylibrary.private')}</p>
      </div>
      <ul class="gets t-14" aria-label={t('mylibrary.what_you_get')}>
        {#each SECTIONS[service] as s (s)}<li><Icon name={s === 'artists' ? 'user' : s === 'albums' ? 'disc' : 'music'} size={18} /><span>{t(`mylibrary.get.${s}`)}</span></li>{/each}
        <li><Icon name="refresh" size={18} /><span>{t('mylibrary.get.sync')}</span></li>
      </ul>
    </section>
  {:else}
    <div class="bar">
      <p class="t-14 ink-2" role="status"><span class="hdot" data-h="resting" aria-hidden="true"></span>
        {service === 'spotify' && conn.Name ? t('mylibrary.signed_as', { who: conn.Name }) : t('mylibrary.signed_in', { name: serviceName(service) })}</p>
      <div class="bar-acts">
        <button class="btn quiet" onclick={() => { void loadLib(service); void loadTracked(); }} disabled={lib.loading}><Icon name="refresh" size={16} />{t('mylibrary.refresh')}</button>
        <button class="btn quiet" onclick={() => (confirmOff = true)}>{t('mylibrary.disconnect')}</button>
      </div>
    </div>

    {#if lib.err}
      <section class="panel state" role="alert">
        <h2 class="t-16">{t('mylibrary.lib_failed', { name: serviceName(service) })}</h2>
        <p class="t-14 ink-2 why">{t('mylibrary.lib_failed_body')}</p>
        <div class="acts"><button class="btn" onclick={() => loadLib(service)}><Icon name="retry" size={16} />{t('mylibrary.retry')}</button>
          <button class="btn quiet" onclick={() => (connectOpen = true)}>{t('mylibrary.reconnect')}</button></div>
      </section>
    {:else if !ready}
      <div class="sk-tabs" aria-hidden="true">{#each SECTIONS[service] as s (s)}<div class="skel" style:width="96px" style:height="30px" style:border-radius="999px"></div>{/each}</div>
      <ul class="sk-rows" aria-busy="true" aria-label={t('mylibrary.loading')}>
        {#each Array(7) as _, i (i)}<li><div class="skel sq"></div><div class="sk-meta"><div class="skel" style:width="{40 + ((i * 17) % 35)}%"></div><div class="skel" style:width="22%" style:height="10px"></div></div></li>{/each}
      </ul>
    {:else}
      <Segmented label={t('mylibrary.sections')} value={section[service]} onchange={(v) => (section[service] = v)}
        options={SECTIONS[service].map((s) => ({ id: s, label: `${t(`mylibrary.section.${s}`)} ${counts[s] ? counts[s].toLocaleString() : ''}`.trim() }))} />
      <section class="content" aria-label={t(`mylibrary.section.${section[service]}`)}>
        {#if section[service] === 'liked' || section[service] === 'songs'}
          {@const tr = trackedFor(collUrl, tracked)}
          <div class="coll">
            <div class="coll-art" aria-hidden="true"><Icon name="music" size={40} strokeWidth={1.4} /></div>
            <div class="coll-meta">
              <h2 class="t-22">{collName}</h2>
              <p class="t-14 ink-2">{t('mylibrary.tracks', { count: collCount, n: collCount.toLocaleString() })}</p>
              <div class="acts">
                <button class="btn primary" onclick={() => openLink(collUrl)} disabled={!collCount}><Icon name="download" size={16} />{t('mylibrary.preview_all')}</button>
                <SyncToggle on={!!tr?.SyncEnabled} busy={collBusy} disabled={!trackedOk} label={t('mylibrary.sync_label', { name: collName })} onchange={syncColl} />
              </div>
              <p class="t-12 ink-3">{t('mylibrary.coll_note')}</p>
            </div>
          </div>
        {:else if section[service] === 'playlists'}
          <PlaylistRows {playlists} {tracked} syncReady={trackedOk} onsynced={loadTracked} />
        {:else if section[service] === 'albums'}
          <SpotifySections albums={lib.sp?.Albums ?? []} />
        {:else}
          <SpotifySections artists={lib.sp?.Artists ?? []} />
        {/if}
      </section>
    {/if}
  {/if}
</div>

<ConnectDialog bind:open={connectOpen} {service} onconnected={connected} />
<Dialog bind:open={confirmOff} title={t('mylibrary.disconnect_title', { name: serviceName(service) })}>
  <p>{t('mylibrary.disconnect_body')}</p>
  {#snippet actions()}
    <button class="btn quiet" data-initial onclick={() => (confirmOff = false)}>{t('mylibrary.cancel')}</button>
    <button class="btn primary" onclick={disconnect}>{t('mylibrary.disconnect')}</button>
  {/snippet}
</Dialog>

<style>
  .ml { display: flex; flex-direction: column; gap: 24px; padding: 24px 0 56px; max-width: 1180px; container-type: inline-size; }
  .top { display: flex; align-items: center; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
  .panel { background: var(--surface); border-radius: 20px; padding: 28px; display: flex; flex-direction: column; gap: 14px; }
  .state { align-items: flex-start; }
  .why { overflow-wrap: anywhere; max-width: 70ch; }
  .hero { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(220px, 1fr); gap: 32px 48px; align-items: center; padding: 40px; }
  .copy { display: flex; flex-direction: column; gap: 14px; align-items: flex-start; }
  .copy p.t-16 { max-width: 46ch; }
  .gets { list-style: none; margin: 0; padding: 20px 24px; border-radius: 16px; background: var(--raised); display: flex; flex-direction: column; gap: 12px; color: var(--ink); }
  .gets li { display: flex; gap: 12px; align-items: center; }
  .gets :global(.icon) { color: var(--ink-3); flex: none; }
  .acts { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; margin-top: -8px; }
  .bar p { display: flex; align-items: center; gap: 8px; }
  .bar .hdot { margin-left: 0; color: var(--positive); }
  .bar-acts { display: flex; gap: 4px; }
  .content { min-height: 200px; }
  .coll { display: grid; grid-template-columns: 180px minmax(0, 1fr); gap: 32px; align-items: center; background: var(--surface); border-radius: 20px; padding: 28px; }
  .coll-art { aspect-ratio: 1; border-radius: var(--r-cover-m); display: grid; place-items: center; background: var(--light-dim, var(--raised)); color: var(--light, var(--ink)); }
  .coll-meta { display: flex; flex-direction: column; gap: 10px; align-items: flex-start; }
  .coll-meta .acts { margin-top: 8px; }
  .skel { height: 12px; border-radius: 6px; background: var(--raised); animation: breathe 1.6s ease-in-out infinite; }
  @keyframes breathe { 50% { opacity: .55; } }
  :global(:root[data-motion='still']) .skel { animation: none; }
  @media (prefers-reduced-motion: reduce) { .skel { animation: none; } }
  .sk-tabs { display: flex; gap: 6px; }
  .sk-rows { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 14px; }
  .sk-rows li { display: flex; gap: 14px; align-items: center; }
  .sq { width: 48px; height: 48px; border-radius: var(--r-cover-s); flex: none; }
  .sk-meta { flex: 1; display: flex; flex-direction: column; gap: 8px; }
  @container (max-width: 760px) {
    .hero { grid-template-columns: minmax(0, 1fr); padding: 28px; }
    .coll { grid-template-columns: 120px minmax(0, 1fr); gap: 20px; }
  }
</style>
