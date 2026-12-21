<script lang="ts">
  // The Playlists: creating them, putting their Tracks in order, and
  // starting one on the Instance picked in the sidebar. Tracks join a
  // Playlist from the Library's menus.
  //
  // The Playlists are links: a click opens one, middle-click or Ctrl/⌘+click
  // opens it in a new tab. Tab reaches the list, ↑/↓ and Home/End move
  // between Playlists, and Enter or a double-click opens one and plays it
  // from the start, as "Play on ‹Instance›" does; while that can't play (no
  // Control, Instance not connected, empty Playlist) they only open it.
  //
  // In the open Playlist, Tab reaches the Track rows, ↑/↓ and Home/End move
  // between them, and Enter or a double-click starts the Playlist at that
  // Track, in place of what plays, whenever "Play on" could (not on the
  // move and remove buttons). See RowActivation.
  import ArrowDownIcon from "@lucide/svelte/icons/arrow-down";
  import ArrowUpIcon from "@lucide/svelte/icons/arrow-up";
  import ListMusicIcon from "@lucide/svelte/icons/list-music";
  import PlayIcon from "@lucide/svelte/icons/play";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import RefreshCwIcon from "@lucide/svelte/icons/refresh-cw";
  import XIcon from "@lucide/svelte/icons/x";
  import { toast } from "svelte-sonner";
  import { formatTime } from "$lib/utils";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { isOn, type Features } from "$lib/features";
  import {
    createPlaylist,
    deletePlaylist,
    editPlaylist,
    getPlaylist,
    listPlaylists,
    playPlaylist,
    refreshPlaylist,
    type Playlist,
    type PlaylistDetail,
    type PlaylistStart,
    type Track,
  } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";
  import { follow } from "$lib/navigation.svelte";
  import { mayPlayPlaylist } from "$lib/playlist-play";
  import { RowActivation } from "$lib/row-activation.svelte";

  let {
    permissions,
    features,
    userId,
    instances,
    openId,
    onOpen,
    playlistHref,
    onGone,
  }: {
    permissions: string[];
    /** Which Feature switches are on, by key. */
    features: Features;
    userId: number;
    instances: Instances;
    /** The open Playlist, from the URL; null for none. */
    openId: number | null;
    onOpen: (id: number) => void;
    /** The URL of a Playlist, for its link. */
    playlistHref: (id: number) => string;
    /**
     * Called when the Playlist in the URL doesn't exist; shown says whether
     * it was open here before it went.
     */
    onGone: (shown: boolean) => void;
  } = $props();
  const can = (p: string) => permissions.includes(p);

  let playlists = $state<Playlist[] | null>(null);
  let open = $state<PlaylistDetail | null>(null);
  let error = $state<string | null>(null);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  async function refresh() {
    const id = openId;
    try {
      const all = await listPlaylists();
      const detail = id === null || !all.some((p) => p.id === id) ? null : await getPlaylist(id);
      if (id !== openId) return; // another Playlist was opened meanwhile
      const shown = id !== null && open?.id === id;
      playlists = all;
      open = detail;
      if (id !== null && !detail) onGone(shown);
    } catch (e) {
      error = message(e);
    }
  }
  // Shows the Playlists, again whenever another one is opened.
  $effect(() => {
    void openId;
    refresh();
  });

  const mine = (p: Playlist) => p.createdBy?.id === userId;
  const mayEdit = (p: Playlist) => can("playlists.edit.any") || (can("playlists.edit.own") && mine(p));
  const mayDelete = (p: Playlist) =>
    can("playlists.delete.any") || (can("playlists.delete.own") && mine(p));

  /** Runs a change, then shows the Playlists afresh; reports what went wrong. */
  async function change(f: () => Promise<unknown>, done?: string) {
    try {
      await f();
      if (done) toast.success(done);
      await refresh();
      return true;
    } catch (e) {
      toast.error(message(e));
      return false;
    }
  }

  // A Playlist being created (playlist null) or renamed.
  let naming = $state<{ playlist: Playlist | null; name: string } | null>(null);

  async function saveName(e: SubmitEvent) {
    e.preventDefault();
    const n = naming;
    if (!n) return;
    const ok = await change(async () => {
      if (n.playlist) await editPlaylist(n.playlist.id, { name: n.name });
      else onOpen((await createPlaylist(n.name)).id); // shown once created
    });
    if (ok) naming = null;
  }

  async function remove(p: Playlist) {
    const yes = await confirmDialog?.ask({
      title: `Delete the Playlist "${p.name}"?`,
      description: "Its Tracks stay in the Library.",
      action: "Delete",
    });
    if (!yes) return;
    await change(() => deletePlaylist(p.id), "Playlist deleted");
  }

  // A Playlist saved from a link fetches its link's new items on demand,
  // with Download to Library; nothing syncs on its own.
  const mayRefresh = (p: Playlist) =>
    p.sourceUrl !== null && isOn(features, "downloads") && can("links.download") && mayEdit(p);
  let refreshing = $state<number | null>(null);
  async function refreshFromLink(p: Playlist) {
    refreshing = p.id;
    await change(async () => {
      const r = await refreshPlaylist(p.id);
      const failures =
        (r.failed > 0 ? `; ${r.failed} couldn't be downloaded` : "") +
        (r.stopped > 0 ? `; ${r.stopped} weren't started. ${r.reason}` : "");
      toast.success(r.added > 0 ? `Added ${count(r.added)} from the link${failures}` : `Nothing new at the link${failures}`);
    });
    refreshing = null;
  }

  /** Saves the open Playlist's Tracks in a new order. */
  function reorder(p: PlaylistDetail, tracks: Track[]) {
    open = { ...p, tracks }; // at once, before the Host answers
    return change(() => editPlaylist(p.id, { trackIds: tracks.map((t) => t.id) }));
  }

  function move(p: PlaylistDetail, from: number, to: number) {
    const tracks = [...p.tracks];
    const [t] = tracks.splice(from, 1);
    tracks.splice(to, 0, t);
    reorder(p, tracks);
  }

  function removeAt(p: PlaylistDetail, at: number) {
    reorder(
      p,
      p.tracks.filter((_, n) => n !== at),
    );
  }

  const target = $derived(instances.selected);

  async function play(p: Playlist, start?: PlaylistStart) {
    const i = target;
    if (!i) return;
    try {
      instances.replace(await playPlaylist(i.id, p.id, start));
      toast.success(`Playing on ${i.name}`, { description: p.name });
    } catch (e) {
      toast.error(message(e));
    }
  }

  // Enter or a double-click on a Playlist: the clicks of a double-click
  // have opened it already, and Enter opens it here in place of the link.
  const playlistRows = new RowActivation({
    count: () => playlists?.length ?? 0,
    action: (i) => {
      const p = playlists?.[i];
      if (!p || !mayPlayPlaylist(target, p)) return null;
      return () => {
        onOpen(p.id);
        play(p);
      };
    },
  });

  /** The open Playlist's Track rows: choosing one starts the Playlist there. */
  const trackRows = new RowActivation({
    count: () => open?.tracks.length ?? 0,
    action: (n) => {
      const p = open;
      const t = p?.tracks[n];
      return p && t && mayPlayPlaylist(target, p) ? () => play(p, { index: n, trackId: t.id }) : null;
    },
  });

  const trackName = (t: Track) => (t.artist ? `${t.artist} – ${t.title}` : t.title);
  const count = (n: number) => (n === 1 ? "1 Track" : `${n} Tracks`);

  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h1 class="text-xl font-semibold">Playlists</h1>
    {#if can("playlists.create")}
      <Button size="sm" onclick={() => (naming = { playlist: null, name: "" })}>
        <PlusIcon />
        New Playlist
      </Button>
    {/if}
  </div>

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if playlists === null}
    <p class="text-muted-foreground">Loading…</p>
  {:else if playlists.length === 0}
    <p class="text-muted-foreground">
      No Playlists yet.{can("playlists.create") ? " Create one, then add Tracks from the Library." : ""}
    </p>
  {:else}
    <div class="grid gap-4 md:grid-cols-[minmax(12rem,1fr)_2fr]">
      <nav aria-label="Playlists">
        <ul class="grid content-start gap-1">
          {#each playlists as p, i (p.id)}
            <li>
              <a
                href={playlistHref(p.id)}
                class={[
                  "flex w-full items-center gap-2 rounded-md border px-3 py-2 text-left text-sm outline-none hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring",
                  openId === p.id && "bg-muted",
                ]}
                aria-current={openId === p.id ? "page" : undefined}
                onclick={(e) => follow(e, () => onOpen(p.id))}
                {...playlistRows.row(i)}
              >
                <ListMusicIcon class="size-4 shrink-0 text-muted-foreground" />
                <span class="min-w-0 flex-1 truncate">{p.name}</span>
                <span class="text-xs text-muted-foreground tabular-nums">{p.length}</span>
              </a>
            </li>
          {/each}
        </ul>
      </nav>

      {#if open}
        {@const p = open}
        {@const editable = mayEdit(p)}
        <div class="grid content-start gap-3">
          <div class="flex flex-wrap items-center gap-2">
            <div class="min-w-0 flex-1">
              <h2 class="truncate text-lg font-semibold">{p.name}</h2>
              <p class="text-sm text-muted-foreground">
                {count(p.length)}{p.durationMs ? ` · ${formatTime(p.durationMs)}` : ""}{p.createdBy
                  ? ` · by ${p.createdBy.username}`
                  : ""}
              </p>
              {#if p.sourceUrl}
                <p class="truncate text-xs text-muted-foreground">
                  From <a class="underline" href={p.sourceUrl} target="_blank" rel="noreferrer">{p.sourceUrl}</a>
                </p>
              {/if}
            </div>
            {#if target?.permissions.includes("playback.control")}
              <Button size="sm" disabled={!mayPlayPlaylist(target, p)} onclick={() => play(p)}>
                <PlayIcon />
                Play on {target.name}
              </Button>
            {/if}
            {#if mayRefresh(p)}
              <Button size="sm" variant="outline" disabled={refreshing === p.id} onclick={() => refreshFromLink(p)}>
                <RefreshCwIcon />
                {refreshing === p.id ? "Refreshing…" : "Refresh"}
              </Button>
            {/if}
            {#if editable}
              <Button size="sm" variant="outline" onclick={() => (naming = { playlist: p, name: p.name })}>
                Rename
              </Button>
            {/if}
            {#if mayDelete(p)}
              <Button size="sm" variant="outline" class="text-destructive" onclick={() => remove(p)}>
                Delete
              </Button>
            {/if}
          </div>

          {#if p.tracks.length === 0}
            <p class="text-muted-foreground">
              This Playlist is empty. Add Tracks or whole folders from the Library's menus.
            </p>
          {:else}
            <ol class="grid gap-0.5" aria-label="Tracks of {p.name}">
              {#each p.tracks as t, n (n)}
                <li
                  class="group flex items-center gap-2 rounded-md px-2 py-1 text-sm outline-none hover:bg-muted/50 focus-visible:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
                  {...trackRows.row(n)}
                >
                  <span class="w-6 text-right text-xs text-muted-foreground tabular-nums">{n + 1}</span>
                  <span class="min-w-0 flex-1 truncate">{trackName(t)}</span>
                  <span class="text-xs text-muted-foreground tabular-nums">
                    {t.durationMs ? formatTime(t.durationMs) : ""}
                  </span>
                  {#if editable}
                    <Button
                      size="icon-xs"
                      variant="ghost"
                      aria-label="Move {t.title} up"
                      disabled={n === 0}
                      onclick={() => move(p, n, n - 1)}
                    >
                      <ArrowUpIcon />
                    </Button>
                    <Button
                      size="icon-xs"
                      variant="ghost"
                      aria-label="Move {t.title} down"
                      disabled={n === p.tracks.length - 1}
                      onclick={() => move(p, n, n + 1)}
                    >
                      <ArrowDownIcon />
                    </Button>
                    <Button
                      size="icon-xs"
                      variant="ghost"
                      aria-label="Remove {t.title} from {p.name}"
                      onclick={() => removeAt(p, n)}
                    >
                      <XIcon />
                    </Button>
                  {/if}
                </li>
              {/each}
            </ol>
          {/if}
        </div>
      {:else}
        <p class="text-muted-foreground">Pick a Playlist to see its Tracks.</p>
      {/if}
    </div>
  {/if}
</section>

<Dialog.Root open={naming !== null} onOpenChange={(o) => !o && (naming = null)}>
  <Dialog.Content>
    {#if naming}
      <form class="grid gap-4" onsubmit={saveName}>
        <Dialog.Header>
          <Dialog.Title>{naming.playlist ? "Rename Playlist" : "New Playlist"}</Dialog.Title>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="playlist-name">Name</Label>
          <Input id="playlist-name" autocomplete="off" data-1p-ignore data-lpignore="true" data-bwignore required maxlength={255} bind:value={naming.name} />
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (naming = null)}>Cancel</Button>
          <Button type="submit">{naming.playlist ? "Rename" : "Create"}</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>

<ConfirmDialog bind:this={confirmDialog} />
