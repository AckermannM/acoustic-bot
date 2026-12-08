<script lang="ts">
  // Confirming every delete in the Library, of one Track, Station or folder
  // or of a selection: the Host's dry run says how much goes, names some of
  // it, and names the Tracks and Stations the User may not delete, which
  // keep Delete disabled.
  import { deleteItems, listPlaylists, previewDelete, type DeletionSummary, type LibraryItems, type Playlist } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";

  let {
    onDeleted,
  }: {
    /** Called once the delete is done, with the IDs deleted as listed. */
    onDeleted: (deleted: LibraryItems) => void;
  } = $props();

  type Pending = Required<LibraryItems> & {
    summary: DeletionSummary | null;
    /** The Playlists a single Track leaves. */
    playlists: Playlist[];
    error: string | null;
    busy: boolean;
  };
  let pending = $state<Pending | null>(null);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  /** Counts the dialogs opened, so an answer for one closed since is dropped. */
  let opened = 0;

  /** Opens the dialog for folders, Tracks and Stations, asking the Host what would go. */
  export async function start({ folderIds, trackIds, stationIds = [] }: LibraryItems) {
    // pending holds a proxy of what it is given, never the same object, so
    // the dialog is told apart by its number.
    const run = ++opened;
    pending = { folderIds, trackIds, stationIds, summary: null, playlists: [], error: null, busy: false };
    try {
      const single = folderIds.length === 0 && stationIds.length === 0 && trackIds.length === 1;
      const [summary, playlists] = await Promise.all([
        previewDelete({ folderIds, trackIds, stationIds }),
        single ? listPlaylists(trackIds[0]) : Promise.resolve([]),
      ]);
      if (run === opened && pending) [pending.summary, pending.playlists] = [summary, playlists];
    } catch (e) {
      if (run === opened && pending) pending.error = message(e);
    }
  }

  const count = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n} ${many}`);

  /** What would go, as words: "2 folders, 14 Tracks and 1 Station". */
  function amount(s: DeletionSummary) {
    const parts = [
      s.folders > 0 && count(s.folders, "folder", "folders"),
      (s.tracks > 0 || s.folders + s.stations === 0) && count(s.tracks, "Track", "Tracks"),
      s.stations > 0 && count(s.stations, "Station", "Stations"),
    ].filter(Boolean);
    return parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts.at(-1)}` : parts.join("");
  }

  async function confirm() {
    const p = pending;
    if (!p || !p.summary || p.summary.blockers.length > 0) return;
    p.busy = true;
    try {
      await deleteItems(p);
      pending = null;
      onDeleted({ folderIds: p.folderIds, trackIds: p.trackIds, stationIds: p.stationIds });
    } catch (e) {
      p.error = message(e);
      p.busy = false;
    }
  }

  const listed = $derived(pending ? pending.folderIds.length + pending.trackIds.length + pending.stationIds.length : 0);
</script>

<Dialog.Root open={pending !== null} onOpenChange={(o) => !o && (pending = null)}>
  <Dialog.Content>
    {#if pending}
      <Dialog.Header>
        <Dialog.Title>
          {pending.summary ? `Delete ${amount(pending.summary)}?` : "Delete…"}
        </Dialog.Title>
        <Dialog.Description>
          This can't be undone. Folders go with everything inside them, deleted Tracks leave every Queue and
          Playlist, and deleted Stations leave every Queue.
        </Dialog.Description>
      </Dialog.Header>

      {#if pending.summary}
        {@const s = pending.summary}
        <ul class="grid gap-0.5 text-sm">
          {#each s.names as n, i (i)}
            <li class="truncate">{n}</li>
          {/each}
          {#if listed > s.names.length}
            <li class="text-muted-foreground">and more</li>
          {/if}
        </ul>
        {#if pending.playlists.length > 0}
          <p class="text-sm">
            It will also be taken out of {pending.playlists.length === 1 ? "this Playlist" : `these ${pending.playlists.length} Playlists`}:
            {pending.playlists.map((p) => p.name).join(", ")}.
          </p>
        {/if}
        {#if s.blockers.length > 0}
          <div class="grid gap-1 rounded-md border border-destructive/50 px-3 py-2 text-sm" role="alert">
            <p>
              You may delete only Tracks and Stations you added. Nothing is deleted while
              {s.blockers.length === 1 ? "this one is" : `these ${s.blockers.length} are`} in it:
            </p>
            <ul class="text-muted-foreground">
              {#each s.blockers.slice(0, 10) as b (`${b.station ? "s" : "t"}${b.id}`)}
                <li class="truncate">{b.title}</li>
              {/each}
              {#if s.blockers.length > 10}
                <li>and {s.blockers.length - 10} more</li>
              {/if}
            </ul>
          </div>
        {/if}
      {:else if !pending.error}
        <p class="text-sm text-muted-foreground" role="status">Working out what would go…</p>
      {/if}

      {#if pending.error}
        <p class="text-sm text-destructive" role="alert">{pending.error}</p>
      {/if}

      <Dialog.Footer>
        <Button type="button" variant="outline" onclick={() => (pending = null)}>Cancel</Button>
        <Button
          type="button"
          variant="destructive"
          disabled={!pending.summary || pending.summary.blockers.length > 0 || pending.busy}
          onclick={confirm}
        >
          Delete
        </Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
