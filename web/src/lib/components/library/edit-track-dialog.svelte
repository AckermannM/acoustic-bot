<script lang="ts">
  // Editing a Track's title, artist and album.
  import { editTrack, type Track } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";

  let {
    change,
  }: {
    /** Runs a change to the Library and reports whether it worked. */
    change: (f: () => Promise<unknown>) => Promise<boolean>;
  } = $props();

  let editing = $state<{ track: Track; title: string; artist: string; album: string } | null>(null);

  /** Opens the dialog for t. */
  export function start(t: Track) {
    editing = { track: t, title: t.title, artist: t.artist, album: t.album };
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const ed = editing;
    if (!ed) return;
    const { title, artist, album } = ed;
    if (await change(() => editTrack(ed.track.id, { title, artist, album }))) editing = null;
  }
</script>

<Dialog.Root open={editing !== null} onOpenChange={(o) => !o && (editing = null)}>
  <Dialog.Content>
    {#if editing}
      <form class="grid gap-4" onsubmit={save}>
        <Dialog.Header>
          <Dialog.Title>Edit details</Dialog.Title>
          <Dialog.Description>Changes are kept in the Library; the uploaded file stays as it is.</Dialog.Description>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="track-title">Title</Label>
          <Input id="track-title" required maxlength={255} bind:value={editing.title} />
        </div>
        <div class="grid gap-2">
          <Label for="track-artist">Artist</Label>
          <Input id="track-artist" maxlength={255} bind:value={editing.artist} />
        </div>
        <div class="grid gap-2">
          <Label for="track-album">Album</Label>
          <Input id="track-album" maxlength={255} bind:value={editing.album} />
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (editing = null)}>Cancel</Button>
          <Button type="submit">Save</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
