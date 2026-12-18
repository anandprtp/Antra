<script lang="ts">
  // Audio analyzer (Tools tab, C7-R8/R9): files in by drop, Choose files or Choose a folder (Go hands back ids, never
  // paths), checked one at a time; one file in detail or all of them as a gallery; spectrograms saved as PNG.
  import { analyzer, colours } from '../../views/Tools/store';
  import { summary, exportable, fakeBadge, verdict, BADGE_TEXT, type Item } from '../../lib/analyzer';
  import { MAPS, decodeCols, FULL, example, type MapName } from '../../lib/spectrogram';
  import { SaveAnalyzerPNG, AnalyzerExportFolder, AnalyzerExportDone, SaveAnalyzerPNGInFolder } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { toast } from '../../lib/toast';
  import Icon from '../ui/Icon.svelte';
  import Segmented from '../settings/Segmented.svelte';
  import Spectrogram, { drawInto, themeColors } from './Spectrogram.svelte';
  import Report from './Report.svelte';

  const st = analyzer.state;
  const items = $derived($st.items);
  const sel = $derived(items.find((i) => i.key === $st.selected) ?? items[0] ?? null);
  const sum = $derived(summary(items));
  const many = $derived(items.length > 1);
  let root = $state<HTMLDivElement>();
  let spec = $state<Spectrogram>();
  let over = $state(false);
  let depth = 0;

  // a file drop on the window: Wails hands the paths to Go, which keeps the audio ones; read them once it has
  const files = (e: DragEvent) => !!e.dataTransfer && Array.from(e.dataTransfer.types).includes('Files');
  function enter(e: DragEvent) { if (!files(e)) return; e.preventDefault(); depth++; over = true; }
  function leave() { if (--depth <= 0) { depth = 0; over = false; } }
  async function drop(e: DragEvent) {
    if (!files(e)) return;
    e.preventDefault();
    depth = 0; over = false;
    if (!(await analyzer.dropped())) toast(t('tools.analyzer.added_none'));
  }
  async function pick(kind: 'files' | 'folder') {
    const n = kind === 'files' ? await analyzer.pick() : await analyzer.folder();
    if (n === 0 && kind === 'folder') toast(t('tools.analyzer.added_none'));
  }

  // one canvas reused for every file, rendered one at a time
  let big: HTMLCanvasElement | undefined;
  function full(i: Item): string {
    if (!i.report || !root) return '';
    const c = (big ??= document.createElement('canvas'));
    c.width = 3200; c.height = 1280;
    const ctx = c.getContext('2d');
    if (!ctx) return '';
    const s = i.report.spec;
    drawInto(ctx, 1600, 640, 2, decodeCols(s.cols), s.maxHz, s.seconds, $colours, FULL, themeColors(root), { axes: true, cutoffHz: i.report.cutoffHz });
    return c.toDataURL('image/png');
  }
  async function saveOne(whole: boolean) {
    if (!sel?.report || !spec) return;
    try {
      const name = await SaveAnalyzerPNG(sel.name, spec.toPNG(whole));
      if (name) toast(t('tools.analyzer.saved', { name }));
    } catch { toast(t('tools.analyzer.save_failed'), { tone: 'error' }); }
  }
  async function saveAll() {
    // T11-B: Go asks for the folder once, then each PNG is made and sent on its own (one data URL in flight)
    // each run has its own folder id, so a second Save all started meanwhile never writes into this one's folder
    let n = 0, failed = 0, run = '';
    try { run = await AnalyzerExportFolder(); } catch { toast(t('tools.analyzer.save_failed'), { tone: 'error' }); return; }
    if (!run) return;
    try {
      for (const i of exportable(items)) {
        try { if (await SaveAnalyzerPNGInFolder(run, i.name, full(i))) n++; else failed++; } catch { failed++; }
        await new Promise((r) => requestAnimationFrame(() => r(null))); // the window stays alive between files
      }
    } finally { big = undefined; void AnalyzerExportDone(run).catch(() => {}); }
    if (failed) toast(t('tools.analyzer.save_failed'), { tone: 'error' });
    if (n) toast(t('tools.analyzer.saved_all', { count: n }));
  }

  const tone = { good: 'check', bad: 'alert-circle', plain: 'info' } as const;
  const stateText = (i: Item) => t('tools.analyzer.state_' + i.state);
  const examples = [{ spec: example(22050), label: t('tools.analyzer.ex_lossless') }, { spec: example(16000), label: t('tools.analyzer.ex_lossy') }];
  const open = (i: Item) => { analyzer.select(i.key); analyzer.setMode('single'); };
</script>

<svelte:window ondragenter={enter} ondragover={(e) => { if (files(e)) e.preventDefault(); }} ondragleave={leave} ondrop={drop} />

<div class="az" bind:this={root}>
  {#if !items.length}
    <div class="empty" class:over>
      <div class="intro">
      <div class="glyph"><Icon name="waveform" size={28} /></div>
      <h2 class="t-22">{t('tools.analyzer.drop_title')}</h2>
      <p class="t-14 ink-2">{t('tools.analyzer.drop_body')}</p>
      <div class="acts">
        <button class="btn primary" onclick={() => pick('files')}><Icon name="file-import" size="s" />{t('tools.analyzer.add_files')}</button>
        <button class="btn" onclick={() => pick('folder')}><Icon name="folder" size="s" />{t('tools.analyzer.add_folder')}</button>
      </div>
      </div>
      <div class="examples" role="group" aria-label={t('tools.analyzer.ex_title')}>
        {#each examples as e (e.label)}
          <div class="ex"><Spectrogram spec={e.spec} map={$colours} name={e.label} compact height={104} /><p class="t-12 ink-2">{e.label}</p></div>
        {/each}
      </div>
    </div>
  {:else}
    <div class="bar">
      <p class="t-14 count" role="status">
        <span class="num">{t('tools.analyzer.counts', { done: sum.done, total: sum.total })}</span>
        {#if sum.error}<span class="err num">{t('tools.analyzer.counts_err', { n: sum.error })}</span>{/if}
      </p>
      <div class="tools">
        <button class="btn quiet" onclick={() => pick('files')}><Icon name="plus" size="s" />{t('tools.analyzer.add_files')}</button>
        <button class="btn quiet" onclick={() => pick('folder')}><Icon name="folder" size="s" />{t('tools.analyzer.add_folder')}</button>
        {#if many}<Segmented label={t('tools.analyzer.view')} value={$st.mode} options={[{ id: 'single', label: t('tools.analyzer.single') }, { id: 'gallery', label: t('tools.analyzer.gallery') }]} onchange={(m) => analyzer.setMode(m)} />{/if}
        <Segmented label={t('tools.analyzer.colours')} value={$colours} options={MAPS.map((m) => ({ id: m, label: t('tools.analyzer.map_' + m) }))} onchange={(m) => colours.set(m as MapName)} />
        {#if sum.left}<button class="btn" onclick={() => analyzer.cancel()}><Icon name="stop" size="s" />{t('tools.analyzer.cancel')}</button>
        {:else}<button class="btn quiet" onclick={() => analyzer.clear()}><Icon name="trash" size="s" />{t('tools.analyzer.clear')}</button>{/if}
      </div>
    </div>

    {#if $st.mode === 'gallery' && many}
      <ul class="gallery">
        {#each items as i (i.key)}
          {@const v = i.report ? verdict(i.report) : null}
          <li>
            <button class="card" onclick={() => open(i)} aria-label="{i.name}, {v ? v.title : stateText(i)}">
              {#if i.report}<Spectrogram spec={i.report.spec} map={$colours} name={i.name} compact height={96} />
              {:else}<div class="skel thumb" class:live={i.state === 'running' || i.state === 'queued'}>{#if i.state === 'error' || i.state === 'cancelled'}<Icon name={i.state === 'error' ? 'alert-circle' : 'stop'} size={22} />{/if}</div>{/if}
              <span class="t-14 nm" title={i.name}>{i.name}</span>
              <span class="t-12 sub">
                {#if fakeBadge(i.report)}<span class="badge"><Icon name="alert-triangle" size={12} />{BADGE_TEXT}</span>
                {:else if v}<span class="tone {v.tone}"><Icon name={tone[v.tone]} size={12} />{v.title}</span>
                {:else}<span class="ink-3" class:err={i.state === 'error'}>{stateText(i)}</span>{/if}
              </span>
            </button>
          </li>
        {/each}
      </ul>
    {:else}
      <div class="split" class:many>
        {#if many}
          <nav aria-label={t('tools.analyzer.files')}>
            <ul class="list scroll">
              {#each items as i (i.key)}
                {@const v = i.report ? verdict(i.report) : null}
                <li class:on={i.key === sel?.key}>
                  <button class="row" aria-current={i.key === sel?.key ? 'true' : undefined} onclick={() => analyzer.select(i.key)}>
                    <span class="t-14 nm" title={i.name}>{i.name}</span>
                    <span class="t-12 sub">
                      {#if fakeBadge(i.report)}<span class="badge sm">{BADGE_TEXT}</span>
                      {:else if v}<span class="tone {v.tone}">{v.title}</span>
                      {:else}<span class:err={i.state === 'error'} class:pulse={i.state === 'running'}>{stateText(i)}</span>{/if}
                    </span>
                  </button>
                  <button class="icon-btn x" aria-label={t('tools.analyzer.remove', { name: i.name })} onclick={() => analyzer.remove(i.key)}><Icon name="x" size="s" /></button>
                </li>
              {/each}
            </ul>
          </nav>
        {/if}
        {#if sel}
          <article class="main" aria-labelledby="az-name">
            <header>
              <h2 id="az-name" class="t-22 title" title={sel.name}>{sel.name}</h2>
              {#if sel.report}
                {@const v = verdict(sel.report)}
                <div class="verdict">
                  {#if fakeBadge(sel.report)}<span class="badge"><Icon name="alert-triangle" size="s" />{BADGE_TEXT}</span>{/if}
                  <p class="t-16 vt {v.tone}"><Icon name={tone[v.tone]} size="s" />{v.title}</p>
                  <p class="t-14 ink-2 vd">{v.detail}</p>
                </div>
              {/if}
            </header>
            {#if sel.report}
              {#key sel.key}<Spectrogram bind:this={spec} spec={sel.report.spec} map={$colours} name={sel.name} cutoffHz={sel.report.cutoffHz} />{/key}
              <div class="saves">
                <button class="btn" onclick={() => saveOne(true)}><Icon name="download" size="s" />{t('tools.analyzer.save')}</button>
                <button class="btn quiet" onclick={() => saveOne(false)}>{t('tools.analyzer.save_view')}</button>
                {#if exportable(items).length > 1}<button class="btn quiet" onclick={saveAll}>{t('tools.analyzer.save_all')}</button>{/if}
              </div>
              <Report report={sel.report} />
            {:else if sel.state === 'running' || sel.state === 'queued'}
              <div class="wait" aria-busy="true">
                <p class="t-14 ink-2" role="status">{stateText(sel)}{#if sel.state === 'running'}<span class="ink-3"> · {t('tools.analyzer.checking_d')}</span>{/if}</p>
                <div class="skel plot live"></div>
                <div class="skel-facts">{#each [0, 1, 2] as k (k)}<div class="skel box live"></div>{/each}</div>
              </div>
            {:else}
              <div class="problem" role={sel.state === 'error' ? 'alert' : undefined}>
                <Icon name={sel.state === 'error' ? 'alert-circle' : 'stop'} size={22} />
                <div>
                  <p class="t-16">{stateText(sel)}</p>
                  <p class="t-14 ink-2">{sel.state === 'error' ? sel.err : t('tools.analyzer.stopped_d')}</p>
                </div>
                <button class="btn" onclick={() => analyzer.retry(sel.key)}><Icon name="retry" size="s" />{t('tools.analyzer.retry')}</button>
              </div>
            {/if}
          </article>
        {/if}
      </div>
    {/if}
  {/if}
  {#if over}<div class="drop-hint" aria-hidden="true"><Icon name="plus" size={28} /><span class="t-16">{t('tools.analyzer.drop_here')}</span></div>{/if}
</div>

<style>
  .az { position: relative; min-width: 0; display: flex; flex-direction: column; gap: 20px; }
  .empty {
    display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 0.9fr); align-items: center; gap: 40px; padding: 44px 48px;
    background: var(--surface); border-radius: 20px; min-height: 340px; transition: background-color var(--t-2, 200ms);
  }
  .intro { display: flex; flex-direction: column; align-items: flex-start; gap: 12px; }
  .examples { margin: 0; display: flex; flex-direction: column; gap: 14px; }
  .ex { display: flex; flex-direction: column; gap: 6px; }
  .empty.over { background: var(--raised); }
  .empty p { max-width: 56ch; }
  .glyph { width: 56px; height: 56px; display: grid; place-items: center; color: var(--light); margin-bottom: 4px; }
  .acts { display: flex; gap: 8px; margin-top: 8px; flex-wrap: wrap; }
  .btn :global(.icon) { margin-right: 6px; }

  .bar { display: flex; align-items: center; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
  .count { display: flex; gap: 12px; color: var(--ink-2); }
  .err { color: var(--negative); }
  .tools { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }

  .split { display: grid; grid-template-columns: minmax(0, 1fr); gap: 28px; align-items: start; }
  .split.many { grid-template-columns: 240px minmax(0, 1fr); }
  nav { position: sticky; top: 0; }
  .list { list-style: none; margin: 0; padding: 0; max-height: calc(100vh - 220px); display: flex; flex-direction: column; gap: 2px; }
  .list li { position: relative; border-radius: 10px; transition: background-color var(--t-1, 120ms); }
  .list li:hover { background: var(--hover); }
  .list li.on { background: var(--raised); }
  .row { width: 100%; text-align: left; padding: 8px 36px 8px 12px; display: flex; flex-direction: column; gap: 2px; border-radius: 10px; }
  .row:focus-visible, .card:focus-visible { outline: 2px solid var(--light); outline-offset: 0; }
  .x { position: absolute; right: 4px; top: 50%; translate: 0 -50%; width: 28px; height: 28px; display: grid; place-items: center; opacity: 0; color: var(--ink-3); border-radius: 8px; }
  .list li:hover .x, .x:focus-visible { opacity: 1; }
  .x:focus-visible { outline: 2px solid var(--light); }
  .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink); min-width: 0; }
  .sub { color: var(--ink-3); display: flex; align-items: center; min-width: 0; }

  .tone { display: inline-flex; align-items: center; gap: 4px; }
  .tone.good { color: var(--positive); }
  .tone.bad { color: var(--negative); }
  .tone.plain { color: var(--ink-2); }
  .badge { display: inline-flex; align-items: center; gap: 5px; height: 24px; padding: 0 10px; border-radius: var(--r-pill); background: color-mix(in srgb, var(--negative) 14%, transparent); color: var(--negative); font-weight: 600; font-size: var(--fs-12); white-space: nowrap; }
  .badge.sm { height: 20px; padding: 0 8px; }

  .main { min-width: 0; display: flex; flex-direction: column; gap: 16px; }
  header { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .verdict { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 12px; }
  .vt { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; }
  .vt.good { color: var(--positive); }
  .vt.bad { color: var(--negative); }
  .vd { flex-basis: 100%; max-width: 72ch; }
  .saves { display: flex; gap: 8px; flex-wrap: wrap; }

  .gallery { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 16px; }
  .card { width: 100%; text-align: left; display: flex; flex-direction: column; gap: 6px; padding: 8px 8px 12px; border-radius: 14px; background: var(--surface); transition: background-color var(--t-1, 120ms), transform var(--t-2, 200ms) var(--ease-press, ease); }
  .card:hover { background: var(--hover); }
  .card:active { transform: scale(.98); }
  .card .nm, .card .sub { padding: 0 4px; }

  .wait { display: flex; flex-direction: column; gap: 16px; }
  .skel { background: var(--surface); border-radius: 12px; }
  .skel.plot { height: 300px; }
  .skel.thumb { height: 96px; border-radius: 8px; background: var(--raised); display: grid; place-items: center; color: var(--ink-3); }
  .skel-facts { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
  .skel.box { height: 132px; border-radius: 14px; }
  .live { animation: breathe 1.6s var(--ease-in-out, ease) infinite; }
  .pulse { animation: breathe 1.6s var(--ease-in-out, ease) infinite; }
  @keyframes breathe { 50% { opacity: .55; } }
  :global(:root[data-motion='still']) .live, :global(:root[data-motion='still']) .pulse { animation: none; }
  @media (prefers-reduced-motion: reduce) { .live, .pulse { animation: none; } }

  .problem { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 14px; padding: 20px; background: var(--surface); border-radius: 14px; }
  .problem > :global(.icon) { color: var(--ink-3); }
  .problem p { overflow-wrap: anywhere; }

  .drop-hint {
    position: absolute; inset: 0; z-index: 5; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px;
    background: var(--scrim); border-radius: 20px; color: var(--ink); pointer-events: none; outline: 2px solid var(--light); outline-offset: -2px;
  }
  .empty.over ~ .drop-hint { display: none; }
  @container (max-width: 900px) {
    .empty { grid-template-columns: minmax(0, 1fr); }
    .split.many { grid-template-columns: minmax(0, 1fr); }
    nav { position: static; }
    .list { max-height: 220px; }
    .skel-facts { grid-template-columns: minmax(0, 1fr); }
  }
</style>
