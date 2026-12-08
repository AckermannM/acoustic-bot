<script lang="ts">
  // Naming a new folder in the open one, or renaming a folder.
  import { createFolder, editFolder, type Folder } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";

  let {
    folderId,
    pathName,
    change,
  }: {
    /** The open folder, where a new folder goes; null for the top. */
    folderId: number | null;
    /** The open folder's path, to say where a new folder goes. */
    pathName: string;
    /** Runs a change to the Library and reports whether it worked. */
    change: (f: () => Promise<unknown>) => Promise<boolean>;
  } = $props();

  // A folder being created (folder null) or renamed.
  let naming = $state<{ folder: Folder | null; name: string } | null>(null);

  /** Opens the dialog to rename folder, or to create one for null. */
  export function start(folder: Folder | null) {
    naming = { folder, name: folder?.name ?? "" };
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const n = naming;
    if (!n) return;
    const ok = await change(() =>
      n.folder ? editFolder(n.folder.id, { name: n.name }) : createFolder(n.name, folderId),
    );
    if (ok) naming = null;
  }
</script>

<Dialog.Root open={naming !== null} onOpenChange={(o) => !o && (naming = null)}>
  <Dialog.Content>
    {#if naming}
      <form class="grid gap-4" onsubmit={save}>
        <Dialog.Header>
          <Dialog.Title>{naming.folder ? "Rename folder" : "New folder"}</Dialog.Title>
          {#if !naming.folder}
            <Dialog.Description>In {pathName}.</Dialog.Description>
          {/if}
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="folder-name">Name</Label>
          <Input id="folder-name" autocomplete="off" data-1p-ignore data-lpignore="true" data-bwignore required maxlength={255} bind:value={naming.name} />
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (naming = null)}>Cancel</Button>
          <Button type="submit">{naming.folder ? "Rename" : "Create"}</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
