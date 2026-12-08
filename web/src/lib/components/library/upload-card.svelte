<script lang="ts">
  // Where audio files go into the open folder: dropped anywhere on the
  // Library page (see drop-overlay.svelte), or chosen with Browse.
  import UploadIcon from "@lucide/svelte/icons/upload";
  import { Button } from "$lib/components/ui/button/index.js";

  let {
    folderName,
    onFiles,
  }: {
    /** The open folder's name, "the Library" at the top. */
    folderName: string;
    onFiles: (files: File[]) => void;
  } = $props();

  let input = $state<HTMLInputElement | null>(null);

  function chosen() {
    if (!input?.files?.length) return;
    onFiles([...input.files]);
    input.value = "";
  }
</script>

<div
  class="flex flex-col items-center justify-center gap-2 rounded-xl border-2 border-dashed px-4 py-6 text-center text-sm text-muted-foreground"
>
  <UploadIcon class="size-6" aria-hidden="true" />
  <p class="font-medium text-foreground">Drop audio files here</p>
  <p>They go into {folderName}. Directories become folders.</p>
  <Button size="sm" variant="outline" onclick={() => input?.click()}>Browse…</Button>
  <input
    bind:this={input}
    class="sr-only"
    type="file"
    accept="audio/*"
    multiple
    tabindex="-1"
    aria-label="Audio files to add to {folderName}"
    onchange={chosen}
  />
</div>
