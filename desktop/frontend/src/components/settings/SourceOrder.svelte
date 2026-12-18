<script lang="ts">
  // Settings > Sources & sync, "Download from" (source_mode, source_order, disabled_sources). Auto: each format's own
  // order, with the switches to leave sources out. Custom: only the chosen sources, first tried first; reorder with
  // the up/down buttons (keyboard and pointer alike, no drag). A chosen source that cannot give the current format
  // is marked, and Go explains it on a failed row too. Go asks which sources give the format (SourcesFor).
  import { tick } from 'svelte';
  import { CATALOG, choiceLabel } from '../../lib/settingsCatalog';
  import { SOURCE_LABELS, toggleSource } from '../../lib/mylibrary';
  import { CUSTOM_SOURCES, cleanOrder, moveSource, chooseSource, startOrder, cannotGive } from '../../lib/sourceOrder';
  import { SourcesFor } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import Row from './Row.svelte';
  import Segmented from './Segmented.svelte';
  import Switch from '../ui/Switch.svelte';
  import Icon from '../ui/Icon.svelte';

  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  let { prefs, saved, set }: { prefs: Record<string, any>; saved: Record<string, number>; set: (k: string, v: unknown) => void } = $props();
  const row = (k: string) => CATALOG.find((r) => r.key === k)!;
  const SKIPPABLE = row('disabled_sources').values ?? [];
  const name = (id: string) => SOURCE_LABELS[id] ?? id;

  const mode = $derived<string>(prefs.source_mode === 'custom' ? 'custom' : 'auto');
  const order = $derived(cleanOrder(prefs.source_order));
  const disabled = $derived<string[]>(prefs.disabled_sources ?? []);
  const inUse = $derived(SKIPPABLE.length - disabled.length);
  const fmt = $derived(choiceLabel(row('format'), String(prefs.format ?? 'flac')));

  // which sources can give the chosen format; null until Go answers (nothing is marked meanwhile)
  let offers = $state<string[] | null>(null);
  $effect(() => {
    const f = String(prefs.format ?? 'flac'), a = !!prefs.allow_16bit_fallback;
    let live = true;
    SourcesFor(f, a).then((o) => { if (live) offers = o ?? []; }).catch(() => { if (live) offers = null; });
    return () => { live = false; };
  });
  const lacking = $derived(cannotGive(order, offers));
  const noneGive = $derived(offers !== null && order.length > 0 && lacking.length === order.length);
  const unchosen = $derived(CUSTOM_SOURCES.filter((x) => !order.includes(x)));

  let list = $state<HTMLOListElement>();
  let said = $state(''); // the live region: where a moved source went
  function setMode(m: string) {
    if (m === mode) return;
    if (m === 'custom') set('source_order', startOrder(prefs.source_order, offers ?? []));
    set('source_mode', m);
  }
  async function move(id: string, dir: -1 | 1) {
    const next = moveSource(order, id, dir);
    set('source_order', next);
    said = t('settings.source_moved', { source: name(id), n: next.indexOf(id) + 1, total: next.length });
    await tick(); // keep focus on the moved source: the same button, or the other one once it reached an end
    const li = list?.querySelector<HTMLElement>(`[data-src="${id}"]`);
    const b = li?.querySelector<HTMLButtonElement>(`[data-dir="${dir}"]:not(:disabled)`) ?? li?.querySelector<HTMLButtonElement>('[data-dir]:not(:disabled)');
    b?.focus();
  }
  function drop(id: string) {
    const i = order.indexOf(id);
    set('source_order', chooseSource(order, id, false));
    said = t('settings.source_removed', { source: name(id) });
    void tick().then(() => list?.querySelectorAll<HTMLElement>('[data-src]')[Math.max(0, i - 1)]?.querySelector<HTMLElement>('button:not(:disabled)')?.focus());
  }
  function add(id: string) {
    set('source_order', chooseSource(order, id, true));
    said = t('settings.source_added', { source: name(id), n: order.length + 1 });
  }
</script>

<div class="jump" data-key="source_mode">
  <Row label={t('settings.source_mode_label')} help={t('settings.source_mode_help')}
    saved={(saved.source_mode ?? 0) + (saved.source_order ?? 0) + (saved.disabled_sources ?? 0)}>
    <Segmented value={mode} label={t('settings.source_mode_label')} onchange={setMode}
      options={[{ id: 'auto', label: t('settings.source_auto') }, { id: 'custom', label: t('settings.source_custom') }]} />
    {#if mode === 'auto'}
      <p class="t-12 ink-3">{t('settings.source_auto_note')}</p>
      <div class="jump" data-key="disabled_sources">
        <p class="t-12 ink-2 sub">{t('settings.sources_help')}</p>
        <div class="grid">
          {#each SKIPPABLE as id (id)}
            {@const on = !disabled.includes(id)}
            <Switch label={SOURCE_LABELS[id] ?? id} checked={on} disabled={on && inUse === 1}
              onchange={(v) => set('disabled_sources', toggleSource(SKIPPABLE, disabled, id, v))} />
          {/each}
        </div>
        {#if inUse === 1}<p class="t-12 ink-3">{t('settings.sources_last')}</p>{/if}
      </div>
    {:else}
      <div class="jump" data-key="source_order">
        <p class="t-12 ink-2 sub" id="so-head">{t('settings.source_order_head')}</p>
        <ol class="order" bind:this={list} aria-labelledby="so-head">
          {#each order as id, i (id)}
            {@const lacks = lacking.includes(id)}
            <li data-src={id} class:lacks>
              <span class="pos num t-12" aria-hidden="true">{i + 1}</span>
              <span class="nm">
                <span class="t-14">{name(id)}</span>
                {#if lacks}<span class="t-12 why"><Icon name="alert-triangle" size={14} />{t('settings.source_cannot', { format: fmt })}</span>{/if}
              </span>
              <button type="button" class="ib" data-dir="-1" disabled={i === 0} onclick={() => move(id, -1)}
                aria-label={t('settings.source_up', { source: name(id) })} data-tip={t('settings.source_up_tip')}><Icon name="chevron-up" size={16} /></button>
              <button type="button" class="ib" data-dir="1" disabled={i === order.length - 1} onclick={() => move(id, 1)}
                aria-label={t('settings.source_down', { source: name(id) })} data-tip={t('settings.source_down_tip')}><Icon name="chevron-down" size={16} /></button>
              <button type="button" class="ib x" disabled={order.length === 1} onclick={() => drop(id)}
                aria-label={t('settings.source_remove', { source: name(id) })} data-tip={t('settings.source_remove_tip')}><Icon name="x" size={16} /></button>
            </li>
          {/each}
        </ol>
        {#if order.length === 1}<p class="t-12 ink-3">{t('settings.source_one')}</p>{/if}
        {#if noneGive}<p class="t-12 warn" role="alert"><Icon name="alert-triangle" size={14} />{t('settings.source_none_give', { format: fmt })}</p>{/if}
        {#if unchosen.length}
          <p class="t-12 ink-2 sub" id="so-add">{t('settings.source_add_head')}</p>
          <div class="adds" role="group" aria-labelledby="so-add">
            {#each unchosen as id (id)}
              {@const lacks = offers !== null && !offers.includes(id)}
              <button type="button" class="btn quiet add t-12" class:lacks onclick={() => add(id)}
                aria-label={lacks ? t('settings.source_add_lacks', { source: name(id), format: fmt }) : t('settings.source_add', { source: name(id) })}
                title={lacks ? t('settings.source_cannot', { format: fmt }) : undefined}><Icon name="plus" size={14} />{name(id)}</button>
            {/each}
          </div>
        {/if}
        <p class="t-12 ink-3">{t('settings.source_strict_note')}</p>
      </div>
    {/if}
    <p class="sr-only" aria-live="polite">{said}</p>
  </Row>
</div>

<style>
  .jump { border-radius: 22px; scroll-margin: 24px; display: flex; flex-direction: column; gap: 10px; }
  .sub { margin-top: 4px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 2px 24px; }
  .order { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  .order li { display: grid; grid-template-columns: 24px minmax(0, 1fr) auto auto auto; align-items: center; gap: 6px; min-height: 44px; padding: 0 6px 0 10px; border-radius: 10px; background: var(--raised); }
  .pos { color: var(--ink-3); text-align: center; }
  .nm { min-width: 0; display: flex; flex-direction: column; gap: 2px; }
  .nm > span:first-child { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .lacks .nm > span:first-child { color: var(--ink-3); }
  .why, .warn { display: inline-flex; align-items: center; gap: 6px; }
  .why { color: var(--ink-2); }
  .warn { color: var(--negative); }
  .ib { width: 32px; height: 32px; border-radius: 50%; display: grid; place-items: center; color: var(--ink-2); }
  .ib:hover:not(:disabled) { color: var(--ink); background: var(--hover); }
  .ib.x:hover:not(:disabled) { color: var(--negative); }
  .ib:disabled { opacity: .35; cursor: default; }
  .ib:focus-visible, .add:focus-visible { outline: 2px solid var(--light); outline-offset: 0; }
  .adds { display: flex; flex-wrap: wrap; gap: 6px; }
  .add { display: inline-flex; align-items: center; gap: 6px; height: 30px; }
  .add.lacks { color: var(--ink-3); }
</style>
