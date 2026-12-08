<script lang="ts">
  // The Stream cache's limits, a Host setting: how long, and how much, it
  // keeps the audio of links played as Streams. Whichever hits first wins.
  import SettingsCard from "$lib/components/settings-card.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { getStreamCache, saveStreamCache } from "$lib/api";

  let maxAgeDays = $state(7);
  let maxGB = $state(5);
</script>

<SettingsCard
  title="Stream cache"
  saved="Stream cache limits saved"
  formClass="grid gap-4 sm:grid-cols-2"
  load={async () => ({ maxAgeDays, maxGB } = await getStreamCache())}
  save={async () => ({ maxAgeDays, maxGB } = await saveStreamCache({ maxAgeDays, maxGB }))}
>
  {#snippet description()}
    Links played as Streams keep their audio here, outside the Library, so that they play again, or are saved to
    the Library, without a new download. Live streams are never kept. Audio goes once it is unused for longer than
    the days below, or, oldest first, once the cache is larger than its size.
  {/snippet}
  {#snippet fields()}
    <div class="grid gap-2">
      <Label for="stream-cache-days">Keep for (days)</Label>
      <Input id="stream-cache-days" type="number" min={1} step={1} required bind:value={maxAgeDays} />
    </div>
    <div class="grid gap-2">
      <Label for="stream-cache-gb">Size (GB)</Label>
      <Input id="stream-cache-gb" type="number" min={0.1} step={0.1} required bind:value={maxGB} />
    </div>
  {/snippet}
</SettingsCard>
