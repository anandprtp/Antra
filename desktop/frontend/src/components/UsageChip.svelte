<script lang="ts">
  import { usageText, resetText, type Status } from '../lib/account'

  let { status }: { status: Status } = $props()
</script>

<span class="chip" title={resetText(status.resetsAt)}>{usageText(status)}</span>

<style>
  .chip { display: inline-block; padding: var(--s1) var(--s3); border: 1px solid var(--border);
    border-radius: 999px; background: var(--surface); font-size: var(--fs-sm); color: var(--text-dim); }
</style>
