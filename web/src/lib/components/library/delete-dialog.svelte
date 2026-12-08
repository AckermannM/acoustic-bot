<script lang="ts">
  // Confirming every delete in the Library, of one Track or folder or of a
  // selection: the Host's dry run says how much goes, names some of it, and
  // names the Tracks the User may not delete, which keep Delete disabled.
  import { deleteItems, listPlaylists, previewDelete, type DeletionSummary, type Playlist } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";

  let {
    onDeleted,
  }: {
    /** Called once the delete is done, with the IDs deleted as listed. */
    onDeleted: (deleted: { folderIds: number[]; trackIds: number[] }) => void;
  } = $props();

  type Pending = {
    folderIds: number[];
    trackIds: number[];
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

  /** Opens the dialog for folders and Tracks, asking the Host what would go. */
  export async function start(folderIds: number[], trackIds: number[]) {
    // pending holds a proxy of what it is given, never the same object, so
    // the dialog is told apart by its number.
    const run = ++opened;
    pending = { folderIds, trackIds, summary: null, playlists: [], error: null, busy: false };
    try {
      const [summary, playlists] = await Promise.all([
        previewDelete(folderIds, trackIds),
        folderIds.length === 0 && trackIds.length === 1 ? listPlaylists(trackIds[0]) : Promise.resolve([]),
      ]);
      if (run === opened && pending) [pending.summary, pending.playlists] = [summary, playlists];
    } catch (e) {
      if (run === opened && pending) pending.error = message(e);
    }
  }

  const count = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n} ${many}`);

  /** What would go, as words: "2 folders and 14 Tracks". */
  function amount(s: DeletionSummary) {
    const parts = [s.folders > 0 && count(s.folders, "folder", "folders"), (s.tracks > 0 || s.folders === 0) && count(s.tracks, "Track", "Tracks")];
    return parts.filter(Boolean).join(" and ");
  }

  async function confirm() {
    const p = pending;
    if (!p || !p.summary || p.summary.blockers.length > 0) return;
    p.busy = true;
    try {
      await deleteItems(p.folderIds, p.trackIds);
      pending = null;
      onDeleted({ folderIds: p.folderIds, trackIds: p.trackIds });
    } catch (e) {
      p.error = message(e);
      p.busy = false;
    }
  }

  const listed = $derived(pending ? pending.folderIds.length + pending.trackIds.length : 0);
</script>

<Dialog.Root open={pending !== null} onOpenChange={(o) => !o && (pending = null)}>
  <Dialog.Content>
    {#if pending}
      <Dialog.Header>
        <Dialog.Title>
          {pending.summary ? `Delete ${amount(pending.summary)}?` : "Delete…"}
        </Dialog.Title>
        <Dialog.Description>
          This can't be undone. Folders go with everything inside them, and deleted Tracks leave every Queue and
          Playlist.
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
              You may delete only Tracks you added. Nothing is deleted while
              {s.blockers.length === 1 ? "this Track is" : `these ${s.blockers.length} Tracks are`} in it:
            </p>
            <ul class="text-muted-foreground">
              {#each s.blockers.slice(0, 10) as b (b.id)}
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
