<script lang="ts">
  // Settings > Appearance: theme mode, the named colour themes, motion tier, Artwork theme, font, sounds, custom colours. Everything here is an
  // app-only setting kept in localStorage (C6-R13), never in settings.json.
  import { themePref, setThemePref, THEMES, type ThemePref } from '../../lib/theme';
  import Icon from '../ui/Icon.svelte';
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

  // the colour-theme tiles: one radiogroup, one Tab stop (the chosen tile, else the first), arrows move and choose
  let tiles = $state<HTMLDivElement>();
  const pick = (id: ThemePref) => { setThemePref(id); saved.theme++; };
  const anyNamed = $derived(THEMES.some((x) => x.id === $themePref));
  function tileKey(e: KeyboardEvent, i: number) {
    const n = THEMES.length;
    const to = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? (i + 1) % n : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? (i - 1 + n) % n
      : e.key === 'Home' ? 0 : e.key === 'End' ? n - 1 : -1;
    if (to < 0) return;
    e.preventDefault();
    pick(THEMES[to].id);
    tiles?.querySelectorAll<HTMLElement>('[role=radio]')[to]?.focus();
  }
</script>

<Row label={A('theme')} help={A('theme_help')} saved={saved.theme}>
  <Segmented label={A('theme')} value={$themePref}
    options={(['dark', 'light', 'system'] as const).map((id) => ({ id, label: A(id) }))}
    onchange={(id) => pick(id as ThemePref)} />
</Row>

<Row label={A('themes')} help={A('themes_help')} saved={saved.theme}>
  <div bind:this={tiles} class="tiles" role="radiogroup" aria-label={A('themes')}>
    {#each THEMES as th, i (th.id)}
      {@const on = $themePref === th.id}
      <button type="button" role="radio" class="tile" aria-checked={on} tabindex={on || (i === 0 && !anyNamed) ? 0 : -1}
        onclick={() => pick(th.id)} onkeydown={(e) => tileKey(e, i)}>
        <span class="frame"><span class="sw" data-swatch={th.id} data-scheme={th.scheme} aria-hidden="true">
          <span class="sw-side"><i></i><i></i><i></i></span>
          <span class="sw-main">
            <span class="sw-aa">Aa</span>
            <span class="sw-line"></span><span class="sw-line short"></span>
            <span class="sw-row"><span class="sw-pill"></span><span class="sw-dot"></span></span>
          </span>
          {#if on}<span class="sw-check"><Icon name="check" size={12} /></span>{/if}
        </span></span>
        <span class="name t-14">{th.label}</span>
        <span class="t-12 ink-3 scheme">{A(th.scheme)}</span>
      </button>
    {/each}
  </div>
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

  /* colour-theme tiles: a small window of each theme, drawn with its own tokens ([data-swatch] in styles/themes.css) */
  .tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(112px, 1fr)); gap: 12px; max-width: 600px; }
  .tile { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 3px 3px 6px; margin: -3px; border-radius: 16px; text-align: left; transition: background-color var(--t-1, 120ms); }
  .tile:hover { background: var(--hover); }
  .tile:focus-visible { outline-offset: 0; border-radius: 16px; }
  .name { margin-top: 4px; padding-left: 3px; font-weight: 500; color: var(--ink); }
  .scheme { padding-left: 3px; }
  .sw {
    position: relative; display: grid; grid-template-columns: 26% 1fr; width: 100%; height: 68px; overflow: hidden;
    border-radius: 12px; background: var(--ground); box-shadow: inset 0 0 0 1px color-mix(in oklab, var(--ink) 12%, transparent);
  }
  /* the chosen ring is the page's ink, so it sits on a frame outside the tile's own tokens */
  .frame { display: block; width: 100%; padding: 3px; border-radius: 15px; transition: box-shadow var(--t-2, 200ms); }
  .tile[aria-checked='true'] .frame { box-shadow: inset 0 0 0 2px var(--ink); }
  .sw-side { display: flex; flex-direction: column; gap: 5px; padding: 10px 7px; background: var(--surface); }
  .sw-side i { display: block; height: 3px; border-radius: 2px; background: var(--nav); opacity: .55; }
  .sw-side i:first-child { background: var(--ink); opacity: 1; width: 70%; }
  .sw-main { display: flex; flex-direction: column; gap: 5px; padding: 8px 10px; min-width: 0; }
  .sw-aa { color: var(--ink); font-size: 15px; line-height: 18px; font-weight: 600; letter-spacing: -0.01em; }
  .sw-line { height: 3px; border-radius: 2px; background: var(--ink-3); width: 80%; }
  .sw-line.short { width: 52%; background: var(--raised); }
  .sw-row { display: flex; align-items: center; gap: 6px; margin-top: auto; }
  .sw-pill { width: 30px; height: 11px; border-radius: 999px; background: var(--invert-bg); }
  .sw-dot { width: 9px; height: 9px; border-radius: 50%; background: var(--light); }
  .sw-check { position: absolute; top: 6px; right: 6px; display: grid; place-items: center; width: 18px; height: 18px; border-radius: 50%; background: var(--invert-bg); color: var(--invert-ink); }
</style>
