<script lang="ts">
  // Settings > About: version, whether FFmpeg was found, and the licences of what ships in the window.
  import { onMount } from 'svelte';
  import { t } from '../../lib/i18n';
  import { Version, FFmpegFound } from '../../lib/api';
  import Row from '../../components/settings/Row.svelte';
  import ImportPrompt from '../../components/import/ImportPrompt.svelte';
  import Switch from '../../components/ui/Switch.svelte';
  import { CATALOG } from '../../lib/settingsCatalog';
  import { update, aboutLine, checkNow } from '../../lib/update';

  // Settings holds a snapshot of settings.json and saves it whole: after an import it must re-read the file,
  // or its next save writes the old values back over the imported ones.
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  let { onimported = () => {}, prefs = null, saved = {}, set = () => {} }: { onimported?: () => void; prefs?: Record<string, any> | null; saved?: Record<string, number>; set?: (k: string, v: unknown) => void } = $props();
  const upRow = CATALOG.find((r) => r.key === 'check_updates')!;
  const line = $derived(aboutLine($update, Date.now()));
  const off = $derived($update?.state === 'off');
  const moving = $derived($update?.state === 'checking' || $update?.state === 'downloading');
  let importOpen = $state(false);

  let version = $state('');
  let ffmpeg = $state<boolean | null>(null);
  // Third item: the licence file bundled next to the font, shown inline (a link would navigate the webview away).
  const LICENCES: [string, string, string?][] = [
    ['Geist (typeface)', 'SIL Open Font License 1.1', '/fonts/OFL-Geist.txt'],
    ['Nunito (typeface)', 'SIL Open Font License 1.1', '/fonts/OFL-Nunito.txt'],
    ['OpenDyslexic (typeface)', 'CC BY 3.0, Abelardo Gonzalez; based on Bitstream Vera', '/fonts/LICENSE-OpenDyslexic.txt'],
    ['FFmpeg (audio build)', 'LGPL 2.1 or later; source: github.com/anandprtp/FFmpeg-Audio', '/licenses/THIRD-PARTY.txt'],
    ['FFmpeg licence text', 'GNU LGPL 2.1', '/licenses/FFmpeg-COPYING.LGPLv2.1'],
    ['LAME (inside FFmpeg)', 'LGPL 2', '/licenses/LAME-COPYING'],
    ['Opus (inside FFmpeg)', 'BSD 3-clause', '/licenses/Opus-COPYING'],
    ['Chromaprint fpcalc', 'LGPL 2.1 or later; source: github.com/acoustid/chromaprint', '/licenses/THIRD-PARTY.txt'],
    ['Lucide icons', 'ISC'],
    ['Wails', 'MIT'],
    ['Svelte', 'MIT'],
  ];
  let texts = $state<Record<string, string>>({});
  function loadText(file: string) {
    if (texts[file] !== undefined) return;
    texts[file] = '';
    fetch(file).then((r) => (r.ok ? r.text() : '')).then((s) => (texts[file] = s)).catch(() => {});
  }
  onMount(() => {
    Version().then((v) => (version = v)).catch(() => {});
    FFmpegFound().then((f) => (ffmpeg = f)).catch(() => {});
  });
</script>

<div data-key="version"><Row label={t('settings.version')}><p class="t-14 num">{version}</p></Row></div>
<div class="jump" data-key="check_updates">
  <Row label={t('update.row')} help={t('update.row_help')} saved={saved.check_updates}>
    {#if prefs && !off}<Switch label={prefs.check_updates ? t('settings.on') : t('settings.off')} name={upRow.label} checked={!!prefs.check_updates} onchange={(v) => set('check_updates', v)} />{/if}
    <p class="t-14 ink-2" role="status">{t(line.key, line.vars)}</p>
    {#if !off}<button class="btn imp" disabled={moving} onclick={() => void checkNow()}>{t('update.check_now')}</button>{/if}
  </Row>
</div>
<div data-key="ffmpeg">
  <Row label={t('settings.ffmpeg')} help={t('settings.ffmpeg_help')}>
    <p class="t-14">{ffmpeg === null ? '' : ffmpeg ? t('settings.ffmpeg_yes') : t('settings.ffmpeg_no')}</p>
  </Row>
</div>
<div data-key="import">
  <Row label={t('settings.import')} help={t('settings.import_help')}>
    <button class="btn imp" onclick={() => (importOpen = true)}>{t('settings.import_button')}</button>
  </Row>
</div>
<ImportPrompt bind:open={importOpen} ondone={onimported} />
<div data-key="licences">
  <Row label={t('settings.licences')}>
    <dl class="t-14">{#each LICENCES as [name, lic, file] (name)}<dt>{name}</dt><dd class="ink-2">{#if file}<details ontoggle={(e) => (e.currentTarget as HTMLDetailsElement).open && loadText(file)}><summary>{lic}</summary><pre class="t-12 lic">{texts[file] ?? ''}</pre></details>{:else}{lic}{/if}</dd>{/each}</dl>
  </Row>
</div>

<style>
  .num { font-variant-numeric: tabular-nums; }
  dl { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 6px 20px; margin: 0; }
  dd { margin: 0; min-width: 0; overflow-wrap: anywhere; }
  .imp { align-self: flex-start; }
  summary { cursor: pointer; }
  .lic { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 240px; overflow: auto; margin: 8px 0 0; }
</style>
