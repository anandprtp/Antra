<script lang="ts">
  // Settings > Sources & sync (C7-R7, C7-R13): which download sources are used, when tracked playlists are checked,
  // the tracked playlists themselves (switch, remove, Sync now, the last result) and the Apple Music country.
  // Rows come from the catalog (area "sources"); the kinds multiselect, time and days get their own controls here.
  import { onMount } from 'svelte';
  import { CATALOG } from '../../lib/settingsCatalog';
  import { TrackedPlaylists, SetTrackedEnabled, UntrackPlaylist, RunAutoSync, AutoSyncStatus } from '../../lib/api';
  import { skipKey, SOURCE_LABELS, DAYS, DAY_NAMES, hasDay, toggleDay, toggleSource, timeValue, parseTime, storefronts, type Tracked, type SyncResult } from '../../lib/mylibrary';
  import { go } from '../../lib/route';
  import { toast } from '../../lib/toast';
  import { t } from '../../lib/i18n';
  import Row from '../../components/settings/Row.svelte';
  import Switch from '../../components/ui/Switch.svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import Dialog from '../../components/ui/Dialog.svelte';

  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  let { prefs, saved, set }: { prefs: Record<string, any>; saved: Record<string, number>; set: (k: string, v: unknown) => void } = $props();
  const row = (k: string) => CATALOG.find((r) => r.key === k)!;
  const SOURCES = row('disabled_sources').values ?? [];

  let tracked = $state<Tracked[] | null>(null);
  let trackedErr = $state(false);
  let last = $state<SyncResult | null>(null);
  let syncing = $state(false);
  let removing = $state<Tracked | null>(null);

  async function loadTracked() {
    trackedErr = false;
    try { tracked = ((await TrackedPlaylists()) ?? []) as Tracked[]; } catch { trackedErr = true; tracked = tracked ?? []; }
  }
  async function loadLast() { try { last = (await AutoSyncStatus()) as SyncResult; } catch { /* nothing to show */ } }
  onMount(() => { void loadTracked(); void loadLast(); });

  const disabled = $derived<string[]>(prefs.disabled_sources ?? []);
  const inUse = $derived(SOURCES.length - disabled.length);
  const time = $derived(timeValue(prefs.auto_sync_hour ?? 3, prefs.auto_sync_minute ?? 0));
  function setTime(v: string) {
    const p = parseTime(v);
    if (!p) return;
    if (p.h !== prefs.auto_sync_hour) set('auto_sync_hour', p.h);
    if (p.m !== prefs.auto_sync_minute) set('auto_sync_minute', p.m);
  }
  const mask = $derived<number>(prefs.auto_sync_days ?? 127);

  async function flip(tr: Tracked, on: boolean) {
    try { await SetTrackedEnabled(tr.URL, on); tr.SyncEnabled = on; }
    catch { toast(t('mylibrary.sync_failed', { name: tr.Name }), { tone: 'error' }); await loadTracked(); }
  }
  async function remove() {
    const tr = removing; removing = null;
    if (!tr) return;
    try { await UntrackPlaylist(tr.URL); tracked = (tracked ?? []).filter((x) => x.URL !== tr.URL); toast(t('mylibrary.untracked', { name: tr.Name })); }
    catch { toast(t('mylibrary.untrack_failed'), { tone: 'error' }); }
  }
  async function syncNow() {
    syncing = true;
    try { last = (await RunAutoSync()) as SyncResult; await loadTracked(); }
    catch { toast(t('mylibrary.syncnow_failed'), { tone: 'error' }); }
    finally { syncing = false; }
  }

  const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' });
  function ago(ts: number | string): string {
    const ms = typeof ts === 'number' ? ts * 1000 : Date.parse(ts);
    if (!ms || Number.isNaN(ms)) return '';
    const s = (ms - Date.now()) / 1000, a = Math.abs(s);
    if (a < 60) return rtf.format(Math.round(s), 'second');
    if (a < 3600) return rtf.format(Math.round(s / 60), 'minute');
    if (a < 86400) return rtf.format(Math.round(s / 3600), 'hour');
    return rtf.format(Math.round(s / 86400), 'day');
  }
  const newTotal = $derived((last?.Playlists ?? []).reduce((n, p) => n + (p.New || 0), 0));
  const failedRuns = $derived((last?.Playlists ?? []).filter((p) => p.Err));
</script>

<div class="jump" data-key="disabled_sources">
  <Row label={t('settings.sources_label')} help={t('settings.sources_help')} saved={saved.disabled_sources}>
    <div class="grid">
      {#each SOURCES as id (id)}
        {@const on = !disabled.includes(id)}
        <Switch label={SOURCE_LABELS[id] ?? id} checked={on} disabled={on && inUse === 1}
          onchange={(v) => set('disabled_sources', toggleSource(SOURCES, disabled, id, v))} />
      {/each}
    </div>
    {#if inUse === 1}<p class="t-12 ink-3">{t('settings.sources_last')}</p>{/if}
  </Row>
</div>

<div class="jump" data-key="auto_sync_enabled">
  <Row label={row('auto_sync_enabled').label} help={row('auto_sync_enabled').help} saved={saved.auto_sync_enabled}>
    <Switch label={prefs.auto_sync_enabled ? t('settings.on') : t('settings.off')} name={row('auto_sync_enabled').label} checked={!!prefs.auto_sync_enabled} onchange={(v) => set('auto_sync_enabled', v)} />
    <div class="when" class:off={!prefs.auto_sync_enabled}>
      <div class="jump inline" data-key="auto_sync_hour">
        <label class="t-12 ink-2" for="ss-time">{t('settings.sync_time')}</label>
        <input id="ss-time" class="time t-14" type="time" step="60" value={time} disabled={!prefs.auto_sync_enabled}
          onchange={(e) => setTime(e.currentTarget.value)} data-key="auto_sync_minute" />
      </div>
      <div class="jump inline" data-key="auto_sync_days">
        <span class="t-12 ink-2" id="ss-days">{t('settings.sync_days')}</span>
        <div class="days" role="group" aria-labelledby="ss-days">
          {#each DAYS as d, i (d)}
            <button type="button" class="day t-12" aria-pressed={hasDay(mask, i)} aria-label={DAY_NAMES[i]} disabled={!prefs.auto_sync_enabled}
              onclick={() => set('auto_sync_days', toggleDay(mask, i))}>{d}</button>
          {/each}
        </div>
      </div>
    </div>
    <p class="t-12 ink-3">{t('settings.sync_open_only')}</p>
  </Row>
</div>

<div class="jump" data-key="tracked">
  <Row label={t('settings.tracked')} help={t('settings.tracked_help')}>
    {#if tracked === null}
      <div class="sk" aria-busy="true" aria-label={t('mylibrary.loading')}>{#each [0, 1, 2] as i (i)}<div class="skel" style:width="{70 - i * 15}%"></div>{/each}</div>
    {:else if trackedErr}
      <p class="t-14 err" role="alert">{t('settings.tracked_failed')} <button class="btn quiet" onclick={loadTracked}>{t('mylibrary.retry')}</button></p>
    {:else if !tracked.length}
      <div class="empty">
        <p class="t-14 ink-2">{t('settings.tracked_none')}</p>
        <button class="btn" onclick={() => go('mylibrary')}><Icon name="library" size={16} />{t('settings.open_mylibrary')}</button>
      </div>
    {:else}
      <ul class="tracked">
        {#each tracked as tr (tr.URL)}
          <li>
            <div class="tm">
              <p class="t-14 name" title={tr.Name}><bdi>{tr.Name}</bdi></p>
              <p class="t-12 ink-3">{t('mylibrary.tracks', { count: tr.Count, n: tr.Count.toLocaleString() })}{tr.LastSyncTS ? ' · ' + t('settings.checked_ago', { when: ago(tr.LastSyncTS) }) : ''}</p>
            </div>
            <button class="tsw" role="switch" aria-checked={tr.SyncEnabled} aria-label={t('mylibrary.sync_label', { name: tr.Name })} onclick={() => flip(tr, !tr.SyncEnabled)}>
              <span class="track" aria-hidden="true"><span class="knob"></span></span>
            </button>
            <button class="icon-x" aria-label={t('settings.untrack_named', { name: tr.Name })} data-tip={t('settings.untrack')} onclick={() => (removing = tr)}><Icon name="trash" size={16} /></button>
          </li>
        {/each}
      </ul>
    {/if}
    <div class="syncbar">
      <button class="btn" onclick={syncNow} disabled={syncing || !tracked?.length}><Icon name="refresh" size={16} />{syncing ? t('settings.syncing') : t('settings.sync_now')}</button>
      {#if last?.At}
        <p class="t-12 ink-2" role="status">
          {#if last.Skipped}{t('settings.last_skipped', { when: ago(last.At), why: t(`settings.${skipKey(last.Skipped)}`) })}
          {:else}{t('settings.last_run', { when: ago(last.At), count: newTotal })}{/if}
        </p>
      {/if}
    </div>
    {#if failedRuns.length}
      <ul class="fails t-12">{#each failedRuns as p (p.Name)}<li>{t('settings.sync_pl_failed', { name: p.Name })}</li>{/each}</ul>
    {/if}
  </Row>
</div>

<div class="jump" data-key="apple_storefront">
  <Row label={row('apple_storefront').label} help={row('apple_storefront').help} saved={saved.apple_storefront}>
    <select class="sel t-14" aria-label={row('apple_storefront').label} value={prefs.apple_storefront} onchange={(e) => set('apple_storefront', e.currentTarget.value)}>
      {#each storefronts(prefs.apple_storefront) as [code, name] (code)}<option value={code}>{name}</option>{/each}
    </select>
  </Row>
</div>

<Dialog open={!!removing} title={t('settings.untrack_title', { name: removing?.Name ?? '' })} onclose={() => (removing = null)}>
  <p>{t('settings.untrack_body')}</p>
  {#snippet actions()}
    <button class="btn quiet" data-initial onclick={() => (removing = null)}>{t('settings.cancel')}</button>
    <button class="btn primary" onclick={remove}>{t('settings.untrack')}</button>
  {/snippet}
</Dialog>

<style>
  .jump { border-radius: 22px; scroll-margin: 24px; }
  .jump.inline { border-radius: 10px; display: flex; flex-direction: column; gap: 6px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 2px 24px; }
  .when { display: flex; gap: 24px; flex-wrap: wrap; align-items: flex-end; transition: opacity var(--t-2, 200ms); }
  .when.off { opacity: .5; }
  .time { height: 36px; padding: 0 12px; border: 0; border-radius: var(--r-input); background: var(--raised); color: var(--ink); color-scheme: inherit; font-variant-numeric: tabular-nums; }
  .time:focus-visible, .sel:focus-visible { outline: 2px solid var(--light); outline-offset: 0; }
  .days { display: flex; gap: 4px; }
  .day { width: 40px; height: 32px; border-radius: var(--r-pill); background: var(--raised); color: var(--ink-2); font-weight: 500; transition: background-color var(--t-1, 120ms), color var(--t-1, 120ms); }
  .day:hover:not(:disabled) { color: var(--ink); }
  .day[aria-pressed='true'] { background: var(--invert-bg); color: var(--invert-ink); }
  .day:disabled { cursor: default; }
  .sel { height: 36px; padding: 0 12px; border: 0; border-radius: var(--r-input); background: var(--raised); color: var(--ink); align-self: flex-start; max-width: 100%; }
  .tracked { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
  .tracked li { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 12px; min-height: 52px; padding: 0 8px; margin: 0 -8px; border-radius: 10px; }
  .tracked li:hover { background: var(--hover); }
  .tm { min-width: 0; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
  .tsw { padding: 6px; border-radius: var(--r-pill); }
  .track { display: block; position: relative; width: 36px; height: 20px; border-radius: var(--r-pill); background: var(--control); transition: background-color var(--t-2, 200ms); }
  .knob { position: absolute; top: 3px; left: 3px; width: 14px; height: 14px; border-radius: 50%; background: var(--ink); transition: transform var(--t-3, 320ms) var(--ease-press, ease); }
  .tsw[aria-checked='true'] .track { background: var(--invert-bg); }
  .tsw[aria-checked='true'] .knob { transform: translateX(16px); background: var(--invert-ink); }
  :global(:root[data-motion='still']) .knob { transition: none; }
  .icon-x { width: 32px; height: 32px; border-radius: 50%; display: grid; place-items: center; color: var(--ink-3); }
  .icon-x:hover { color: var(--negative); background: var(--hover); }
  .syncbar { display: flex; align-items: center; gap: 14px; flex-wrap: wrap; }
  .fails { margin: 0; padding-left: 18px; color: var(--negative); overflow-wrap: anywhere; }
  .empty { display: flex; flex-direction: column; gap: 10px; align-items: flex-start; }
  .err { color: var(--negative); display: flex; align-items: center; gap: 8px; }
  .sk { display: flex; flex-direction: column; gap: 12px; padding: 6px 0; }
  .skel { height: 12px; border-radius: 6px; background: var(--raised); animation: breathe 1.6s ease-in-out infinite; }
  @keyframes breathe { 50% { opacity: .55; } }
  :global(:root[data-motion='still']) .skel { animation: none; }
  @media (prefers-reduced-motion: reduce) { .skel { animation: none; } }
</style>
