<script lang="ts">
  // Saving links to the Library, a Host setting: how many items of a
  // playlist link !yt and Play & save download, and a refresh looks at.
  import SettingsCard from "$lib/components/settings-card.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { getLinkSettings, saveLinkSettings } from "$lib/api";

  let playlistMax = $state(100);
</script>

<SettingsCard
  title="Saving playlists"
  saved="Playlist cap saved"
  formClass="flex flex-wrap items-end gap-4"
  load={async () => ({ playlistMax } = await getLinkSettings())}
  save={async () => ({ playlistMax } = await saveLinkSettings({ playlistMax }))}
>
  {#snippet description()}
    A playlist link saved to the Library (<code>!yt</code> or Play &amp; save) downloads its items up to this many,
    into a Library Playlist. Refresh fetches new items up to the same cap; nothing syncs on its own.
  {/snippet}
  {#snippet fields()}
    <div class="grid gap-2">
      <Label for="link-playlist-max">Items per playlist</Label>
      <Input id="link-playlist-max" type="number" min={1} max={5000} step={1} required bind:value={playlistMax} />
    </div>
  {/snippet}
</SettingsCard>
