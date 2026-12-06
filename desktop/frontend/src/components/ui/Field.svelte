<script lang="ts">
  // Text field: a visible label (or a screen-reader one when the row already names it), a one-line hint, and an
  // error read out with the field (aria-describedby + aria-invalid). Secrets: type="password", never autocompleted
  // or spell-checked. `after` renders beside the input (a Choose… or Sign in button).
  import type { Snippet } from 'svelte';

  let {
    value = $bindable(''), input = $bindable(), label, hideLabel = false, type = 'text', placeholder = '', hint = '', error = '',
    id, disabled = false, onchange, oninput, after,
  }: {
    value?: string; input?: HTMLInputElement; label: string; hideLabel?: boolean; type?: 'text' | 'password' | 'email'; placeholder?: string;
    hint?: string; error?: string; id?: string; disabled?: boolean; onchange?: (v: string) => void; oninput?: (e: Event) => void; after?: Snippet;
  } = $props();
  const uid = $props.id();
  const fid = $derived(id ?? uid);
</script>

<div class="field">
  <label class="lab t-12" class:sr-only={hideLabel} for={fid}>{label}</label>
  <div class="line">
    <input
      id={fid} {type} {placeholder} {disabled} bind:value bind:this={input}
      class="t-14" autocomplete="off" spellcheck="false" autocapitalize="off"
      aria-invalid={error ? 'true' : undefined}
      aria-describedby={error || hint ? `${fid}-d` : undefined}
      onchange={() => onchange?.(value)} {oninput}
    />
    {@render after?.()}
  </div>
  {#if error}<p id="{fid}-d" class="msg err t-12" role="alert">{error}</p>
  {:else if hint}<p id="{fid}-d" class="msg t-12">{hint}</p>{/if}
</div>

<style>
  .field { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .lab { color: var(--ink-2); }
  .line { display: flex; gap: 8px; align-items: center; min-width: 0; }
  input {
    flex: 1; min-width: 0; height: 36px; padding: 0 12px; border: 0; border-radius: var(--r-input);
    background: var(--raised); color: var(--ink);
  }
  input::placeholder { color: var(--ink-3); }
  input:focus-visible { outline: 2px solid var(--light); outline-offset: 0; }
  input[aria-invalid='true'] { outline: 1px solid var(--negative); outline-offset: 0; }
  input:disabled { opacity: .5; }
  .msg { color: var(--ink-3); max-width: 64ch; }
  .err { color: var(--negative); }
</style>
