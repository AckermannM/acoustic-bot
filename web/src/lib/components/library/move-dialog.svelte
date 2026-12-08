<script lang="ts">
  // Moving a Track or a folder to another folder, picked from every folder
  // in the Library.
  import { editFolder, editTrack, type Folder, type Track } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Label } from "$lib/components/ui/label/index.js";

  let {
    folders,
    pathName,
    change,
  }: {
    /** Every folder in the Library. */
    folders: Folder[];
    /** A folder's path from the top, "Library" for null. */
    pathName: (id: number | null) => string;
    /** Runs a change to the Library and reports whether it worked. */
    change: (f: () => Promise<unknown>) => Promise<boolean>;
  } = $props();

  // A Track or folder being moved, and the folder it goes to ("" for the
  // top).
  let moving = $state<{ track?: Track; folder?: Folder; to: string } | null>(null);

  /** Opens the dialog to move a Track or a folder. */
  export function start(item: { track?: Track; folder?: Folder }) {
    const from = item.track?.folderId ?? item.folder?.parentId ?? null;
    moving = { ...item, to: from === null ? "" : String(from) };
  }

  const folderById = $derived(new Map(folders.map((f) => [f.id, f])));

  /** Whether folder id is f or inside it. */
  function within(id: number, f: Folder) {
    for (let p = folderById.get(id), n = 0; p && n <= folders.length; p = p.parentId === null ? undefined : folderById.get(p.parentId), n++) {
      if (p.id === f.id) return true;
    }
    return false;
  }

  // Where the item being moved can go, as paths: a folder never into
  // itself or its own subfolders.
  const targets = $derived(
    [
      { value: "", label: "Library" },
      ...folders
        .filter((f) => !moving?.folder || !within(f.id, moving.folder))
        .map((f) => ({ value: String(f.id), label: pathName(f.id) })),
    ].sort((a, b) => a.label.localeCompare(b.label)),
  );

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const m = moving;
    if (!m) return;
    const to = m.to === "" ? null : Number(m.to);
    const ok = await change(() =>
      m.track ? editTrack(m.track.id, { folderId: to }) : editFolder(m.folder!.id, { parentId: to }),
    );
    if (ok) moving = null;
  }
</script>

<Dialog.Root open={moving !== null} onOpenChange={(o) => !o && (moving = null)}>
  <Dialog.Content>
    {#if moving}
      <form class="grid gap-4" onsubmit={save}>
        <Dialog.Header>
          <Dialog.Title>Move {moving.track ? `"${moving.track.title}"` : `the folder "${moving.folder?.name}"`}</Dialog.Title>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="move-to">To</Label>
          <select
            id="move-to"
            class="h-9 rounded-md border bg-background px-2 text-sm"
            bind:value={moving.to}
          >
            {#each targets as o (o.value)}
              <option value={o.value}>{o.label}</option>
            {/each}
          </select>
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (moving = null)}>Cancel</Button>
          <Button type="submit">Move</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
