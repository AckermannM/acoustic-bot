<script lang="ts">
  // Adding Tracks or a folder's Tracks to a Playlist the User may edit, or
  // to a new one.
  import { toast } from "svelte-sonner";
  import { addToPlaylist, createPlaylist, listPlaylists, type Playlist, type PlaylistItems } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";

  let { permissions, userId }: { permissions: string[]; userId: number } = $props();
  const can = (p: string) => permissions.includes(p);
  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  // What is being added: to an existing Playlist by ID, or "" for a new
  // one with name.
  let adding = $state<{
    label: string;
    items: PlaylistItems;
    choices: Playlist[];
    to: string;
    name: string;
  } | null>(null);

  /** Opens the dialog for items, described by label. */
  export async function start(label: string, items: PlaylistItems) {
    let all: Playlist[];
    try {
      all = await listPlaylists();
    } catch (e) {
      toast.error(message(e));
      return;
    }
    const choices = all.filter(
      (p) => can("playlists.edit.any") || (can("playlists.edit.own") && p.createdBy?.id === userId),
    );
    if (choices.length === 0 && !can("playlists.create")) {
      toast.error("There's no Playlist you may add to");
      return;
    }
    adding = { label, items, choices, to: choices.length ? String(choices[0].id) : "", name: "" };
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const a = adding;
    if (!a) return;
    try {
      const p = a.to === "" ? await createPlaylist(a.name, a.items) : await addToPlaylist(Number(a.to), a.items);
      adding = null;
      toast.success(`Added to ${p.name}`, { description: `${a.label} · ${p.length === 1 ? "1 Track" : `${p.length} Tracks`} now` });
    } catch (err) {
      toast.error(message(err));
    }
  }
</script>

<Dialog.Root open={adding !== null} onOpenChange={(o) => !o && (adding = null)}>
  <Dialog.Content>
    {#if adding}
      <form class="grid gap-4" onsubmit={save}>
        <Dialog.Header>
          <Dialog.Title>Add to Playlist</Dialog.Title>
          <Dialog.Description>{adding.label}</Dialog.Description>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="add-to-playlist">Playlist</Label>
          <select id="add-to-playlist" class="h-9 rounded-md border bg-background px-2 text-sm" bind:value={adding.to}>
            {#each adding.choices as p (p.id)}
              <option value={String(p.id)}>{p.name}</option>
            {/each}
            {#if can("playlists.create")}
              <option value="">New Playlist…</option>
            {/if}
          </select>
        </div>
        {#if adding.to === ""}
          <div class="grid gap-2">
            <Label for="new-playlist-name">Name of the new Playlist</Label>
            <Input id="new-playlist-name" autocomplete="off" data-1p-ignore data-lpignore="true" data-bwignore required maxlength={255} bind:value={adding.name} />
          </div>
        {/if}
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (adding = null)}>Cancel</Button>
          <Button type="submit">Add</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
