<script lang="ts">
  // The Queue of the Instance picked in the sidebar: what plays next, in
  // order, and who added it. With playback control it is reordered,
  // trimmed and cleared here; without, it is read-only. What plays now is
  // in the player bar, not here.
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import ChevronUpIcon from "@lucide/svelte/icons/chevron-up";
  import XIcon from "@lucide/svelte/icons/x";
  import { Button } from "$lib/components/ui/button/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import {
    clearQueue,
    moveInQueue,
    removeFromQueue,
    type Instance,
    type PlayingTrack,
  } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";

  let { instances }: { instances: Instances } = $props();

  let error = $state<string | null>(null);

  async function update(f: () => Promise<Instance>) {
    error = null;
    try {
      instances.replace(await f());
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  const trackName = (t: PlayingTrack) => (t.artist ? `${t.artist} – ${t.title}` : t.title);
  const items = (n: number) => (n === 1 ? "1 item" : `${n} items`);

  async function clearAll(i: Instance) {
    const yes = await confirmDialog?.ask({
      title: `Clear ${items(i.status.queue.length)} from the Queue?`,
      description: "What plays now plays on.",
      action: "Clear all",
    });
    if (yes) await update(async () => (await clearQueue(i.id)).instance);
  }

  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">
  {#if instances.selected}
    {@const i = instances.selected}
    {@const control = i.permissions.includes("playback.control")}
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-xl font-semibold">Queue</h1>
      {#if control}
        <Button
          size="sm"
          variant="outline"
          disabled={i.status.queue.length === 0}
          onclick={() => clearAll(i)}
        >
          Clear all
        </Button>
      {/if}
    </div>

    {#if error}
      <p class="text-sm text-destructive" role="alert">{error}</p>
    {/if}

    {#if i.status.queue.length === 0}
      <p class="text-muted-foreground">The Queue is empty. Add Tracks from the Library.</p>
    {:else}
      <ol class="grid gap-1 text-sm">
        {#each i.status.queue as it, n (it.id)}
          <li class="flex items-center gap-2">
            <span class="w-6 text-right text-muted-foreground tabular-nums">{n + 1}.</span>
            <span class="mr-auto">
              {trackName(it.track)}
              <span class="text-muted-foreground">· {it.by}</span>
            </span>
            {#if control}
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Move up"
                disabled={n === 0}
                onclick={() => update(() => moveInQueue(i.id, it.id, n))}
              >
                <ChevronUpIcon />
              </Button>
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Move down"
                disabled={n === i.status.queue.length - 1}
                onclick={() => update(() => moveInQueue(i.id, it.id, n + 2))}
              >
                <ChevronDownIcon />
              </Button>
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Remove from the Queue"
                onclick={() => update(() => removeFromQueue(i.id, it.id))}
              >
                <XIcon />
              </Button>
            {/if}
          </li>
        {/each}
      </ol>
    {/if}
  {:else}
    <h1 class="text-xl font-semibold">Queue</h1>
    <p class="text-muted-foreground">Select an Instance to see its Queue.</p>
  {/if}
</section>

<ConfirmDialog bind:this={confirmDialog} />
