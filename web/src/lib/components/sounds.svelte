<script lang="ts">
  // The Sounds on the Host: short clips for the soundboard, by name, with
  // their length, own volume and who added them. Kept current through the
  // Host's live events. With play a Sound on the Instance picked in the
  // sidebar, each plays there. With manage Sounds, Users upload, rename, set
  // the volume of and delete them.
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import PlayIcon from "@lucide/svelte/icons/play";
  import TrashIcon from "@lucide/svelte/icons/trash-2";
  import { deleteSound, listSounds, playSound, type Sound } from "$lib/api";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import EditSoundDialog from "$lib/components/edit-sound-dialog.svelte";
  import SoundUploads from "$lib/components/sound-uploads.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import type { Instances } from "$lib/instances.svelte";
  import { onSoundsChange } from "$lib/sound-events";
  import { formatTime } from "$lib/utils";

  let {
    instances,
    manage = false,
  }: {
    instances: Instances;
    /** Whether the User may manage Sounds: upload, edit and delete them. */
    manage?: boolean;
  } = $props();

  let sounds = $state<Sound[] | null>(null);
  let error = $state<string | null>(null);
  let editDialog = $state<EditSoundDialog>();
  let confirmDialog = $state<ConfirmDialog>();

  // The Instance a Play button plays on, if the User may play a Sound there.
  const target = $derived(instances.selected?.permissions.includes("sounds.play") ? instances.selected : null);

  async function play(s: Sound) {
    if (!target) return;
    error = null;
    try {
      instances.replace(await playSound(s.id, target.id));
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function refresh() {
    try {
      sounds = await listSounds();
      error = null;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  refresh();
  $effect(() => onSoundsChange(refresh));

  async function remove(s: Sound) {
    const yes = await confirmDialog?.ask({
      title: `Delete ${s.name}?`,
      description: "The Sound is gone for everyone. If it is playing now, it plays to its end.",
      action: "Delete",
    });
    if (!yes) return;
    try {
      await deleteSound(s.id);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Sounds</h1>
  {#if manage}
    <SoundUploads />
  {/if}
  {#if error}
    <p class="text-destructive" role="alert">{error}</p>
  {/if}
  {#if sounds === null}
    {#if !error}<p class="text-muted-foreground">Loading…</p>{/if}
  {:else if sounds.length === 0}
    <p class="text-muted-foreground">There are no Sounds yet.</p>
  {:else}
    <table class="w-full text-sm">
      <thead class="text-left text-muted-foreground">
        <tr>
          {#if target}<th class="w-0 py-1 pr-2"><span class="sr-only">Play</span></th>{/if}
          <th class="py-1 pr-4 font-medium">Name</th>
          <th class="py-1 pr-4 text-right font-medium">Length</th>
          <th class="py-1 pr-4 text-right font-medium">Volume</th>
          <th class="py-1 pr-4 font-medium">Added by</th>
          {#if manage}<th class="py-1"><span class="sr-only">Actions</span></th>{/if}
        </tr>
      </thead>
      <tbody>
        {#each sounds as s (s.id)}
          <tr class="border-t">
            {#if target}
              <td class="py-1 pr-2">
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Play ${s.name} on ${target.name}`}
                  title={target.status.state === "disconnected" ? `${target.name} isn't connected` : `Play on ${target.name}`}
                  disabled={target.status.state === "disconnected"}
                  onclick={() => play(s)}
                >
                  <PlayIcon />
                </Button>
              </td>
            {/if}
            <td class="py-1 pr-4">{s.name}</td>
            <td class="py-1 pr-4 text-right tabular-nums">{formatTime(s.durationMs)}</td>
            <td class="py-1 pr-4 text-right tabular-nums">{s.volume === null ? "Default" : `${s.volume} %`}</td>
            <td class="py-1 pr-4 text-muted-foreground">{s.addedBy?.username ?? "—"}</td>
            {#if manage}
              <td class="py-1 text-right whitespace-nowrap">
                <Button size="icon-xs" variant="ghost" aria-label="Edit {s.name}" onclick={() => editDialog?.start(s)}>
                  <PencilIcon />
                </Button>
                <Button size="icon-xs" variant="ghost" aria-label="Delete {s.name}" onclick={() => remove(s)}>
                  <TrashIcon />
                </Button>
              </td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</section>

{#if manage}
  <EditSoundDialog bind:this={editDialog} />
  <ConfirmDialog bind:this={confirmDialog} />
{/if}
