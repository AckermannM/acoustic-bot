<script lang="ts">
  // Moving Tracks and folders, one or a selection, to another folder,
  // picked from every folder in the Library. A new folder can be made
  // in place under the one picked, as with New folder in the table.
  import FolderPlusIcon from "@lucide/svelte/icons/folder-plus";
  import { tick } from "svelte";
  import type { Folder, LibraryItems } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import FolderNameInput from "./folder-name-input.svelte";
  import { freeName } from "./naming";
  import type { Move } from "./selection";

  let {
    folders,
    pathName,
    move,
    onCreateFolder,
  }: {
    /** Every folder in the Library. */
    folders: Folder[];
    /** A folder's path from the top, "Library" for null. */
    pathName: (id: number | null) => string;
    /** Makes the move and reports whether it worked. */
    move: (m: Move) => Promise<boolean>;
    /**
     * Creates a folder named name in parent and resolves once folders
     * holds it, or with what went wrong.
     */
    onCreateFolder: (name: string, parent: number | null) => Promise<{ id: number } | { error: string }>;
  } = $props();

  // What is being moved, how the dialog names it, and the folder it goes
  // to ("" for the top).
  let moving = $state<(LibraryItems & { title: string; to: string }) | null>(null);
  // The folder a new folder is being named in ("" for the top), if any.
  let creatingIn = $state<string | null>(null);

  /**
   * Opens the dialog to move folders and Tracks, called title; from is the
   * folder they are in, offered first.
   */
  export function start(items: LibraryItems, title: string, from: number | null = null) {
    moving = { ...items, title, to: from === null ? "" : String(from) };
    creatingIn = null;
  }

  const folderById = $derived(new Map(folders.map((f) => [f.id, f])));
  const parentOf = (value: string) => (value === "" ? null : Number(value));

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

  /** The name a new folder in parent starts with. */
  const newName = (parent: number | null) =>
    freeName("New folder", folders.filter((f) => f.parentId === parent).map((f) => f.name));

  async function create(name: string): Promise<string | null> {
    if (creatingIn === null || !moving) return null;
    const saved = await onCreateFolder(name, parentOf(creatingIn));
    if ("error" in saved) return saved.error;
    creatingIn = null;
    moving.to = String(saved.id);
    focusPicked();
    return null;
  }

  function cancelCreating() {
    creatingIn = null;
    focusPicked();
  }

  let list = $state<HTMLElement | null>(null);

  /** Hands the keyboard back to the picked folder once the name box is gone. */
  async function focusPicked() {
    await tick();
    list?.querySelector<HTMLInputElement>("input:checked")?.focus();
  }

  const listId = $props.id();

  /** Keeps the picked folder in sight, as when a new one is picked. */
  const reveal = (value: string) => (input: HTMLInputElement) => {
    if (moving?.to === value) input.scrollIntoView({ block: "nearest" });
  };

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const m = moving;
    if (!m || creatingIn !== null) return;
    if (await move({ folderIds: m.folderIds, trackIds: m.trackIds, stationIds: m.stationIds, target: parentOf(m.to) })) moving = null;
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
          <div class="flex items-center justify-between gap-2">
            <span id="{listId}-label" class="text-sm font-medium">To</span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={creatingIn !== null}
              onclick={() => moving && (creatingIn = moving.to)}
            >
              <FolderPlusIcon />
              New folder
            </Button>
          </div>
          <div class="max-h-64 overflow-y-auto rounded-md border p-1 text-sm" role="radiogroup" bind:this={list} aria-labelledby="{listId}-label">
            {#each targets as o (o.value)}
              <label class="flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1 hover:bg-muted has-checked:bg-muted">
                <input {@attach reveal(o.value)} type="radio" name="move-to" value={o.value} bind:group={moving.to} />
                <span class="truncate">{o.label}</span>
              </label>
              {#if creatingIn === o.value}
                <div class="flex items-start gap-2 py-1 pr-2 pl-8">
                  <span class="shrink-0 pt-1.5 text-muted-foreground">{o.value === "" ? "" : `${o.label} ›`}</span>
                  <div class="min-w-0 flex-1">
                    <FolderNameInput
                      initial={newName(parentOf(o.value))}
                      label="Name of the new folder in {o.label}"
                      onSave={create}
                      onCancel={cancelCreating}
                    />
                  </div>
                </div>
              {/if}
            {/each}
          </div>
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (moving = null)}>Cancel</Button>
          <Button type="submit" disabled={creatingIn !== null}>Move</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
