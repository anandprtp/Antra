<script lang="ts">
  // the route mounts this file (App.svelte imports the Stubs); keyed so another artist reloads
  import Artist from './Artist.svelte';
  import { route } from '../../lib/route';
</script>
{#key $route.id}<Artist id={$route.id} />{/key}
