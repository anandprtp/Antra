<script lang="ts">
  // Antra Next icon (design-spec section 5): 24px grid, stroke 1.7, round caps and joins,
  // currentColor. Default 20px; size="s" is the 16px inline size. Decorative by default
  // (aria-hidden); pass `label` when the icon alone carries meaning.
  import { ICONS, type IconName } from '../../lib/icons';

  let { name, size = 20, label = '', strokeWidth = 1.7, class: cls = '' }:
    { name: IconName; size?: number | 's'; label?: string; strokeWidth?: number; class?: string } = $props();

  const px = $derived(size === 's' ? 16 : size);
</script>

<!-- ICONS values are validated shape markup generated into lib/icons.ts (see its header). -->
<svg
  class="icon {cls}"
  width={px}
  height={px}
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width={strokeWidth}
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden={label ? undefined : 'true'}
  role={label ? 'img' : undefined}
  aria-label={label || undefined}
  focusable="false"
>{@html ICONS[name]}</svg>

<style>
  .icon { display: inline-block; flex: none; vertical-align: middle; }
</style>
