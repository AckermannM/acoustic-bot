<script lang="ts">
  // The player for the Instance picked in the header: what it plays, the
  // timeline, and, with playback control, its controls and volume.
  import SkipForwardIcon from "@lucide/svelte/icons/skip-forward";
  import SquareIcon from "@lucide/svelte/icons/square";
  import Volume2Icon from "@lucide/svelte/icons/volume-2";
  import { Button } from "$lib/components/ui/button/index.js";
  import Timeline from "$lib/components/timeline.svelte";
  import { nextOnInstance, setInstanceVolume, stopInstance, type Instance } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";

  let { instances }: { instances: Instances } = $props();

  let error = $state<string | null>(null);

  async function act(f: () => Promise<Instance>) {
    error = null;
    try {
      instances.replace(await f());
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
</script>

{#if instances.selected}
  {@const i = instances.selected}
  {@const st = i.status}
  {@const control = i.permissions.includes("playback.control") && st.state !== "disconnected"}
  <div class="grid items-center gap-x-6 gap-y-2 sm:grid-cols-[1fr_2fr_1fr]">
    <div class="min-w-0 text-sm">
      {#if st.playing}
        <p class="truncate font-medium">{st.playing.title}</p>
        <p class="truncate text-muted-foreground">
          {st.playing.artist}{st.state === "reconnecting" ? " · paused while reconnecting" : ""}
        </p>
      {:else}
        <p class="text-muted-foreground">
          {st.state === "disconnected" ? `${i.name} isn't connected` : "Nothing playing"}
        </p>
      {/if}
    </div>

    <div class="grid justify-items-center gap-1">
      {#if control}
        <div class="flex items-center gap-1">
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Stop"
            disabled={!st.playing}
            onclick={() => act(() => stopInstance(i.id))}
          >
            <SquareIcon />
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Next"
            disabled={!st.playing && st.queue.length === 0}
            onclick={() => act(() => nextOnInstance(i.id))}
          >
            <SkipForwardIcon />
          </Button>
        </div>
      {/if}
      <Timeline status={st} />
      {#if error}
        <p class="text-xs text-destructive" role="alert">{error}</p>
      {/if}
    </div>

    <div class="flex items-center gap-2 sm:justify-end">
      {#if control}
        <Volume2Icon class="size-4 text-muted-foreground" aria-hidden="true" />
        <input
          class="w-28"
          type="range"
          min="0"
          max="100"
          aria-label="Volume"
          value={i.volume}
          onchange={(e) => act(() => setInstanceVolume(i.id, Number(e.currentTarget.value)))}
        />
        <span class="w-10 text-xs text-muted-foreground tabular-nums">{i.volume} %</span>
      {/if}
    </div>
  </div>
{/if}
