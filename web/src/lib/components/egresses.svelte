<script lang="ts">
  // Residential Egresses: pair one with Add egress, see whether each is
  // connected and how much it carried, test it with a short yt-dlp check,
  // pause it, share it, read its usage log and revoke it. A User sees their
  // own and those shared with them, which they may test; an Owner sees,
  // pauses and revokes every one, but tests only those they may use.
  // Tests go through the same rules as any job, into the usage log.
  import { egressImage } from "$lib/egress-image";
  import { formatWhen } from "$lib/format";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import EgressDetails from "$lib/components/egress-details.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import {
    createEgressPairing,
    listEgresses,
    revokeEgress,
    setEgressPaused,
    testEgress,
    type Egress,
    type EgressCheck,
    type EgressPairing,
    type Session,
  } from "$lib/api";

  // The Host's version, from /about: Add egress names the same version's image.
  let { session, hostVersion }: { session: Session; hostVersion: string | undefined } = $props();

  let egresses = $state<Egress[] | null>(null);
  let error = $state<string | null>(null);
  let name = $state("Home");
  let pairing = $state<EgressPairing | null>(null);
  // How many Egresses there were when the pairing token was shown.
  let pairedBefore = 0;
  let checks = $state<Record<number, EgressCheck | "running">>({});
  // The Egresses whose shares and usage log are open.
  let open = $state<Record<number, boolean>>({});

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  async function refresh() {
    try {
      egresses = await listEgresses();
    } catch (e) {
      show(e);
    }
  }
  refresh();

  // Connection state and traffic change on their own: look again now and
  // then, and often while a new Egress is being paired.
  $effect(() => {
    const timer = setInterval(
      async () => {
        if (pairing && Date.now() > new Date(pairing.expiresAt).getTime()) pairing = null;
        await refresh();
        if (pairing && egresses && egresses.filter((e) => e.connected).length > pairedBefore) {
          pairing = null;
        }
      },
      pairing ? 2000 : 10000,
    );
    return () => clearInterval(timer);
  });

  async function add(e: SubmitEvent) {
    e.preventDefault();
    error = null;
    try {
      pairedBefore = egresses?.filter((e) => e.connected).length ?? 0;
      pairing = await createEgressPairing(name.trim());
    } catch (e) {
      show(e);
    }
  }

  async function test(e: Egress) {
    error = null;
    checks[e.id] = "running";
    try {
      checks[e.id] = await testEgress(e.id);
    } catch (err) {
      delete checks[e.id];
      show(err);
    }
    await refresh();
  }

  async function setPaused(e: Egress, paused: boolean) {
    error = null;
    try {
      await setEgressPaused(e.id, paused);
    } catch (err) {
      show(err);
    }
    await refresh();
  }

  async function revoke(e: Egress) {
    const yes = await confirmDialog?.ask({
      title: `Revoke ${e.name}?`,
      description:
        "It disconnects and its credential stops working. To use that home connection again, pair it anew.",
      action: "Revoke",
    });
    if (!yes) return;
    error = null;
    try {
      await revokeEgress(e.id);
    } catch (err) {
      show(err);
    }
    await refresh();
  }

  const command = (p: EgressPairing) =>
    [
      "docker run -d --name acoustic-bot-egress --restart unless-stopped \\",
      `  -e ACOUSTIC_URL=${location.origin} \\`,
      `  -e ACOUSTIC_PAIRING_TOKEN=${p.token} \\`,
      "  -v acoustic-bot-egress:/data \\",
      `  ${egressImage(hostVersion)}`,
    ].join("\n");


  const egressDocs = "https://github.com/AckermannM/acoustic-bot/blob/main/docs/egress.md";

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success("Command copied");
    } catch (e) {
      show(e);
    }
  }

  function bytes(n: number): string {
    const units = ["B", "KB", "MB", "GB", "TB"];
    let i = 0;
    while (n >= 1000 && i < units.length - 1) {
      n /= 1000;
      i++;
    }
    return `${i === 0 ? n : n.toFixed(1)} ${units[i]}`;
  }

  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">
  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title>Egresses</Card.Title>
      <Card.Description>
        An Egress runs on a home network and carries the Host's yt-dlp downloads out through that
        connection, so YouTube sees a home address instead of the Host's. It only dials out: no port
        forwarding at home.
      </Card.Description>
    </Card.Header>
    <Card.Content class="grid gap-4">
      {#if egresses && egresses.length > 0}
        <ul class="grid gap-3">
          {#each egresses as e (e.id)}
            {@const check = checks[e.id]}
            <li class="grid gap-1 rounded-md border p-3 text-sm">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex min-w-0 items-center gap-2">
                  <span
                    class={[
                      "size-2 shrink-0 rounded-full",
                      e.paused ? "bg-amber-500" : e.connected ? "bg-green-600" : "bg-muted-foreground/50",
                    ]}
                    aria-hidden="true"
                  ></span>
                  <span class="font-medium">{e.name}</span>
                  {#if e.owner.id !== session.user.id}
                    <span class="text-muted-foreground">
                      · {e.owner.username}'s{e.sharedWithYou ? ", shared with you" : ""}
                    </span>
                  {/if}
                </div>
                <div class="flex flex-wrap gap-1">
                  {#if e.owner.id === session.user.id || e.sharedWithYou}
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={!e.connected || check === "running"}
                      onclick={() => test(e)}
                    >
                      {check === "running" ? "Testing…" : "Test"}
                    </Button>
                  {/if}
                  {#if e.owner.id === session.user.id || session.user.owner}
                    <Button size="sm" variant="outline" onclick={() => setPaused(e, !e.paused)}>
                      {e.paused ? "Resume" : "Pause"}
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-expanded={!!open[e.id]}
                      onclick={() => (open[e.id] = !open[e.id])}
                    >
                      {open[e.id] ? "Hide details" : "Sharing and usage"}
                    </Button>
                    <Button size="sm" variant="ghost" class="text-destructive" onclick={() => revoke(e)}>
                      Revoke
                    </Button>
                  {/if}
                </div>
              </div>
              <p class="text-muted-foreground">
                {#if e.paused}
                  Paused: it carries no new download ·
                {/if}
                {#if e.connected}
                  Connected
                {:else if e.lastSeenAt}
                  Offline, last seen {formatWhen(e.lastSeenAt)}
                {:else}
                  Not connected yet
                {/if}
                · {bytes(e.bytesDown)} down, {bytes(e.bytesUp)} up
              </p>
              {#if check && check !== "running"}
                <p class={check.ok ? "text-green-700 dark:text-green-500" : "text-destructive"} role="status">
                  {check.ok ? "Works:" : "Failed:"}
                  {check.message}
                </p>
              {/if}
              {#if open[e.id]}
                <EgressDetails egress={e} mine={e.owner.id === session.user.id} {bytes} />
              {/if}
            </li>
          {/each}
        </ul>
      {:else if egresses}
        <p class="text-sm text-muted-foreground">No Egress paired yet.</p>
      {/if}

      {#if session.permissions.includes("egress.pair")}
        {#if pairing}
          {@const cmd = command(pairing)}
          <div class="grid gap-2 rounded-md border p-3 text-sm">
            <p>
              Start the Egress at home with this command. The token works once, until
              {formatWhen(pairing.expiresAt)}; the Egress then keeps its own credential in its volume.
            </p>
            <pre class="overflow-x-auto rounded bg-muted p-2 text-xs select-all">{cmd}</pre>
            <div>
              <Button size="sm" variant="outline" onclick={() => copy(cmd)}>Copy command</Button>
            </div>
            <p class="text-muted-foreground">
              Waiting for it to connect… See the
              <a class="underline underline-offset-4 hover:text-foreground" href={egressDocs} target="_blank" rel="noreferrer"
                >Egress docs</a>
              for running it in a Proxmox LXC or VM, or as a plain binary with systemd.
            </p>
          </div>
        {/if}
        <form class="flex flex-wrap items-end gap-2" onsubmit={add}>
          <div class="grid gap-1">
            <Label for="egress-name">Name</Label>
            <Input id="egress-name" bind:value={name} maxlength={64} required class="w-48" />
          </div>
          <Button type="submit" size="sm">{pairing ? "New token" : "Add egress"}</Button>
        </form>
      {/if}
    </Card.Content>
  </Card.Root>
</section>

<ConfirmDialog bind:this={confirmDialog} />
