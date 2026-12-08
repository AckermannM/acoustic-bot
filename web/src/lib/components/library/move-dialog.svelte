<script lang="ts">
  // Moving Tracks and folders, one or a selection, to another folder,
  // picked from every folder in the Library.
  import type { Folder } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import type { Move } from "./selection";

  let {
    folders,
    pathName,
    move,
  }: {
    /** Every folder in the Library. */
    folders: Folder[];
    /** A folder's path from the top, "Library" for null. */
    pathName: (id: number | null) => string;
    /** Makes the move and reports whether it worked. */
    move: (m: Move) => Promise<boolean>;
  } = $props();

  // What is being moved, how the dialog names it, and the folder it goes
  // to ("" for the top).
  let moving = $state<{ folderIds: number[]; trackIds: number[]; title: string; to: string } | null>(null);

  /**
   * Opens the dialog to move folders and Tracks, called title; from is the
   * folder they are in, offered first.
   */
  export function start(items: { folderIds: number[]; trackIds: number[] }, title: string, from: number | null = null) {
    moving = { ...items, title, to: from === null ? "" : String(from) };
  }

  const folderById = $derived(new Map(folders.map((f) => [f.id, f])));

  /** Whether folder id is one of moved or inside one. */
  function within(id: number, moved: Set<number>) {
    for (let p = folderById.get(id), n = 0; p && n <= folders.length; p = p.parentId === null ? undefined : folderById.get(p.parentId), n++) {
      if (moved.has(p.id)) return true;
    }
    return false;
  }

  // Where the items can go, as paths: a folder never into itself or its
  // own subfolders.
  const targets = $derived.by(() => {
    const moved = new Set(moving?.folderIds ?? []);
    return [
      { value: "", label: "Library" },
      ...folders.filter((f) => !within(f.id, moved)).map((f) => ({ value: String(f.id), label: pathName(f.id) })),
    ].sort((a, b) => a.label.localeCompare(b.label));
  });

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const m = moving;
    if (!m) return;
    if (await move({ folderIds: m.folderIds, trackIds: m.trackIds, target: m.to === "" ? null : Number(m.to) })) moving = null;
  }
</script>

<Dialog.Root open={moving !== null} onOpenChange={(o) => !o && (moving = null)}>
  <Dialog.Content>
    {#if moving}
      <form class="grid gap-4" onsubmit={save}>
        <Dialog.Header>
          <Dialog.Title>Move {moving.title}</Dialog.Title>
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
