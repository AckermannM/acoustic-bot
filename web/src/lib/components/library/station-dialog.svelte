<script lang="ts">
  // Adding a Station, a saved link to a live audio stream such as internet
  // radio, or editing one's name and link. Nothing is downloaded: the
  // Library keeps only the link, and Instances play from it live.
  import { createStation, editStation, type Station } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";

  let {
    change,
  }: {
    /** Runs a change to the Library and reports whether it worked. */
    change: (f: () => Promise<unknown>, done?: string) => Promise<boolean>;
  } = $props();

  // The Station being edited, or the folder a new one goes into, with
  // what the form holds.
  let editing = $state<
    { station: Station | null; folderId: number | null; folderName: string; name: string; url: string } | null
  >(null);

  /** Opens the dialog to add a Station to a folder (null: the top), named folderName. */
  export function add(folderId: number | null, folderName: string) {
    editing = { station: null, folderId, folderName, name: "", url: "" };
  }

  /** Opens the dialog to edit s. */
  export function edit(s: Station) {
    editing = { station: s, folderId: s.folderId, folderName: "", name: s.name, url: s.url };
  }

  // The browser's own word for a link that doesn't match is too vague.
  function explainLink(e: Event & { currentTarget: HTMLInputElement }) {
    const el = e.currentTarget;
    el.setCustomValidity("");
    if (el.validity.patternMismatch) el.setCustomValidity("A Station's link starts with http:// or https://.");
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const ed = editing;
    if (!ed) return;
    const { station, folderId, name, url } = ed;
    const ok = station
      ? await change(() => editStation(station.id, { name, url }))
      : await change(() => createStation(name, url, folderId), "Station added");
    if (ok) editing = null;
  }
</script>

<Dialog.Root open={editing !== null} onOpenChange={(o) => !o && (editing = null)}>
  <Dialog.Content>
    {#if editing}
      <form class="grid gap-4" onsubmit={save}>
        <Dialog.Header>
          <Dialog.Title>{editing.station ? "Edit Station" : "Add a Station"}</Dialog.Title>
          <Dialog.Description>
            {editing.station
              ? "Where it plays now, it plays on from the link it started with."
              : `A link to a live audio stream, such as internet radio, kept in ${editing.folderName}. It plays live and is never downloaded.`}
          </Dialog.Description>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="station-name">Name</Label>
          <Input id="station-name" required maxlength={255} bind:value={editing.name} />
        </div>
        <div class="grid gap-2">
          <Label for="station-url">Link</Label>
          <Input
            id="station-url"
            type="url"
            required
            maxlength={2048}
            pattern="https?://.+"
            placeholder="https://"
            oninput={explainLink}
            bind:value={editing.url}
          />
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (editing = null)}>Cancel</Button>
          <Button type="submit">{editing.station ? "Save" : "Add"}</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
