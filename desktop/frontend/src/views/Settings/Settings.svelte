<script lang="ts">
  // Settings (Antra-GO's two-column layout): a quiet area list on the left, the area's rows on the right, every row
  // rendered from lib/settingsCatalog.ts (the palette searches the same table). Controls save themselves; a change
  // applies to downloads added afterwards (every queued job keeps its own copy), and the screen says so while jobs wait or run.
  import { onMount, tick } from 'svelte';
  import { go } from '../../lib/route';
  import { t } from '../../lib/i18n';
  import { toast } from '../../lib/toast';
  import { CATALOG, AREAS, TAGS, TOKENS, NAMING_DEFAULTS, parseTarget, choiceLabel, type SettingRow } from '../../lib/settingsCatalog';
  import { Settings as getSettings, SetSettings, PickLibrary, NamingPreview } from '../../lib/api';
  import { downloads } from '../Downloads/store';
  import { finished } from '../../lib/downloads';
  import { flashSetting } from '../../lib/palette';
  import { RANGE, parseNumber, mergeStored, serialSaver } from '../../lib/settingsSave';
  import Row from '../../components/settings/Row.svelte';
  import Segmented from '../../components/settings/Segmented.svelte';
  import Appearance from '../../components/settings/Appearance.svelte';
  import Switch from '../../components/ui/Switch.svelte';
  import Field from '../../components/ui/Field.svelte';
  import Dialog from '../../components/ui/Dialog.svelte';
  import Account from './Account.svelte';
  import About from './About.svelte';
  import SourcesSync from './SourcesSync.svelte';

  let { area: target = undefined, onsignout = () => {} }: { area?: string; onsignout?: () => void } = $props();

  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  type Prefs = Record<string, any>;
  let prefs = $state<Prefs | null>(null);
  let saved = $state<Record<string, number>>({});
  // the "applies to new downloads" note reads the app's one queue poll (lib/downloads: 500 ms while work exists, else 5 s)
  const { queue } = downloads;
  const pending = $derived($queue.jobs.some((j) => !finished(j)));
  let preview = $state<string[]>([]);
  let gate = $state(false); // the post-command confirm dialog

  const where = $derived(parseTarget(target));
  const cur = $derived(AREAS.find((a) => a.id === where.area) ?? AREAS[0]);
  const rows = $derived(CATALOG.filter((r) => r.area === cur.id && r.kind !== 'app'));
  const templates = $derived(rows.filter((r) => r.kind === 'template'));
  async function load() {
    try { prefs = { ...(await getSettings()) }; } catch { toast(t('settings.load_failed'), { tone: 'error' }); }
  }
  // after an import from About: settings.json changed under us, so drop what is shown and read it again
  function reload() { dirty.clear(); void load(); }
  // keys typed into since the last change event: a reload from Go must not overwrite them
  const dirty = new Set<string>();
  async function reconcile(more: () => boolean) {
    try {
      const stored = { ...(await getSettings()) };
      if (more()) return; // a change was made while we waited: the queued save carries it, stale values must not overwrite it
      prefs = mergeStored(prefs ?? {}, stored, dirty);
    } catch { /* keep what is shown */ }
  }
  // one save in flight at a time; a change made meanwhile runs after it with the latest values
  const save = serialSaver(async (keys, more) => {
    if (!prefs) return;
    try {
      await SetSettings($state.snapshot(prefs) as never);
      saved = { ...saved, ...Object.fromEntries(keys.map((k) => [k, (saved[k] ?? 0) + 1])) };
      if (!more()) await reconcile(more); // Go normalizes some values (blank cover name -> "cover"): show what is stored
    } catch {
      toast(t('settings.save_failed'), { tone: 'error' });
      await reconcile(more); // show what is really stored, keep what is being typed
    }
  });
  function set(key: string, v: unknown) { if (prefs) { prefs[key] = v; dirty.delete(key); void save(key); if (cur.id === 'files') schedulePreview(); } }

  // live naming preview from Go (C6-R12), 150 ms after the last keystroke
  let timer: ReturnType<typeof setTimeout> | undefined;
  function schedulePreview() {
    clearTimeout(timer);
    timer = setTimeout(async () => {
      if (!prefs) return;
      try { preview = (await NamingPreview(prefs as never)) ?? []; } catch { preview = []; }
    }, 150);
  }
  $effect(() => { if (prefs && cur.id === 'files') schedulePreview(); });

  // token chips go into the template that last had focus, at the caret
  let lastTemplate = 'album_track_filename_template';
  const inputs: Record<string, HTMLInputElement | undefined> = $state({});
  function addToken(tok: string) {
    if (!prefs) return;
    const el = inputs[lastTemplate];
    const v = String(prefs[lastTemplate] ?? '');
    const a = el?.selectionStart ?? v.length, b = el?.selectionEnd ?? v.length;
    prefs[lastTemplate] = v.slice(0, a) + `{${tok}}` + v.slice(b);
    schedulePreview();
    dirty.delete(lastTemplate);
    void save(lastTemplate);
    tick().then(() => { el?.focus(); const p = a + tok.length + 2; el?.setSelectionRange(p, p); });
  }
  function restoreDefaults() {
    if (!prefs) return;
    Object.assign(prefs, NAMING_DEFAULTS);
    dirty.clear();
    schedulePreview();
    void save('__restore');
    toast(t('settings.restored'));
  }

  function setNumber(r: SettingRow, el: HTMLInputElement) {
    const n = parseNumber(r.key, el.value);
    if (n === null) { el.value = String(prefs?.[r.key] ?? ''); return; } // empty or invalid: keep the stored value and show it again
    set(r.key, n);
  }

  function toggleTag(id: string, on: boolean) {
    if (!prefs) return;
    const off = new Set<string>(prefs.disabled_tags ?? []);
    if (on) off.delete(id); else off.add(id);
    set('disabled_tags', TAGS.map((x) => x[0]).filter((x) => off.has(x)));
  }

  // post command: switching it on, or changing the command, needs a fresh confirm
  function enableCommand(on: boolean) {
    if (!prefs) return;
    if (on && !prefs.post_command_confirmed) { prefs.post_command_enabled = false; gate = true; return; }
    set('post_command_enabled', on);
  }
  function commandChanged() {
    if (!prefs) return;
    prefs.post_command_confirmed = false;
    if (prefs.post_command_enabled) { prefs.post_command_enabled = false; gate = !!String(prefs.post_command).trim(); }
    dirty.delete('post_command');
    void save('post_command');
  }
  function confirmCommand() {
    if (!prefs) return;
    prefs.post_command_confirmed = true;
    prefs.post_command_enabled = true;
    gate = false;
    void save('post_command_enabled');
  }

  async function chooseLibrary() {
    try {
      const d = await PickLibrary();
      if (d && prefs) set('library', d);
    } catch { toast(t('settings.save_failed'), { tone: 'error' }); }
  }
  const baseName = (p: string) => p.replace(/[\\/]+$/, '').split(/[\\/]/).pop() || p;

  // a palette jump hands over the catalog key (lib/palette flashSetting); the route carries the area
  let flashKey = $state<string | null>(null);
  onMount(() => flashSetting.subscribe((k) => { if (k) { flashSetting.set(null); flashKey = k; } }));

  // a palette jump (#/settings/<area>#<key>) scrolls to the row and flashes it
  $effect(() => {
    const k = flashKey ?? where.key;
    if (!k || !prefs) return;
    void cur.id;
    tick().then(() => {
      const el = document.querySelector<HTMLElement>(`[data-key="${CSS.escape(k)}"]`);
      if (!el) return;
      const still = document.documentElement.dataset.motion === 'still' || matchMedia('(prefers-reduced-motion: reduce)').matches;
      el.scrollIntoView({ block: 'center', behavior: still ? 'auto' : 'smooth' });
      el.classList.remove('flash'); void el.offsetWidth; el.classList.add('flash');
      flashKey = null;
    });
  });

  onMount(() => { void load(); return () => clearTimeout(timer); }); // the shell runs the shared queue poll
</script>

<div class="settings">
  <nav class="areas" aria-label={t('settings.title')}>
    <h1 class="t-22">{t('settings.title')}</h1>
    <ul>
      {#each AREAS as a (a.id)}
        <li><button class="t-14" class:on={a.id === cur.id} aria-current={a.id === cur.id ? 'page' : undefined} onclick={() => go('settings', a.id)}>{a.label}</button></li>
      {/each}
    </ul>
  </nav>
  <div class="view">
    <header>
      <h2 class="t-22">{cur.label}</h2>
      {#if cur.lead}<p class="t-14 ink-2">{cur.lead}</p>{/if}
      {#if pending}<p class="note t-14" role="status">{t('settings.applies_next')}</p>{/if}
    </header>
    {#key cur.id}
      <div class="rows">
        {#if cur.id === 'appearance'}<Appearance />
        {:else if cur.id === 'account'}<Account {onsignout} />
        {:else if cur.id === 'about'}<About onimported={reload} {prefs} {saved} {set} />
        {:else if cur.id === 'sources' && prefs}<SourcesSync {prefs} {saved} {set} />
        {:else if prefs}
          {#each rows as r (r.key)}
            {#if r.key === 'post_command_confirmed'}<!-- part of the command gate, not its own row -->
            {:else if r.kind === 'template'}
              <div class="jump" data-key={r.key} onfocusin={() => (lastTemplate = r.key)}>
                <Row label={r.label} help={r.help} saved={saved[r.key]}>
                  <Field label={r.label} hideLabel bind:value={prefs[r.key]} bind:input={inputs[r.key]}
                    oninput={() => { lastTemplate = r.key; dirty.add(r.key); schedulePreview(); }} onchange={() => { dirty.delete(r.key); void save(r.key); }} />
                </Row>
              </div>
              {#if r === templates[templates.length - 1]}
                <Row label={t('settings.tokens')} help={t('settings.tokens_help')}>
                  <div class="chips" role="group" aria-label={t('settings.tokens')}>
                    {#each TOKENS as tok (tok)}<button type="button" class="chip t-12" onclick={() => addToken(tok)}>{`{${tok}}`}</button>{/each}
                  </div>
                  <div class="preview" aria-live="polite">
                    {#each [t('settings.pv_album'), t('settings.pv_single'), t('settings.pv_playlist')] as lab, i (lab)}
                      <p class="t-12 ink-3">{lab}</p><p class="t-14 path">{preview[i] ?? ''}</p>
                    {/each}
                  </div>
                </Row>
              {/if}
            {:else}
              <div class="jump" data-key={r.key}>
                <Row label={r.label} help={r.help} saved={saved[r.key]}>
                  {#if r.key === 'disabled_tags'}
                    <div class="tags">
                      {#each TAGS as [id, lab] (id)}<Switch label={lab} checked={!(prefs.disabled_tags ?? []).includes(id)} onchange={(v) => toggleTag(id, v)} />{/each}
                    </div>
                  {:else if r.key === 'post_command_enabled'}
                    <Switch label={prefs.post_command_enabled ? t('settings.on') : t('settings.off')} name={r.label} bind:checked={prefs.post_command_enabled} onchange={enableCommand} />
                    {#if prefs.post_command_enabled}<p class="t-12 ink-3">{t('settings.cmd_confirmed')}</p>{/if}
                  {:else if r.key === 'post_command'}
                    <Field label={r.label} hideLabel bind:value={prefs.post_command} placeholder={t('settings.cmd_placeholder')} oninput={() => dirty.add('post_command')} onchange={commandChanged} />
                  {:else if r.kind === 'switch'}
                    <Switch label={prefs[r.key] ? t('settings.on') : t('settings.off')} name={r.label} checked={prefs[r.key]} onchange={(v) => set(r.key, v)} />
                  {:else if r.kind === 'segmented'}
                    <Segmented label={r.label} value={prefs[r.key]} options={(r.values ?? []).map((v) => ({ id: v, label: choiceLabel(r, v) }))} onchange={(v) => set(r.key, v)} />
                  {:else if r.kind === 'select'}
                    <select class="sel t-14" aria-label={r.label} value={prefs[r.key]} onchange={(e) => set(r.key, e.currentTarget.value)}>
                      {#each r.values ?? [] as v (v)}<option value={v}>{choiceLabel(r, v)}</option>{/each}
                    </select>
                  {:else if r.kind === 'number'}
                    <input class="num t-14" type="number" aria-label={r.label} min={RANGE[r.key]?.[0]} max={RANGE[r.key]?.[1]} step={RANGE[r.key]?.[2]}
                      value={prefs[r.key]} onchange={(e) => setNumber(r, e.currentTarget)} />
                  {:else if r.kind === 'path'}
                    <div class="pathrow">
                      <span class="t-14" title={t('settings.folder_hint')}>{prefs.library ? baseName(prefs.library) : t('settings.no_folder')}</span>
                      <button class="btn quiet" onclick={chooseLibrary}>{t('settings.choose')}</button>
                    </div>
                  {:else}
                    <Field label={r.label} hideLabel bind:value={prefs[r.key]} oninput={() => dirty.add(r.key)} onchange={() => { dirty.delete(r.key); void save(r.key); }} />
                  {/if}
                </Row>
              </div>
            {/if}
          {/each}
          {#if cur.id === 'files'}
            <div><button class="btn quiet" onclick={restoreDefaults}>{t('settings.restore')}</button></div>
          {/if}
        {/if}
      </div>
    {/key}
  </div>
</div>

<Dialog bind:open={gate} title={t('settings.cmd_gate_title')}>
  <p>{t('settings.cmd_gate_body')}</p>
  <p class="cmd t-14">{prefs?.post_command ?? ''}</p>
  {#snippet actions()}
    <button class="btn quiet" onclick={() => (gate = false)}>{t('settings.cancel')}</button>
    <button class="btn primary" data-initial onclick={confirmCommand}>{t('settings.cmd_gate_ok')}</button>
  {/snippet}
</Dialog>

<style>
  .settings { display: grid; grid-template-columns: 168px minmax(0, 1fr); gap: 48px; padding-top: 24px; max-width: 1180px; }
  .areas { position: sticky; top: 24px; align-self: start; }
  .areas h1 { margin-bottom: 18px; }
  ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  ul button { width: 100%; text-align: left; height: 34px; padding: 0 10px; margin-left: -10px; border-radius: 8px; color: var(--nav); font-weight: 500; transition: color var(--t-1, 120ms); }
  ul button:hover, ul button.on { color: var(--ink); }
  .view { min-width: 0; display: flex; flex-direction: column; gap: 28px; padding-bottom: 48px; }
  header { display: flex; flex-direction: column; gap: 6px; padding-top: 52px; }
  header p { max-width: 60ch; }
  .note { color: var(--ink); background: var(--raised); border-radius: var(--r-pill); padding: 4px 12px; align-self: flex-start; }
  .rows { display: flex; flex-direction: column; gap: 16px; animation: enter var(--t-3, 320ms) var(--ease-out, ease); }
  @keyframes enter { from { opacity: 0; transform: translateY(8px); } }
  :global(:root[data-motion='still']) .rows { animation-name: fade; }
  @keyframes fade { from { opacity: 0; } }
  .jump { border-radius: 22px; scroll-margin: 24px; }
  .jump:global(.flash) { animation: flash 1.6s var(--ease-out, ease); }
  @keyframes flash { 0%, 40% { box-shadow: 0 0 0 2px var(--light); } 100% { box-shadow: 0 0 0 2px transparent; } }
  :global(:root[data-motion='still']) .jump:global(.flash) { animation-duration: 1.6s; animation-timing-function: steps(1); }
  .tags { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 2px 24px; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .chip { height: 28px; padding: 0 10px; border-radius: var(--r-pill); background: var(--raised); color: var(--ink-2); transition: color var(--t-1, 120ms), transform var(--t-1, 120ms) var(--ease-press, ease); }
  .chip:hover { color: var(--ink); }
  .chip:active { transform: scale(.96); }
  .preview { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 16px; align-items: baseline; margin-top: 6px; }
  .path, .cmd { overflow-wrap: anywhere; user-select: text; }
  .sel, .num { height: 36px; padding: 0 12px; border: 0; border-radius: var(--r-input); background: var(--raised); color: var(--ink); align-self: flex-start; max-width: 100%; }
  .num { width: 120px; font-variant-numeric: tabular-nums; }
  .sel:focus-visible, .num:focus-visible { outline: 2px solid var(--light); outline-offset: 0; }
  .pathrow { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-width: 0; }
  .pathrow span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .cmd { background: var(--raised); border-radius: 10px; padding: 8px 12px; color: var(--ink); }

  @container (max-width: 900px) {
    .settings { grid-template-columns: minmax(0, 1fr); gap: 20px; }
    .areas { position: static; }
    ul { flex-direction: row; flex-wrap: wrap; gap: 4px 2px; }
    ul button { width: auto; margin-left: 0; }
    header { padding-top: 4px; }
  }
</style>
