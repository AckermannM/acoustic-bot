<script lang="ts">
  // The soundboard's Host settings: the longest Sound an upload may add,
  // which binds uploads only, and each User's cooldown between Sounds.
  import SettingsCard from "$lib/components/settings-card.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { getSoundboardSettings, saveSoundboardSettings } from "$lib/api";

  let maxLengthSeconds = $state(15);
  let cooldownSeconds = $state(3);
</script>

<SettingsCard
  title="Soundboard"
  saved="Soundboard settings saved"
  formClass="flex flex-wrap items-end gap-4"
  load={async () => ({ maxLengthSeconds, cooldownSeconds } = await getSoundboardSettings())}
  save={async () =>
    ({ maxLengthSeconds, cooldownSeconds } = await saveSoundboardSettings({ maxLengthSeconds, cooldownSeconds }))}
>
  {#snippet description()}
    An uploaded Sound may be at most this long; a longer file is rejected, never cut. Sounds already added, imported
    ones included, play whatever their length. After starting a Sound, each User waits the cooldown before their next
    one, on any Instance; 0 turns it off.
  {/snippet}
  {#snippet fields()}
    <div class="grid gap-2">
      <Label for="sound-max-length">Maximum Sound length (seconds)</Label>
      <Input id="sound-max-length" type="number" min={1} max={60} step={1} required bind:value={maxLengthSeconds} />
    </div>
    <div class="grid gap-2">
      <Label for="sound-cooldown">Cooldown between Sounds (seconds)</Label>
      <Input id="sound-cooldown" type="number" min={0} max={60} step={1} required bind:value={cooldownSeconds} />
    </div>
  {/snippet}
</SettingsCard>
