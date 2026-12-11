<script lang="ts">
  // The Queue of the Instance picked in the sidebar: what plays next, in
  // order, and who added it. With playback control it is reordered,
  // trimmed and cleared here; without, it is read-only. With Stream from
  // links as well, a link plays, or is queued, as a Stream from here; with
  // Download to Library, Play & save saves it to the Library and plays it.
  // While streaming links is switched off, no link plays as a Stream.
  // What plays now is in the player bar, not here.
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import ChevronUpIcon from "@lucide/svelte/icons/chevron-up";
  import XIcon from "@lucide/svelte/icons/x";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import {
    clearQueue,
    downloadLink,
    moveInQueue,
    removeFromQueue,
    streamLink,
    type Instance,
    type PartOf,
    type PlayingTrack,
  } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";
  import { isOn, type Features } from "$lib/features";
  import { toast } from "svelte-sonner";

  let { instances, features, onCreateInstance }: {
    instances: Instances;
    /** Which Feature switches are on, by key. */
    features: Features;
    /** Opens the New Instance form; unset for whoever may not add one. */
    onCreateInstance?: () => void;
  } = $props();

  // What went wrong last, on which Instance: picking another hides it.
  let failed = $state<{ instance: number; message: string } | null>(null);
  const error = $derived(failed?.instance === instances.selected?.id ? failed?.message : null);

  async function update(i: Instance, f: () => Promise<Instance>) {
    failed = null;
    try {
      instances.replace(await f());
    } catch (e) {
      failed = { instance: i.id, message: e instanceof Error ? e.message : String(e) };
    }
  }

  const trackName = (t: PlayingTrack) => {
    const name = t.artist ? `${t.artist} – ${t.title}` : t.title;
    return t.station ? `${t.title} (Station)` : t.stream ? `${name} (Stream)` : name;
  };

  // A link to play as a Stream: it needs streaming links on, and Stream
  // from links and playback control.
  let link = $state("");
  let fetching = $state(false);
  const canStream = (i: Instance) =>
    isOn(features, "streaming") &&
    i.permissions.includes("links.stream") &&
    i.permissions.includes("playback.control");

  // Play & save needs Download to Library and playback control, and
  // downloading links on.
  const canSave = (i: Instance) =>
    isOn(features, "downloads") &&
    i.permissions.includes("links.download") &&
    i.permissions.includes("playback.control");

  async function playLink(i: Instance, queue: boolean) {
    if (!link.trim()) return;
    fetching = true;
    await update(i, async () => {
      const { list, ...played } = await streamLink(i.id, link.trim(), queue);
      partOf({ list });
      return played;
    });
    fetching = false;
    if (failed === null) link = "";
  }

  async function saveLink(i: Instance) {
    if (!link.trim()) return;
    fetching = true;
    await update(i, async () => {
      const saved = await downloadLink(i.id, link.trim());
      const what = saved.playlist
        ? `the Playlist ${saved.playlist.name}`
        : saved.tracks.map((t) => (t.artist ? `${t.artist} – ${t.title}` : t.title)).join(", ");
      const failures =
        (saved.failed > 0 ? `; ${count(saved.failed)} couldn't be downloaded` : "") +
        (saved.stopped > 0 ? `; ${count(saved.stopped)} weren't started. ${saved.reason}` : "");
      if (saved.tracks.length === 0) toast.error(`Nothing was saved${failures}`);
      else if (saved.added > 0 || saved.playlist) toast.success(`Saved ${what} to the Library${failures}`);
      else toast.info(`${what} is in the Library already`);
      partOf(saved);
      return saved.instance;
    });
    fetching = false;
    if (failed === null) link = "";
  }
  // A link that named a video and its playlist played or saved only the
  // video: say so, and how to queue the whole playlist.
  function partOf(answer: PartOf) {
    if (answer.list)
      toast.info("It was part of a playlist", {
        description: `To queue the whole playlist, paste its own link: ${answer.list}`,
        duration: 15000,
      });
  }
  const count = (n: number) => (n === 1 ? "1 item" : `${n} items`);

  async function clearAll(i: Instance) {
    const yes = await confirmDialog?.ask({
      title: `Clear ${count(i.status.queue.length)} from the Queue?`,
      description: "What plays now plays on.",
      action: "Clear all",
    });
    if (yes) await update(i, async () => (await clearQueue(i.id)).instance);
  }

  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h1 class="text-xl font-semibold">Queue</h1>
    {#if instances.selected?.permissions.includes("playback.control")}
      {@const i = instances.selected}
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

  {#if instances.selected}
    {@const i = instances.selected}
    {@const control = i.permissions.includes("playback.control")}

    {#if (canStream(i) || canSave(i)) && i.status.state !== "disconnected"}
      <form
        class="flex flex-wrap items-center gap-2"
        onsubmit={(e) => {
          e.preventDefault();
          if (canStream(i)) playLink(i, false);
          else saveLink(i);
        }}
      >
        <Input
          class="min-w-0 grow basis-80"
          type="url"
          placeholder="Play a link, such as a YouTube video or playlist"
          aria-label="Link to play"
          required
          disabled={fetching}
          bind:value={link}
        />
        <div class="flex flex-wrap gap-2">
          {#if canStream(i)}
            <Button type="submit" size="sm" disabled={fetching}>Play</Button>
            <Button type="button" size="sm" variant="outline" disabled={fetching} onclick={() => playLink(i, true)}>
              Queue
            </Button>
          {/if}
          {#if canSave(i)}
            <Button
              type={canStream(i) ? "button" : "submit"}
              size="sm"
              variant={canStream(i) ? "secondary" : "default"}
              disabled={fetching}
              onclick={canStream(i) ? () => saveLink(i) : undefined}
            >
              Play &amp; save
            </Button>
          {/if}
        </div>
        {#if fetching}
          <span class="text-sm text-muted-foreground" role="status">Fetching the link…</span>
        {/if}
      </form>
    {/if}

    {#if error}
      <p class="text-sm text-destructive" role="alert">{error}</p>
    {/if}

    {#if i.status.queue.length === 0}
      <p class="text-muted-foreground">
        The Queue is empty.{i.status.state === "disconnected" ? "" : " Add Tracks from the Library."}
      </p>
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
                onclick={() => update(i, () => moveInQueue(i.id, it.id, n))}
              >
                <ChevronUpIcon />
              </Button>
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Move down"
                disabled={n === i.status.queue.length - 1}
                onclick={() => update(i, () => moveInQueue(i.id, it.id, n + 2))}
              >
                <ChevronDownIcon />
              </Button>
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Remove from the Queue"
                onclick={() => update(i, () => removeFromQueue(i.id, it.id))}
              >
                <XIcon />
              </Button>
            {/if}
          </li>
        {/each}
      </ol>
    {/if}
  {:else if instances.list?.length === 0}
    <div class="grid justify-items-start gap-3">
      <p class="text-muted-foreground">
        No Instances yet, so there is no Queue: each Instance has its own.{onCreateInstance
          ? " Add one to start playing."
          : ""}
      </p>
      {#if onCreateInstance}
        <Button onclick={onCreateInstance}>New Instance</Button>
      {/if}
    </div>
  {:else if instances.list}
    <p class="text-muted-foreground">Select an Instance to see its Queue.</p>
  {/if}
</section>

<ConfirmDialog bind:this={confirmDialog} />
