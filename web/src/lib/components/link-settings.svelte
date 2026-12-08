<script lang="ts">
  // Saving links to the Library, a Host setting: how many items of a
  // playlist link !yt and Play & save download, and a refresh looks at.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import { getLinkSettings, saveLinkSettings } from "$lib/api";

  let playlistMax = $state(100);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state<string | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  getLinkSettings().then((s) => {
    playlistMax = s.playlistMax;
    loaded = true;
  }, show);

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = null;
    try {
      playlistMax = (await saveLinkSettings({ playlistMax })).playlistMax;
      toast.success("Playlist cap saved");
    } catch (err) {
      show(err);
    } finally {
      busy = false;
    }
  }
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>Saving playlists</Card.Title>
    <Card.Description>
      A playlist link saved to the Library (<code>!yt</code> or Play &amp; save) downloads its items up to this
      many, into a Library Playlist. Refresh fetches new items up to the same cap; nothing syncs on its own.
    </Card.Description>
  </Card.Header>
  <Card.Content>
    {#if error}
      <p class="mb-4 text-sm text-destructive" role="alert">{error}</p>
    {/if}
    <form class="flex flex-wrap items-end gap-4" onsubmit={save}>
      <div class="grid gap-2">
        <Label for="link-playlist-max">Items per playlist</Label>
        <Input id="link-playlist-max" type="number" min={1} max={5000} step={1} required bind:value={playlistMax} />
      </div>
      <Button type="submit" disabled={busy || !loaded}>Save</Button>
    </form>
  </Card.Content>
</Card.Root>
