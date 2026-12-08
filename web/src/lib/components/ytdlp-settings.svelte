<script lang="ts">
  // yt-dlp's daily self-update, in Host settings: the version in use, how
  // the last update went, the channel and the Egress its check runs
  // through.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import {
    getYtDlp,
    listEgresses,
    saveYtDlp,
    type Egress,
    type YtDlp,
    type YtDlpChannel,
    type YtDlpOutcome,
  } from "$lib/api";

  let ytdlp = $state<YtDlp | null>(null);
  let egresses = $state<Egress[]>([]);
  let error = $state<string | null>(null);
  let busy = $state(false);
  let channel = $state<YtDlpChannel>("stable");
  // "" picks none.
  let egress = $state("");

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  function fill(y: YtDlp) {
    ytdlp = y;
    channel = y.channel;
    egress = y.egressId === null ? "" : String(y.egressId);
  }

  getYtDlp().then(fill, show);
  listEgresses().then((e) => (egresses = e), show);

  const outcomes: Record<YtDlpOutcome, string> = {
    updated: "Updated",
    up_to_date: "Up to date",
    rolled_back: "Rolled back",
    not_tested: "Not tested",
    failed: "Failed",
  };
  const when = (iso: string) => new Date(iso).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = null;
    try {
      fill(await saveYtDlp({ channel, egressId: egress === "" ? null : Number(egress) }));
      toast.success("yt-dlp settings saved");
    } catch (err) {
      show(err);
    } finally {
      busy = false;
    }
  }
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>yt-dlp updates</Card.Title>
    <Card.Description>
      Once a day the Host updates yt-dlp, checks the new version with a short extraction through the Egress picked
      here and keeps the previous version if the check fails.
    </Card.Description>
  </Card.Header>
  <Card.Content class="grid gap-6">
    {#if error}
      <p class="text-sm text-destructive" role="alert">{error}</p>
    {/if}

    {#if ytdlp}
      <dl class="grid gap-2 text-sm sm:grid-cols-[max-content_1fr] sm:gap-x-6">
        <dt class="text-muted-foreground">Version in use</dt>
        <dd>{ytdlp.version || "Unknown: yt-dlp doesn't run"}</dd>
        <dt class="text-muted-foreground">Last update</dt>
        <dd>
          {#if ytdlp.lastUpdate}
            <span class="font-medium">{outcomes[ytdlp.lastUpdate.outcome]}</span>,
            {when(ytdlp.lastUpdate.at)} ({ytdlp.lastUpdate.channel})
            <p class="text-muted-foreground">{ytdlp.lastUpdate.message}</p>
          {:else}
            None yet
          {/if}
        </dd>
      </dl>
    {/if}

    <form class="grid gap-4" onsubmit={save}>
      <fieldset class="grid gap-2">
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
      <div class="grid gap-2">
        <Label for="ytdlp-egress">Check through</Label>
        <select id="ytdlp-egress" class="h-9 rounded-md border bg-background px-2" bind:value={egress}>
          <option value="">No Egress</option>
          {#each egresses as e (e.id)}
            <option value={String(e.id)}>{e.name} ({e.owner.username})</option>
          {/each}
        </select>
        <p class="text-sm text-muted-foreground">
          On a Host with no Egress paired the check runs direct. Otherwise, if no Egress is picked or the picked one
          is offline, the update is skipped and shown as not tested.
        </p>
      </div>
      <div>
        <Button type="submit" disabled={busy}>Save</Button>
      </div>
    </form>
  </Card.Content>
</Card.Root>
