<script lang="ts">
  // Dropping files from the desktop anywhere on the Library page uploads
  // them into the open folder, or into the folder row they're dropped on
  // (rows carry data-folder-id). While files are dragged over the page, an
  // overlay names the folder they'll go into. Drags of anything but files,
  // such as rows within the page, are left alone.
  import UploadIcon from "@lucide/svelte/icons/upload";
  import { rowDragType } from "./row-drag.svelte";

  let {
    folderId,
    folderName,
    rowFolder = $bindable(null),
    onDrop,
  }: {
    /** The open folder, null for the top of the Library. */
    folderId: number | null;
    /** A folder's name, "the Library" for null. */
    folderName: (id: number | null) => string;
    /** The folder row under the pointer while files are dragged, if any. */
    rowFolder?: number | null;
    /** Called with the dropped entries and the folder they go into. */
    onDrop: (entries: FileSystemEntry[], files: File[], folderId: number | null) => void;
  } = $props();

  let dragging = $state(false);
  // dragover repeats every few hundred milliseconds while files are over
  // the page; once it stops, the drag has left (dragleave also fires
  // between the page's own elements, so it can't tell).
  let timer: ReturnType<typeof setTimeout> | undefined;

  const carriesFiles = (e: DragEvent) => {
    const types = e.dataTransfer?.types ?? [];
    return types.includes("Files") && !types.includes(rowDragType);
  };

  function rowUnder(e: DragEvent): number | null {
    const row = e.target instanceof Element ? e.target.closest<HTMLElement>("[data-folder-id]") : null;
    return row ? Number(row.dataset.folderId) : null;
  }

  function stop() {
    clearTimeout(timer);
    dragging = false;
    rowFolder = null;
  }

  function over(e: DragEvent) {
    if (!carriesFiles(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
    dragging = true;
    rowFolder = rowUnder(e);
    clearTimeout(timer);
    timer = setTimeout(stop, 400);
  }

  function drop(e: DragEvent) {
    if (!carriesFiles(e) || !e.dataTransfer) return;
    e.preventDefault();
    const into = rowUnder(e) ?? folderId;
    stop();
    // Entries let directories be walked; they must be taken now, as the
    // DataTransfer empties once the event is over.
    const entries: FileSystemEntry[] = [];
    for (const item of e.dataTransfer.items) {
      const entry = item.kind === "file" ? item.webkitGetAsEntry() : null;
      if (entry) entries.push(entry);
    }
    onDrop(entries, entries.length ? [] : [...e.dataTransfer.files], into);
  }

  $effect(() => () => clearTimeout(timer));
</script>

<svelte:window ondragenter={over} ondragover={over} ondrop={drop} />

{#if dragging}
  <div
    class="pointer-events-none fixed inset-0 z-50 flex items-end justify-center bg-primary/5 p-6 ring-4 ring-primary/40 ring-inset"
    role="status"
  >
    <div class="flex items-center gap-2 rounded-lg bg-primary px-4 py-3 text-sm font-medium text-primary-foreground shadow-lg">
      <UploadIcon class="size-4" aria-hidden="true" />
      Drop to upload into {folderName(rowFolder ?? folderId)}
    </div>
  </div>
{/if}
