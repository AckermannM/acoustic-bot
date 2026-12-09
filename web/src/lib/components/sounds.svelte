<script lang="ts">
  // The Sounds on the Host: short clips for the soundboard, by name, with
  // their length, own volume and who added them. Kept current through the
  // Host's live events. With play a Sound on the Instance picked in the
  // sidebar, each plays there.
  import PlayIcon from "@lucide/svelte/icons/play";
  import { Button } from "$lib/components/ui/button/index.js";
  import { listSounds, playSound, type Sound } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";
  import { onSoundsChange } from "$lib/sound-events";
  import { formatTime } from "$lib/utils";

  let { instances }: { instances: Instances } = $props();

  let sounds = $state<Sound[] | null>(null);
  let error = $state<string | null>(null);

  // The Instance a Play button plays on, if the User may play a Sound there.
  const target = $derived(instances.selected?.permissions.includes("sounds.play") ? instances.selected : null);

  async function play(s: Sound) {
    if (!target) return;
    error = null;
    try {
      instances.replace(await playSound(s.id, target.id));
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function refresh() {
    try {
      sounds = await listSounds();
      error = null;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  refresh();
  $effect(() => onSoundsChange(refresh));
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Sounds</h1>
  {#if error}
    <p class="text-destructive" role="alert">{error}</p>
  {/if}
  {#if sounds === null}
    {#if !error}<p class="text-muted-foreground">Loading…</p>{/if}
  {:else if sounds.length === 0}
    <p class="text-muted-foreground">There are no Sounds yet.</p>
  {:else}
    <table class="w-full text-sm">
      <thead class="text-left text-muted-foreground">
        <tr>
          {#if target}<th class="w-0 py-1 pr-2"><span class="sr-only">Play</span></th>{/if}
          <th class="py-1 pr-4 font-medium">Name</th>
          <th class="py-1 pr-4 text-right font-medium">Length</th>
          <th class="py-1 pr-4 text-right font-medium">Volume</th>
          <th class="py-1 pr-4 font-medium">Added by</th>
        </tr>
      </thead>
      <tbody>
        {#each sounds as s (s.id)}
          <tr class="border-t">
            {#if target}
              <td class="py-1 pr-2">
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Play ${s.name} on ${target.name}`}
                  title={target.status.state === "disconnected" ? `${target.name} isn't connected` : `Play on ${target.name}`}
                  disabled={target.status.state === "disconnected"}
                  onclick={() => play(s)}
                >
                  <PlayIcon />
                </Button>
              </td>
            {/if}
            <td class="py-1 pr-4">{s.name}</td>
            <td class="py-1 pr-4 text-right tabular-nums">{formatTime(s.durationMs)}</td>
            <td class="py-1 pr-4 text-right tabular-nums">{s.volume === null ? "Default" : `${s.volume} %`}</td>
            <td class="py-1 pr-4 text-muted-foreground">{s.addedBy?.username ?? "—"}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</section>
