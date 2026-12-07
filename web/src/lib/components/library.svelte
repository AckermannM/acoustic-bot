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
  import * as ContextMenu from "$lib/components/ui/context-menu/index.js";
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
  // Permission it needs there, in menu order.
  type Action = {
    label: string;
    needs: string;
    call: (instance: number, track: number) => Promise<Instance>;
    /** Whether the Track joins the Queue rather than replacing what plays. */
    queues: boolean;
  };
  const playNow: Action = {
    label: "Play now",
    needs: "playback.control",
    call: playOnInstance,
    queues: false,
  };
  const playNext: Action = {
    label: "Play next",
    needs: "queue.add_front",
    call: enqueueFront,
    queues: true,
  };
  const addToQueue: Action = { label: "Add to Queue", needs: "queue.add", call: enqueue, queues: true };

  const target = $derived(instances.selected);
  // Without an Instance, Host-wide Permissions say which actions to show.
  const offered = $derived(
    [playNow, playNext, addToQueue].filter((a) =>
      (target?.permissions ?? permissions).includes(a.needs),
    ),
  );
  // What double-click, Enter and ▶ do.
  const primary = $derived(
    offered.includes(playNow) ? playNow : offered.includes(addToQueue) ? addToQueue : null,
  );
  const connected = $derived(target?.status.state === "connected");

  const trackName = (t: Track) => (t.artist ? `${t.artist} – ${t.title}` : t.title);

  /**
   * What the toast says once the Host has done a with t on before,
   * answering with after.
   */
  function confirmation(a: Action, t: Track, before: Instance, after: Instance) {
    if (a.queues) {
      // The item just added is the User's for t that wasn't queued before,
      // the newest of them if they added t again meanwhile: Queue item IDs
      // only grow. With none, the Instance was idle and plays t at once.
      const old = new Set(before.status.queue.map((it) => it.id));
      const q = after.status.queue;
      let at = -1;
      q.forEach((it, n) => {
        const mine = !old.has(it.id) && it.addedBy === userId && it.track.id === t.id;
        if (mine && (at < 0 || it.id > q[at].id)) at = n;
      });
      if (at >= 0) return `Added to ${after.name}'s Queue at position ${at + 1}`;
    }
    return `Playing on ${after.name}`;
  }

  async function run(a: Action, t: Track) {
    const i = target;
    if (!i || !connected) return;
    try {
      const after = await a.call(i.id, t.id);
      instances.replace(after);
      toast.success(confirmation(a, t, i, after), { description: trackName(t) });
    } catch (e) {
      toast.error(message(e));
    }
  }

  // Rows can't be selected, as right-click opens their menu: it copies
  // the title instead.
  async function copyTitle(t: Track) {
    try {
      await navigator.clipboard.writeText(t.title);
      toast.success("Title copied", { description: t.title });
    } catch {
      toast.error("The browser didn't allow copying here");
    }
  }

  async function connect(i: Instance) {
    try {
      instances.replace(await connectInstance(i.id));
    } catch (e) {
      toast.error(message(e));
    }
  }

  // The row's own Enter and double-click, not those of its ▶ and ⋯, nor a
  // held key's repeats.
  function onRowKey(e: KeyboardEvent, t: Track) {
    if (e.key !== "Enter" || e.repeat || e.target !== e.currentTarget || !primary) return;
    e.preventDefault();
    run(primary, t);
  }

  function onRowDoubleClick(e: MouseEvent, t: Track) {
    if (!primary || (e.target as Element).closest("button")) return;
    run(primary, t);
  }

  // ▶ and ⋯ show on hover and focus, and always on touch screens.
  const reveal =
    "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100 group-data-[state=open]:opacity-100 pointer-coarse:opacity-100";
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Library</h1>

  {#if offered.length > 0 && instances.list && !connected}
    <div class="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2 text-sm" role="status">
      {#if !target}
        <span class="text-muted-foreground">There's no Instance to play on yet.</span>
      {:else if target.status.state === "disconnected"}
        <span class="text-muted-foreground">{target.name} isn't connected.</span>
        {#if target.permissions.includes("instance.connect")}
          <Button size="sm" onclick={() => connect(target)}>Connect</Button>
        {/if}
      {:else}
        <span class="text-muted-foreground">{target.name} is {target.status.state}…</span>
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
            {#if primary}
              <th class="w-8 py-1"><span class="sr-only">{primary.label}</span></th>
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
            <ContextMenu.Root>
              <ContextMenu.Trigger
                class={[
                  "group border-t",
                  actionable &&
                    "outline-none hover:bg-muted/50 focus-visible:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset data-[state=open]:bg-muted",
                ]}
                tabindex={actionable ? 0 : undefined}
                ondblclick={primary ? (e) => onRowDoubleClick(e, t) : undefined}
                onkeydown={actionable ? (e) => onRowKey(e, t) : undefined}
              >
                {#snippet child({ props })}
                  <tr {...props}>
                    {#if primary}
                      <td class="py-1">
                        <Tooltip.Root>
                          <Tooltip.Trigger>
                            {#snippet child({ props })}
                              <Button
                                {...props}
                                size="icon-xs"
                                variant="ghost"
                                class={reveal}
                                aria-label="{primary.label}: {t.title}"
                                disabled={!connected}
                                onclick={() => run(primary, t)}
                              >
                                <PlayIcon />
                              </Button>
                            {/snippet}
                          </Tooltip.Trigger>
                          <Tooltip.Content>{primary.label}</Tooltip.Content>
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
                                disabled={!connected}
                              >
                                <EllipsisIcon />
                              </Button>
                            {/snippet}
                          </DropdownMenu.Trigger>
                          <DropdownMenu.Content align="end">
                            {#each offered as a (a.label)}
                              <DropdownMenu.Item onSelect={() => run(a, t)}>
                                {a.label}
                              </DropdownMenu.Item>
                            {/each}
                          </DropdownMenu.Content>
                        </DropdownMenu.Root>
                      </td>
                    {/if}
                  </tr>
                {/snippet}
              </ContextMenu.Trigger>
              <ContextMenu.Content>
                {#each offered as a (a.label)}
                  <ContextMenu.Item disabled={!connected} onSelect={() => run(a, t)}>
                    {a.label}
                  </ContextMenu.Item>
                {/each}
                {#if actionable}
                  <ContextMenu.Separator />
                {/if}
                <ContextMenu.Item onSelect={() => copyTitle(t)}>Copy title</ContextMenu.Item>
              </ContextMenu.Content>
            </ContextMenu.Root>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>
