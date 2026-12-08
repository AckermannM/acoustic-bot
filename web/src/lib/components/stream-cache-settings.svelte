<script lang="ts">
  // The Stream cache's limits, a Host setting: how long, and how much, it
  // keeps the audio of links played as Streams. Whichever hits first wins.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import { getStreamCache, saveStreamCache } from "$lib/api";

  let maxAgeDays = $state(7);
  let maxGB = $state(5);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state<string | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  getStreamCache().then((l) => {
    maxAgeDays = l.maxAgeDays;
    maxGB = l.maxGB;
    loaded = true;
  }, show);

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = null;
    try {
      const l = await saveStreamCache({ maxAgeDays, maxGB });
      maxAgeDays = l.maxAgeDays;
      maxGB = l.maxGB;
      toast.success("Stream cache limits saved");
    } catch (err) {
      show(err);
    } finally {
      busy = false;
    }
  }
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>Stream cache</Card.Title>
    <Card.Description>
      Links played as Streams keep their audio here, outside the Library, so that they play again, or are
      saved to the Library, without a new download. Live streams are never kept. Audio goes once it is
      unused for longer than the days below, or, oldest first, once the cache is larger than its size.
    </Card.Description>
  </Card.Header>
  <Card.Content>
    {#if error}
      <p class="mb-4 text-sm text-destructive" role="alert">{error}</p>
    {/if}
    <form class="grid gap-4 sm:grid-cols-2" onsubmit={save}>
      <div class="grid gap-2">
        <Label for="stream-cache-days">Keep for (days)</Label>
        <Input id="stream-cache-days" type="number" min={1} step={1} required bind:value={maxAgeDays} />
      </div>
      <div class="grid gap-2">
        <Label for="stream-cache-gb">Size (GB)</Label>
        <Input id="stream-cache-gb" type="number" min={0.1} step={0.1} required bind:value={maxGB} />
      </div>
      <div class="sm:col-span-2">
        <Button type="submit" disabled={busy || !loaded}>Save</Button>
      </div>
    </form>
  </Card.Content>
</Card.Root>
