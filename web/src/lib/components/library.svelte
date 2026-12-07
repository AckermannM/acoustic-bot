<script lang="ts">
  // The Library: its Tracks, and uploading more. There is no playback or
  // download here: audio leaves the Host only into voice channels.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { listTracks, uploadTracks, type Track } from "$lib/api";

  let {
    permissions,
    tracks = $bindable([]),
  }: { permissions: string[]; tracks?: Track[] } = $props();
  const can = (p: string) => permissions.includes(p);

  let error = $state<string | null>(null);
  let uploading = $state(false);
  let input = $state<HTMLInputElement | null>(null);
  let chosen = $state<FileList | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  async function refresh() {
    try {
      tracks = await listTracks();
    } catch (e) {
      show(e);
    }
  }
  refresh();

  async function upload(e: SubmitEvent) {
    e.preventDefault();
    if (!chosen?.length) return;
    error = null;
    uploading = true;
    try {
      await uploadTracks(chosen);
      if (input) input.value = "";
      chosen = null;
    } catch (e) {
      show(e);
    } finally {
      uploading = false;
    }
    await refresh();
  }

  function duration(ms: number) {
    if (!ms) return "";
    const s = Math.round(ms / 1000);
    return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
  }
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Library</h1>

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if can("library.add")}
    <Card.Root>
      <Card.Content>
        <form class="flex flex-wrap items-end gap-2" onsubmit={upload}>
          <label class="grid gap-1 text-sm">
            Audio files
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
  {/if}

  {#if tracks.length === 0}
    <p class="text-muted-foreground">No Tracks yet.</p>
  {:else}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="text-left text-muted-foreground">
          <tr>
            <th class="py-1 pr-4 font-normal">Title</th>
            <th class="py-1 pr-4 font-normal">Artist</th>
            <th class="py-1 pr-4 font-normal">Album</th>
            <th class="py-1 pr-4 text-right font-normal">Length</th>
            <th class="py-1 text-right font-normal">Plays</th>
          </tr>
        </thead>
        <tbody>
          {#each tracks as t (t.id)}
            <tr class="border-t">
              <td class="py-1 pr-4">{t.title}</td>
              <td class="py-1 pr-4">{t.artist}</td>
              <td class="py-1 pr-4">{t.album}</td>
              <td class="py-1 pr-4 text-right tabular-nums">{duration(t.durationMs)}</td>
              <td class="py-1 text-right tabular-nums">{t.playCount}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>
