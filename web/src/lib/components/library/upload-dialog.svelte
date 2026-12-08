<script lang="ts">
  // The Upload button's dialog: the drop zone with Browse, for files that go
  // into the open folder. It closes once files are on their way; the upload
  // list on the page shows how they get on.
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import UploadCard from "./upload-card.svelte";

  let {
    open = $bindable(false),
    folderName,
    onFiles,
  }: {
    open?: boolean;
    /** The open folder's name, "the Library" at the top. */
    folderName: string;
    onFiles: (files: File[]) => void;
  } = $props();
</script>

<Dialog.Root bind:open>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>Upload</Dialog.Title>
      <Dialog.Description>Add audio files to {folderName}.</Dialog.Description>
    </Dialog.Header>
    <UploadCard
      {folderName}
      onFiles={(files) => {
        open = false;
        onFiles(files);
      }}
    />
  </Dialog.Content>
</Dialog.Root>
