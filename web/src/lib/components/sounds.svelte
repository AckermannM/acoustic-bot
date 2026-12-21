<script lang="ts">
  // The Sounds on the Host: short clips for the soundboard, by name, with
  // their length, own volume and who added them. Kept current through the
  // Host's live events. With play a Sound on the Instance picked in the
  // sidebar, each plays there. With manage Sounds, Users upload, rename, set
  // the volume of and delete them. A Sound plays only where the User is:
  // Play waits, with a hint, until they are in the Instance's channel.
  // Tab reaches the rows, ↑/↓ and Home/End move between them, and Enter or
  // a double-click plays one just as its ▶ does, with the same hint,
  // countdown and errors; they do nothing while ▶ is hidden or off, and not
  // on Edit or Delete: see RowActivation.
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import PlayIcon from "@lucide/svelte/icons/play";
  import TrashIcon from "@lucide/svelte/icons/trash-2";
  import { ApiError, deleteSound, listSounds, playSound, type Sound } from "$lib/api";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import EditSoundDialog from "$lib/components/edit-sound-dialog.svelte";
  import SoundUploads from "$lib/components/sound-uploads.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import type { Instances } from "$lib/instances.svelte";
  import { secondsLeft } from "$lib/retry-after";
  import { whyNoSoundHere } from "$lib/sound-play";
  import { onSoundsChange } from "$lib/sound-events";
  import { RowActivation } from "$lib/row-activation.svelte";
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
  // Why Play is off on the target now, or null; it changes live as the
  // User joins or leaves its channel.
  const blocked = $derived(target ? whyNoSoundHere(target) : null);

  // Why the last Play failed, apart from list errors. A cooldown refusal
  // counts down to when the next Sound may start, then goes.
  let playError = $state<string | null>(null);
  let cooldownUntil = $state<number | null>(null);
  let now = $state(Date.now());
  const cooldownLeft = $derived(cooldownUntil === null ? 0 : secondsLeft(cooldownUntil, now));

  $effect(() => {
    if (cooldownUntil === null) return;
    const timer = setInterval(() => {
      now = Date.now();
      if (cooldownUntil !== null && secondsLeft(cooldownUntil, now) === 0) cooldownUntil = null;
    }, 250);
    return () => clearInterval(timer);
  });

  async function play(s: Sound) {
    if (!target || blocked) return;
    playError = null;
    cooldownUntil = null;
    try {
      instances.replace(await playSound(s.id, target.id));
    } catch (e) {
      if (e instanceof ApiError && e.code === "sound-cooldown" && e.retryAfter) {
        now = Date.now();
        cooldownUntil = now + e.retryAfter * 1000;
      } else {
        playError = e instanceof Error ? e.message : String(e);
      }
    }
  }

  // Enter and double-click on a row do what its ▶ does, while ▶ is there and on.
  const rows = new RowActivation({
    count: () => sounds?.length ?? 0,
    action: (i) => {
      const s = sounds?.[i];
      return s && target && !blocked ? () => play(s) : null;
    },
  });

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
    {#if target}
      <!-- Play's own answers, apart from the list's errors above. -->
      <div aria-live="polite">
        {#if blocked}
          <p class="text-sm text-muted-foreground">{blocked}</p>
        {:else if cooldownLeft > 0}
          <p class="text-sm text-muted-foreground">Wait {cooldownLeft} s before your next Sound.</p>
        {:else if playError}
          <p class="text-sm text-destructive" role="alert">{playError}</p>
        {/if}
      </div>
    {/if}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="text-left text-muted-foreground">
          <tr>
            {#if target}<th class="w-0 py-1 pr-2"><span class="sr-only">Play</span></th>{/if}
            <th class="w-full py-1 pr-4 font-medium">Name</th>
            <th class="py-1 pr-4 text-right font-medium whitespace-nowrap">Length</th>
            <th class="py-1 pr-4 text-right font-medium whitespace-nowrap">Volume</th>
            <th class="py-1 pr-4 font-medium whitespace-nowrap">Added by</th>
            {#if manage}<th class="py-1"><span class="sr-only">Actions</span></th>{/if}
          </tr>
        </thead>
        <tbody>
          {#each sounds as s, i (s.id)}
            <tr
              class="border-t outline-none hover:bg-muted/50 focus-visible:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
              {...rows.row(i)}
            >
              {#if target}
                <td class="py-1 pr-2">
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`Play ${s.name} on ${target.name}`}
                    title={blocked ?? `Play on ${target.name}`}
                    disabled={blocked !== null}
                    onclick={() => play(s)}
                  >
                    <PlayIcon />
                  </Button>
                </td>
              {/if}
              <td class="min-w-40 py-1 pr-4 break-words">{s.name}</td>
              <td class="py-1 pr-4 text-right tabular-nums">{formatTime(s.durationMs)}</td>
              <td class="py-1 pr-4 text-right whitespace-nowrap tabular-nums">
                {s.volume === null ? "Default" : `${s.volume} %`}
              </td>
              <td class="py-1 pr-4 whitespace-nowrap text-muted-foreground">{s.addedBy?.username ?? "—"}</td>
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
    </div>
  {/if}
</section>

{#if manage}
  <EditSoundDialog bind:this={editDialog} />
  <ConfirmDialog bind:this={confirmDialog} />
{/if}
