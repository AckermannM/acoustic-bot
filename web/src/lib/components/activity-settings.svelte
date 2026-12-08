<script lang="ts">
  // The activity log's retention, a Host setting: how many days entries
  // are kept. Older ones go as soon as it is saved.
  import SettingsCard from "$lib/components/settings-card.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { getActivitySettings, saveActivitySettings } from "$lib/api";

  let retentionDays = $state(30);
</script>

<SettingsCard
  title="Activity log"
  saved="Activity log retention saved"
  formClass="flex flex-wrap items-end gap-4"
  load={async () => ({ retentionDays } = await getActivitySettings())}
  save={async () => ({ retentionDays } = await saveActivitySettings({ retentionDays }))}
>
  {#snippet description()}
    How long the activity log keeps who changed what. Older entries go as soon as you save a shorter time.
  {/snippet}
  {#snippet fields()}
    <div class="grid gap-2">
      <Label for="activity-retention">Keep entries for (days)</Label>
      <Input id="activity-retention" type="number" min={1} max={3650} step={1} required bind:value={retentionDays} />
    </div>
  {/snippet}
</SettingsCard>
