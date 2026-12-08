<script lang="ts">
  // One Egress's shares and usage log. Its owner shares it with individual
  // Users, never Roles or Guests, each with an optional daily quota, and
  // revokes shares; whoever sees the Egress (its owner, or an Owner) reads
  // who it is shared with and who used it for what in the last 30 days.
  import { formatWhen } from "$lib/format";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import {
    listEgressShares,
    listEgressUses,
    shareEgress,
    unshareEgress,
    type Egress,
    type EgressShare,
    type EgressUse,
  } from "$lib/api";

  let { egress, mine, bytes }: {
    egress: Egress;
    /** Whether the signed-in User paired it, and so may share it. */
    mine: boolean;
    bytes: (n: number) => string;
  } = $props();

  let shares = $state<EgressShare[] | null>(null);
  let uses = $state<EgressUse[] | null>(null);
  let error = $state<string | null>(null);
  let username = $state("");
  // 0 or empty is unlimited.
  let maxDownloads = $state<number | null>(null);
  let maxMB = $state<number | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  async function refresh() {
    try {
      [shares, uses] = await Promise.all([listEgressShares(egress.id), listEgressUses(egress.id)]);
    } catch (e) {
      show(e);
    }
  }
  refresh();

  async function share(e: SubmitEvent) {
    e.preventDefault();
    error = null;
    try {
      await shareEgress(egress.id, username.trim(), maxDownloads ?? 0, maxMB ?? 0);
      username = "";
      maxDownloads = maxMB = null;
    } catch (err) {
      show(err);
    }
    await refresh();
  }

  async function unshare(s: EgressShare) {
    error = null;
    try {
      await unshareEgress(egress.id, s.user.id);
    } catch (err) {
      show(err);
    }
    await refresh();
  }

  function quota(s: EgressShare): string {
    const parts = [];
    if (s.maxDownloads) parts.push(`${s.maxDownloads} downloads`);
    if (s.maxMB) parts.push(`${s.maxMB} MB`);
    return parts.length ? `up to ${parts.join(" and ")} a day` : "unlimited";
  }
</script>

<div class="grid gap-3 border-t pt-3">

  <div class="grid gap-2">
    <h3 class="font-medium">Shared with</h3>
    {#if shares && shares.length > 0}
      <ul class="grid gap-1">
        {#each shares as s (s.user.id)}
          <li class="flex flex-wrap items-center justify-between gap-2">
            <span>{s.user.username} <span class="text-muted-foreground">· {quota(s)}</span></span>
            {#if mine}
              <Button size="sm" variant="ghost" class="text-destructive" onclick={() => unshare(s)}>
                Revoke
              </Button>
            {/if}
          </li>
        {/each}
      </ul>
    {:else if shares}
      <p class="text-muted-foreground">Nobody else. Only {egress.owner.username} uses it.</p>
    {/if}

    {#if mine}
      <form class="flex flex-wrap items-end gap-2" onsubmit={share}>
        <div class="grid gap-1">
          <Label for="share-user-{egress.id}">Username</Label>
          <Input id="share-user-{egress.id}" bind:value={username} required class="w-40" />
        </div>
        <div class="grid gap-1">
          <Label for="share-downloads-{egress.id}">Downloads a day</Label>
          <Input
            id="share-downloads-{egress.id}"
            type="number"
            min="0"
            placeholder="Unlimited"
            bind:value={maxDownloads}
            class="w-32"
          />
        </div>
        <div class="grid gap-1">
          <Label for="share-mb-{egress.id}">MB a day</Label>
          <Input
            id="share-mb-{egress.id}"
            type="number"
            min="0"
            placeholder="Unlimited"
            bind:value={maxMB}
            class="w-32"
          />
        </div>
        <Button type="submit" size="sm" variant="outline">Share</Button>
      </form>
    {/if}
    {#if error}
      <p class="text-destructive" role="alert">{error}</p>
    {/if}
    {#if mine}
      <p class="text-muted-foreground">
        Sharing again with the same User changes their quota. A day is the last 24 hours.
      </p>
    {/if}
  </div>

  <div class="grid gap-2">
    <h3 class="font-medium">Used in the last 30 days</h3>
    {#if uses && uses.length > 0}
      <table class="w-full text-left">
        <thead class="text-muted-foreground">
          <tr><th class="font-normal">When</th><th class="font-normal">Who</th><th class="font-normal">Link</th><th class="text-right font-normal">Traffic</th></tr>
        </thead>
        <tbody>
          {#each uses as u, i (i)}
            <tr>
              <td class="pr-2 whitespace-nowrap">{formatWhen(u.at)}</td>
              <td class="pr-2">{u.who}</td>
              <td class="max-w-0 truncate pr-2" title={u.url}>{u.url}</td>
              <td class="text-right whitespace-nowrap">{bytes(u.bytes)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {:else if uses}
      <p class="text-muted-foreground">Not used yet.</p>
    {/if}
  </div>
</div>
