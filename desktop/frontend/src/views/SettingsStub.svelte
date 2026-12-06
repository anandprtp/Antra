<script lang="ts">
  // Placeholder for the Settings view (Task 7 replaces it in place); the area is the route id.
  import { t } from '../lib/i18n';
  let { onsignout = () => {} }: { onsignout?: () => void } = $props();
</script>

<p class="t-14 ink-3">Settings arrive here. <button class="btn quiet" onclick={onsignout}>{t('shell.signout')}</button></p>
