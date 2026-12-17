<script lang="ts">
  // The facts of one analysed file, in three short groups. The verdict sits above them in the Analyzer.
  import { facts, type Report } from '../../lib/analyzer';
  import { t } from '../../lib/i18n';
  let { report }: { report: Report } = $props();
  const rows = $derived(facts(report));
  const groups = ['format', 'level', 'spectrum'] as const;
</script>

<div class="facts">
  {#each groups as g (g)}
    <section aria-labelledby="g-{g}">
      <h3 id="g-{g}" class="t-12 ink-3">{t('tools.analyzer.g_' + g)}</h3>
      <dl>
        {#each rows.filter((r) => r.group === g) as r (r.key)}
          <div class:wide={r.key === 'format' || r.key === 'duration'}><dt class="t-12 ink-3">{r.label}</dt><dd class="t-14 num">{r.value}</dd></div>
        {/each}
      </dl>
    </section>
  {/each}
</div>

<style>
  .facts { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
  section { background: var(--surface); border-radius: 14px; padding: 14px 16px 16px; min-width: 0; }
  h3 { font-weight: 500; margin-bottom: 10px; }
  dl { margin: 0; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px 16px; }
  dl div { min-width: 0; }
  dl div.wide { grid-column: 1 / -1; }
  dt { margin-bottom: 2px; }
  dd { margin: 0; color: var(--ink); font-weight: 500; overflow-wrap: anywhere; }
  @container (max-width: 900px) { .facts { grid-template-columns: minmax(0, 1fr); } }
</style>
