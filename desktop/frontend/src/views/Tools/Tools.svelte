<script lang="ts">
  // Tools (route `tools`, id `analyzer|availability`): the audio analyzer and the album availability check.
  import { route, go } from '../../lib/route';
  import { t } from '../../lib/i18n';
  import Segmented from '../../components/settings/Segmented.svelte';
  import Analyzer from '../../components/analyzer/Analyzer.svelte';
  import Availability from '../../components/availability/Availability.svelte';

  const tab = $derived($route.id === 'availability' ? 'availability' : 'analyzer');
</script>

<div class="tools">
  <header>
    <h1 class="t-22">{t('tools.title')}</h1>
    <Segmented label={t('tools.switch')} value={tab} options={[{ id: 'analyzer', label: t('tools.tab_analyzer') }, { id: 'availability', label: t('tools.tab_availability') }]}
      onchange={(id) => go('tools', id)} />
  </header>
  {#key tab}
    <div class="pane">{#if tab === 'availability'}<Availability />{:else}<Analyzer />{/if}</div>
  {/key}
</div>

<style>
  .tools { display: flex; flex-direction: column; gap: 24px; padding: 24px 0 48px; max-width: 1240px; }
  header { display: flex; align-items: center; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
  .pane { animation: enter var(--t-3, 320ms) var(--ease-out, ease); }
  @keyframes enter { from { opacity: 0; transform: translateY(8px); } }
  :global(:root[data-motion='still']) .pane { animation-name: fade; }
  @keyframes fade { from { opacity: 0; } }
  @media (prefers-reduced-motion: reduce) { .pane { animation-name: fade; } }
</style>
