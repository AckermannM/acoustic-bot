<script lang="ts">
  // yt-dlp's daily self-update, in Host settings: the version in use, how
  // the last update went, the channel and the Egress its check runs
  // through. While Egresses are off there is no Egress to pick: the check
  // runs direct, and the Host keeps the one picked for when they are back.
  import { formatWhen } from "$lib/format";
  import { ytdlpOffNote } from "$lib/features";
  import SettingsCard from "$lib/components/settings-card.svelte";
  import { Label } from "$lib/components/ui/label/index.js";
  import {
    getYtDlp,
    listEgresses,
    saveYtDlp,
    type Egress,
    type YtDlp,
    type YtDlpChannel,
    type YtDlpOutcome,
  } from "$lib/api";

  let {
    session,
    features,
    egressesOn,
  }: {
    session: { user: { id: number } };
    /** Which Feature switches are on, by key. */
    features: Record<string, boolean>;
    egressesOn: boolean;
  } = $props();

  // While the features that use yt-dlp are off it can be set up first.
  const offNote = $derived(ytdlpOffNote(features));

  let ytdlp = $state<YtDlp | null>(null);
  let egresses = $state<Egress[]>([]);
  let channel = $state<YtDlpChannel>("stable");
  // "" picks none.
  let egress = $state("");

  function fill(y: YtDlp) {
    ytdlp = y;
    channel = y.channel;
    egress = y.egressId === null ? "" : String(y.egressId);
  }

  async function load() {
    if (!egressesOn) {
      fill(await getYtDlp());
      return;
    }
    const [y, all] = await Promise.all([getYtDlp(), listEgresses()]);
    fill(y);
    // The check uses the Egress as the picking Owner's: only one they
    // paired or that is shared with them.
    egresses = all.filter((e) => e.owner.id === session.user.id || e.sharedWithYou);
  }

  const outcomes: Record<YtDlpOutcome, string> = {
    updated: "Updated",
    up_to_date: "Up to date",
    rolled_back: "Rolled back",
    not_tested: "Not tested",
    failed: "Failed",
  };
</script>

<SettingsCard
  id="ytdlp"
  title="yt-dlp updates"
  saved="yt-dlp settings saved"
  {load}
  save={async () => fill(await saveYtDlp({ channel, egressId: egress === "" ? null : Number(egress) }))}
>
  {#snippet description()}
    {#if egressesOn}
      Once a day the Host updates yt-dlp, checks the new version with a short extraction through the Egress picked
      here and keeps the previous version if the check fails.
    {:else}
      Once a day the Host updates yt-dlp, checks the new version with a short extraction and keeps the previous
      version if the check fails.
    {/if}
  {/snippet}
  {#snippet intro()}
    {#if offNote}
      <p class="text-sm text-muted-foreground" role="note">{offNote}</p>
    {/if}
    {#if ytdlp}
      <dl class="grid gap-2 text-sm sm:grid-cols-[max-content_1fr] sm:gap-x-6">
        <dt class="text-muted-foreground">Version in use</dt>
        <dd>{ytdlp.version || "Unknown: yt-dlp doesn't run"}</dd>
        <dt class="text-muted-foreground">Last update</dt>
        <dd>
          {#if ytdlp.lastUpdate}
            <span class="font-medium">{outcomes[ytdlp.lastUpdate.outcome]}</span>,
            {formatWhen(ytdlp.lastUpdate.at)} ({ytdlp.lastUpdate.channel})
            <p class="text-muted-foreground">{ytdlp.lastUpdate.message}</p>
          {:else}
            None yet
          {/if}
        </dd>
      </dl>
    {/if}
  {/snippet}
  {#snippet fields()}
    <fieldset class="grid content-start gap-2">
      <legend class="mb-2 text-sm font-medium">Channel</legend>
      <label class="flex items-center gap-2 text-sm">
        <input type="radio" name="ytdlp-channel" value="stable" bind:group={channel} />
        Stable
      </label>
      <label class="flex items-center gap-2 text-sm">
        <input type="radio" name="ytdlp-channel" value="nightly" bind:group={channel} />
        Nightly: fixes sooner, but less tested
      </label>
    </fieldset>
    {#if egressesOn}
      <div class="grid gap-2">
        <Label for="ytdlp-egress">Check through</Label>
        <select id="ytdlp-egress" class="h-9 rounded-md border bg-background px-2" bind:value={egress}>
          <option value="">No Egress</option>
          {#each egresses as e (e.id)}
            <option value={String(e.id)}>{e.name} ({e.owner.username})</option>
          {/each}
        </select>
        <p class="text-sm text-muted-foreground">
          Only an Egress you paired or that is shared with you can be picked. On a Host with no Egress paired the
          check runs direct. Otherwise, if no Egress is picked or the picked one is offline or paused, the update is
          skipped, shown as not tested and tried again an hour later.
        </p>
      </div>
    {/if}
  {/snippet}
</SettingsCard>
