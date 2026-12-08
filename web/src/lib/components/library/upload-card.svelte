<script lang="ts">
  // Adding audio files to the open folder.
  import { toast } from "svelte-sonner";
  import { uploadTracks } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";

  let {
    folderId,
    folderName,
    pathName,
    onUploaded,
  }: {
    /** The folder files go into, null for the top of the Library. */
    folderId: number | null;
    folderName: string;
    /** The folder's path, for the toast. */
    pathName: string;
    onUploaded: () => void;
  } = $props();

  let uploading = $state(false);
  let input = $state<HTMLInputElement | null>(null);
  let chosen = $state<FileList | null>(null);

  async function upload(e: SubmitEvent) {
    e.preventDefault();
    if (!chosen?.length) return;
    uploading = true;
    try {
      const added = await uploadTracks(chosen, folderId);
      if (input) input.value = "";
      chosen = null;
      toast.success(added.length === 1 ? "1 Track added" : `${added.length} Tracks added`, {
        description: pathName,
      });
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      uploading = false;
    }
    onUploaded();
  }
</script>

<Card.Root>
  <Card.Content>
    <form class="flex flex-wrap items-end gap-2" onsubmit={upload}>
      <label class="grid gap-1 text-sm">
        Audio files to add to {folderName}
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
