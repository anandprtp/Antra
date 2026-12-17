<script lang="ts">
  import { t } from '../../lib/i18n';
  // A compact auto-sync switch for a library row (role="switch"): the same look as ui/Switch, without its full-width label row.
  let { on, label, busy = false, disabled = false, onchange }: { on: boolean; label: string; busy?: boolean; disabled?: boolean; onchange: (v: boolean) => void } = $props();
</script>

<button class="tg" type="button" role="switch" aria-checked={on} aria-label={label} aria-busy={busy} disabled={busy || disabled} onclick={() => onchange(!on)}>
  <span class="t-12">{t('mylibrary.sync_short')}</span>
  <span class="track" aria-hidden="true"><span class="knob"></span></span>
</button>

<style>
  .tg { display: inline-flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px; border-radius: var(--r-pill); color: var(--ink-3); white-space: nowrap; }
  .tg:hover { color: var(--ink); background: var(--hover); }
  .tg[aria-checked='true'] { color: var(--ink); }
  .track { position: relative; width: 30px; height: 18px; border-radius: var(--r-pill); background: var(--control); transition: background-color var(--t-2, 200ms); }
  .knob { position: absolute; top: 3px; left: 3px; width: 12px; height: 12px; border-radius: 50%; background: var(--ink); transition: transform var(--t-3, 320ms) var(--ease-press, ease); }
  .tg[aria-checked='true'] .track { background: var(--invert-bg); }
  .tg[aria-checked='true'] .knob { transform: translateX(12px); background: var(--invert-ink); }
  .tg:disabled { opacity: .5; cursor: progress; }
  .tg:disabled:not([aria-busy='true']) { cursor: default; }
  :global(:root[data-motion='still']) .knob { transition: none; }
</style>
