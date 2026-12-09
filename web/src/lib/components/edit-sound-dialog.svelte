<script lang="ts">
  // Renaming a Sound and setting its own volume, 1 to 100 %, or blank for
  // the default.
  import { editSound, type Sound } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";

  let editing = $state<{ sound: Sound; name: string; volume: number | null } | null>(null);
  let error = $state<string | null>(null);

  /** Opens the dialog for s. */
  export function start(s: Sound) {
    editing = { sound: s, name: s.name, volume: s.volume };
    error = null;
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const ed = editing;
    if (!ed) return;
    // An emptied number input binds as null or undefined: the default.
    const volume = typeof ed.volume === "number" ? ed.volume : null;
    try {
      await editSound(ed.sound.id, { name: ed.name, volume });
      editing = null;
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    }
  }
</script>

<Dialog.Root open={editing !== null} onOpenChange={(o) => !o && (editing = null)}>
  <Dialog.Content>
    {#if editing}
      <form class="grid gap-4" onsubmit={save}>
        <Dialog.Header>
          <Dialog.Title>Edit Sound</Dialog.Title>
          <Dialog.Description>Leave the volume blank to play it at the default.</Dialog.Description>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="sound-name">Name</Label>
          <Input id="sound-name" required maxlength={255} bind:value={editing.name} />
        </div>
        <div class="grid gap-2">
          <Label for="sound-volume">Volume (%)</Label>
          <Input id="sound-volume" type="number" min={1} max={100} step={1} bind:value={editing.volume} />
        </div>
        {#if error}
          <p class="text-sm text-destructive" role="alert">{error}</p>
        {/if}
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (editing = null)}>Cancel</Button>
          <Button type="submit">Save</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
