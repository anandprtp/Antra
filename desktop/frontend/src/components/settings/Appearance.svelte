<script lang="ts">
  // Settings > Appearance: theme mode, motion tier, Artwork theme, font, sounds, custom colours. Everything here is an
  // app-only setting kept in localStorage (C6-R13), never in settings.json.
  import { themePref, setThemePref, type ThemePref } from '../../lib/theme';
  import { tier, getMotionPref, setMotionPref, type MotionPref } from '../../lib/motion';
  import { FONTS, fontPref, setFont } from '../../lib/fonts';
  import { artworkTheme, setArtworkTheme } from '../../lib/artworkTheme';
  import { SOUNDS, getSound, setSound, getSoundVol, setSoundVol, type SoundName } from '../../lib/palette';
  import { preview } from '../../lib/sfx';
  import { t } from '../../lib/i18n';
  import Row from './Row.svelte';
  import Segmented from './Segmented.svelte';
  import Switch from '../ui/Switch.svelte';
  import { THEME_KEY, MAX_LEN, COLOR_TOKENS, RADIUS_TOKENS, parseTheme, saveUserTheme, resetUserTheme, fileOf } from '../../lib/usertheme';

  let motion = $state<MotionPref>(getMotionPref());
  let sound = $state<SoundName>(getSound()), vol = $state(getSoundVol());
  let saved = $state({ theme: 0, motion: 0, art: 0, font: 0, sound: 0, colours: 0 });

  const readTheme = () => { try { return localStorage.getItem(THEME_KEY) || ''; } catch { return ''; } };
  let themeText = $state(readTheme());
  let themeErr = $state<string[]>([]);
  let themeFile = $state<HTMLInputElement>();
  function applyTheme() { themeErr = saveUserTheme(themeText); if (!themeErr.length) saved.colours++; }
  function resetTheme() { resetUserTheme(); themeText = ''; themeErr = []; saved.colours++; }
  async function importTheme(e: Event) {
    const f = (e.currentTarget as HTMLInputElement).files?.[0];
    (e.currentTarget as HTMLInputElement).value = '';
    if (!f) return;
    if (f.size > MAX_LEN) { themeErr = [t('palette.appearance.too_big', { max: MAX_LEN })]; return; }
    themeText = (await f.text()).trim();
    applyTheme();
  }
  function exportTheme() {
    const p = parseTheme(themeText);
    if (p.errors.length) { themeErr = p.errors; return; }
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([fileOf(p.decls)], { type: 'text/css' }));
    a.download = t('palette.appearance.file_name');
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }
  const A = (k: string) => t('palette.appearance.' + k);
</script>

<Row label={A('theme')} help={A('theme_help')} saved={saved.theme}>
  <Segmented label={A('theme')} value={$themePref}
    options={(['dark', 'light', 'system'] as const).map((id) => ({ id, label: A(id) }))}
    onchange={(id) => { setThemePref(id as ThemePref); saved.theme++; }} />
</Row>

<Row label={A('motion')} help={A('motion_' + motion)} saved={saved.motion}>
  <Segmented label={A('motion')} value={motion}
    options={(['auto', 'full', 'calm', 'still'] as const).map((id) => ({ id, label: A(id) }))}
    onchange={async (id) => { motion = id as MotionPref; await setMotionPref(motion); saved.motion++; }} />
  {#if motion === 'auto'}<p class="t-12 ink-3">{t('palette.appearance.motion_using', { tier: A($tier) })}</p>{/if}
</Row>

<Row label={A('artwork')} help={A('artwork_help')} saved={saved.art}>
  <Switch label={A('artwork_switch')} hint={A('artwork_hint')} checked={$artworkTheme} onchange={(v) => { setArtworkTheme(v); saved.art++; }} />
</Row>

<Row label={A('font')} help={A('font_help')} saved={saved.font}>
  <Segmented label={A('font')} value={$fontPref} options={FONTS.map((f) => ({ id: f.id, label: f.label }))}
    onchange={(id) => { setFont(id); saved.font++; }} />
</Row>

<Row label={A('sound')} help={A('sound_help')} saved={saved.sound}>
  <Segmented label={A('sound')} value={sound} options={SOUNDS.map((id) => ({ id, label: A('sound_' + id) }))}
    onchange={(id) => { sound = setSound(id); if (sound !== 'off') preview(sound, vol); saved.sound++; }} />
  <label class="vol t-14">
    <span>{A('volume')}</span>
    <input type="range" min="0" max="100" step="5" value={vol} aria-valuetext={t('palette.appearance.volume_value', { value: vol })}
      oninput={(e) => { vol = setSoundVol(Number(e.currentTarget.value)); }}
      onchange={() => { if (sound !== 'off') preview(sound, vol); saved.sound++; }} />
    <span class="ink-3">{t('palette.appearance.volume_value', { value: vol })}</span>
  </label>
  <div class="tacts"><button class="btn quiet" disabled={sound === 'off'} onclick={() => sound !== 'off' && preview(sound, vol)}>{A('volume_preview')}</button></div>
</Row>

<Row label={A('colours')} help={A('colours_help')} saved={saved.colours}>
  <textarea class="t-12" rows="6" bind:value={themeText} spellcheck="false" aria-label={A('colours_label')}
    placeholder={'--ground: #0b0b10;\n--ink-2: oklch(.8 .02 250);\n--r-cover-m: 4px;'}
    aria-invalid={themeErr.length ? 'true' : undefined} aria-describedby={themeErr.length ? 'theme-err' : undefined}></textarea>
  {#if themeErr.length}<ul id="theme-err" class="t-12 err" role="alert">{#each themeErr.slice(0, 4) as e}<li>{e}</li>{/each}</ul>{/if}
  <div class="tacts">
    <button class="btn" onclick={applyTheme}>{A('apply')}</button>
    <button class="btn quiet" onclick={() => themeFile?.click()}>{A('import')}</button>
    <button class="btn quiet" disabled={!themeText.trim()} onclick={exportTheme}>{A('export')}</button>
    <button class="btn quiet" disabled={!themeText.trim()} onclick={resetTheme}>{A('reset')}</button>
    <input bind:this={themeFile} type="file" accept=".css,text/css" hidden onchange={importTheme} />
  </div>
  <details class="t-12 ink-3"><summary>{A('tokens')}</summary><p class="toks">{[...COLOR_TOKENS, ...RADIUS_TOKENS].join('  ')}</p></details>
</Row>

<style>
  textarea { width: 100%; max-width: 480px; resize: vertical; border: 0; border-radius: var(--r-input); background: var(--raised); color: var(--ink); padding: 10px 12px; font-family: inherit; line-height: 1.5; }
  textarea:focus-visible { outline: 2px solid var(--light); outline-offset: 0; }
  textarea[aria-invalid='true'] { outline: 1px solid var(--negative); outline-offset: 0; }
  .err, .toks, textarea { font-variant-ligatures: none; } /* token names must read as typed */
  .err { color: var(--negative); margin: 0; padding-left: 16px; }
  .tacts { display: flex; gap: 8px; flex-wrap: wrap; }
  .vol { display: flex; align-items: center; gap: 12px; }
  .vol input { flex: 1; max-width: 240px; accent-color: var(--ink); }
  summary { cursor: pointer; }
  .toks { margin-top: 6px; word-spacing: 6px; user-select: text; }
</style>
