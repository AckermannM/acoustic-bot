<script lang="ts">
  // The Library: its Tracks, uploading more, and playing and queueing them
  // on the Instance picked in the sidebar. Audio never plays or downloads
  // in the browser: it leaves the Host only into voice channels.
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import PlayIcon from "@lucide/svelte/icons/play";
  import { toast } from "svelte-sonner";
  import { formatTime } from "$lib/utils";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import * as Tooltip from "$lib/components/ui/tooltip/index.js";
  import {
    connectInstance,
    enqueue,
    enqueueFront,
    listTracks,
    playOnInstance,
    uploadTracks,
    type Instance,
    type Track,
  } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";

  let {
    permissions,
    userId,
    instances,
  }: { permissions: string[]; userId: number; instances: Instances } = $props();
  const can = (p: string) => permissions.includes(p);

  let tracks = $state<Track[]>([]);
  let error = $state<string | null>(null);
  let uploading = $state(false);
  let input = $state<HTMLInputElement | null>(null);
  let chosen = $state<FileList | null>(null);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
  const show = (e: unknown) => (error = message(e));

  async function refresh() {
    try {
      tracks = await listTracks();
    } catch (e) {
      show(e);
    }
  }
  refresh();

  async function upload(e: SubmitEvent) {
    e.preventDefault();
    if (!chosen?.length) return;
    error = null;
    uploading = true;
    try {
      await uploadTracks(chosen);
      if (input) input.value = "";
      chosen = null;
    } catch (e) {
      show(e);
    } finally {
      uploading = false;
    }
    await refresh();
  }

  // What a row can do with its Track on the picked Instance, each with the
  // Permission it needs there.
  type Action = "play" | "next" | "add";
  const actions: Record<Action, { label: string; needs: string }> = {
    play: { label: "Play now", needs: "playback.control" },
    next: { label: "Play next", needs: "queue.add_front" },
    add: { label: "Add to Queue", needs: "queue.add" },
  };

  const target = $derived(instances.selected);
  // Without an Instance, Host-wide Permissions say which actions to show.
  const offered = $derived(
    (["play", "next", "add"] as const).filter((a) =>
      (target?.permissions ?? permissions).includes(actions[a].needs),
    ),
  );
  // What double-click, Enter and ▶ do.
  const main = $derived<Action | null>(
    offered.includes("play") ? "play" : offered.includes("add") ? "add" : null,
  );
  const ready = $derived(target?.status.state === "connected");

  /** What the toast says once the Host has done a on i, then answered with after. */
  function done(a: Action, i: Instance, t: Track, after: Instance) {
    if (a !== "play") {
      // The new item is the one of the User's for t that wasn't queued
      // before; with none, the Instance was idle and plays t at once.
      const before = new Set(i.status.queue.map((it) => it.id));
      const at = after.status.queue.findIndex(
        (it) => !before.has(it.id) && it.addedBy === userId && it.track.id === t.id,
      );
      if (at >= 0) return `Added to ${after.name}'s Queue at position ${at + 1}`;
    }
    return `Playing on ${after.name}`;
  }

  async function run(a: Action, t: Track) {
    const i = target;
    if (!i || !ready) return;
    const call = { play: playOnInstance, next: enqueueFront, add: enqueue }[a];
    try {
      const after = await call(i.id, t.id);
      instances.replace(after);
      toast.success(done(a, i, t, after), { description: t.title });
    } catch (e) {
      toast.error(message(e));
    }
  }

  async function connect(i: Instance) {
    try {
      instances.replace(await connectInstance(i.id));
    } catch (e) {
      toast.error(message(e));
    }
  }

  function onRowKey(e: KeyboardEvent, t: Track) {
    if (e.key !== "Enter" || e.target !== e.currentTarget || !main) return;
    e.preventDefault();
    run(main, t);
  }

  // ▶ and ⋯ show on hover and focus, and always on touch screens.
  const reveal =
    "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100 pointer-coarse:opacity-100";
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Library</h1>

  {#if offered.length > 0 && instances.list && !ready}
    <div class="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2 text-sm" role="status">
      {#if !target}
        <span class="text-muted-foreground">There's no Instance to play on yet.</span>
      {:else if target.status.state === "disconnected"}
        <span class="text-muted-foreground">{target.name} isn't connected.</span>
        {#if target.permissions.includes("instance.connect")}
          <Button size="sm" onclick={() => connect(target)}>Connect</Button>
        {/if}
      {:else}
        <span class="text-muted-foreground">{target.name} is connecting…</span>
      {/if}
    </div>
  {/if}

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if can("library.add")}
    <Card.Root>
      <Card.Content>
        <form class="flex flex-wrap items-end gap-2" onsubmit={upload}>
          <label class="grid gap-1 text-sm">
            Audio files
            <input
              bind:this={input}
              bind:files={chosen}
              class="text-sm file:mr-2 file:rounded-md file:border file:bg-background file:px-2 file:py-1"
              type="file"
              accept="audio/*"
              multiple
            />
          </label>
          <Button type="submit" size="sm" disabled={uploading || !chosen?.length}>
            {uploading ? "Uploading…" : "Upload"}
          </Button>
        </form>
      </Card.Content>
    </Card.Root>
  {/if}

  {#if tracks.length === 0}
    <p class="text-muted-foreground">No Tracks yet.</p>
  {:else}
    {@const actionable = offered.length > 0}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="text-left text-muted-foreground">
          <tr>
            {#if main}
              <th class="w-8 py-1"><span class="sr-only">{actions[main].label}</span></th>
            {/if}
            <th class="py-1 pr-4 font-normal">Title</th>
            <th class="py-1 pr-4 font-normal">Artist</th>
            <th class="py-1 pr-4 font-normal">Album</th>
            <th class="py-1 pr-4 text-right font-normal">Length</th>
            <th class="py-1 text-right font-normal">Plays</th>
            {#if actionable}
              <th class="w-8 py-1"><span class="sr-only">More</span></th>
            {/if}
          </tr>
        </thead>
        <tbody>
          {#each tracks as t (t.id)}
            <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
            <tr
              class={[
                "group border-t",
                actionable &&
                  "outline-none select-none hover:bg-muted/50 focus-visible:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset",
              ]}
              tabindex={actionable ? 0 : undefined}
              ondblclick={main ? () => run(main, t) : undefined}
              onkeydown={actionable ? (e) => onRowKey(e, t) : undefined}
            >
              {#if main}
                <td class="py-1">
                  <Tooltip.Root>
                    <Tooltip.Trigger>
                      {#snippet child({ props })}
                        <Button
                          {...props}
                          size="icon-xs"
                          variant="ghost"
                          class={reveal}
                          aria-label="{actions[main].label}: {t.title}"
                          disabled={!ready}
                          onclick={() => run(main, t)}
                        >
                          <PlayIcon />
                        </Button>
                      {/snippet}
                    </Tooltip.Trigger>
                    <Tooltip.Content>{actions[main].label}</Tooltip.Content>
                  </Tooltip.Root>
                </td>
              {/if}
              <td class="py-1 pr-4">{t.title}</td>
              <td class="py-1 pr-4">{t.artist}</td>
              <td class="py-1 pr-4">{t.album}</td>
              <td class="py-1 pr-4 text-right tabular-nums">{t.durationMs ? formatTime(t.durationMs) : ""}</td>
              <td class="py-1 text-right tabular-nums">{t.playCount}</td>
              {#if actionable}
                <td class="py-1 pl-2">
                  <DropdownMenu.Root>
                    <DropdownMenu.Trigger>
                      {#snippet child({ props })}
                        <Button
                          {...props}
                          size="icon-xs"
                          variant="ghost"
                          class={reveal}
                          aria-label="More for {t.title}"
                          disabled={!ready}
                        >
                          <EllipsisIcon />
                        </Button>
                      {/snippet}
                    </DropdownMenu.Trigger>
                    <DropdownMenu.Content align="end">
                      {#each offered as a (a)}
                        <DropdownMenu.Item onSelect={() => run(a, t)}>
                          {actions[a].label}
                        </DropdownMenu.Item>
                      {/each}
                    </DropdownMenu.Content>
                  </DropdownMenu.Root>
                </td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>
