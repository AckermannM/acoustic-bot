<script lang="ts">
  // The open folder's Stations, below its folders and Tracks: each with its
  // name, its link and who added it, ▶ to play it now and a menu of the
  // rest. Stations play live, so they have no length. Tab reaches the rows,
  // ↑/↓ and Home/End move between them, and Enter or a double-click plays
  // one while the Instance is connected (not on ▶ or ⋯): see RowActivation.
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import PlayIcon from "@lucide/svelte/icons/play";
  import RadioIcon from "@lucide/svelte/icons/radio";
  import type { Snippet } from "svelte";
  import type { Station } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import { RowActivation } from "$lib/row-activation.svelte";

  let {
    stations,
    connected,
    onPlay,
    menu,
  }: {
    stations: Station[];
    /** Whether the picked Instance is connected, so ▶ can play. */
    connected: boolean;
    /** Plays a Station now; null without the Permission. */
    onPlay: ((s: Station) => void) | null;
    /** A Station's menu items, or null when there is nothing to do. */
    menu: Snippet<[Station, typeof DropdownMenu.Item, typeof DropdownMenu.Separator]> | null;
  } = $props();

  const rows = new RowActivation({
    count: () => stations.length,
    action: (i) => (connected && onPlay ? () => onPlay(stations[i]) : null),
  });
</script>

<div class="relative overflow-x-auto">
  <table class="w-full text-sm [&_tr>:first-child]:pl-2 [&_tr>:last-child]:pr-2">
    <caption class="pb-1 text-left text-sm font-medium">Stations</caption>
    <thead class="text-left text-muted-foreground">
      <tr>
        {#if onPlay}
          <th class="w-10 py-1 pr-2"><span class="sr-only">Play now</span></th>
        {/if}
        <th class="w-10 py-1"><span class="sr-only">Icon</span></th>
        <th class="py-1 pr-4 font-normal">Name</th>
        <th class="py-1 pr-4 font-normal">Link</th>
        <th class="py-1 pr-4 font-normal">Added by</th>
        {#if menu}
          <th class="w-8 py-1"><span class="sr-only">More</span></th>
        {/if}
      </tr>
    </thead>
    <tbody>
      {#each stations as s, i (s.id)}
        <tr
          class="group h-10 border-t outline-none hover:bg-muted/50 focus-visible:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
          {...rows.row(i)}
        >
          {#if onPlay}
            <td class="py-1 pr-2">
              <Button size="icon-xs" variant="ghost" disabled={!connected} aria-label={`Play ${s.name} now`} onclick={() => onPlay(s)}>
                <PlayIcon />
              </Button>
            </td>
          {/if}
          <td class="py-1 pr-2">
            <div class="grid size-8 place-items-center rounded bg-muted text-muted-foreground">
              <RadioIcon class="size-4" />
            </div>
          </td>
          <td class="py-1 pr-4 font-medium">{s.name}</td>
          <td class="max-w-64 truncate py-1 pr-4 text-muted-foreground" title={s.url}>{s.url}</td>
          <td class="py-1 pr-4 text-muted-foreground">{s.addedBy?.username ?? ""}</td>
          {#if menu}
            <td class="py-1 pl-2">
              <DropdownMenu.Root>
                <DropdownMenu.Trigger>
                  {#snippet child({ props })}
                    <Button {...props} size="icon-xs" variant="ghost" aria-label={`More for ${s.name}`}>
                      <EllipsisIcon />
                    </Button>
                  {/snippet}
                </DropdownMenu.Trigger>
                <DropdownMenu.Content align="end" class="min-w-44">
                  {@render menu(s, DropdownMenu.Item, DropdownMenu.Separator)}
                </DropdownMenu.Content>
              </DropdownMenu.Root>
            </td>
          {/if}
        </tr>
      {/each}
    </tbody>
  </table>
</div>
