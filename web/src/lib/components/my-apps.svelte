<script lang="ts">
  // My apps: the Companion Apps the signed-in User authorised, with their
  // scopes, Instances and last use, each revoked on its own; and a
  // personal token for a script or a generic HTTP tool, shown once.
  import { formatWhen } from "$lib/format";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import { createPersonalToken, listApps, revokeApp, type App, type Scope } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";

  let { instances }: { instances: Instances } = $props();

  const scopes: { scope: Scope; label: string }[] = [
    { scope: "sounds:read", label: "List the Sounds" },
    { scope: "sounds:play", label: "Play and stop Sounds" },
    { scope: "playback:read", label: "See the Instances, what plays and the Queue" },
    { scope: "playback:control", label: "Pause, skip, seek, set volume and queue Tracks" },
  ];
  const apiDocs = "https://github.com/AckermannM/acoustic-bot/blob/main/docs/companion-app-api.md";

  let apps = $state<App[] | null>(null);
  let error = $state<string | null>(null);
  let creating = $state(false);
  let name = $state("");
  let picked = $state<Scope[]>([]);
  let only = $state<number[]>([]);
  /** The token just created, shown until the User leaves the page or dismisses it. */
  let created = $state<{ name: string; token: string } | null>(null);
  let confirmDialog = $state<ConfirmDialog>();

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  async function refresh() {
    try {
      apps = await listApps();
    } catch (e) {
      show(e);
    }
  }
  refresh();

  const toggle = <T,>(list: T[], v: T, on: boolean) => (on ? [...list, v] : list.filter((x) => x !== v));

  async function create(e: SubmitEvent) {
    e.preventDefault();
    error = null;
    try {
      const app = await createPersonalToken(name.trim(), picked, only);
      created = { name: app.name, token: app.token };
      creating = false;
      name = "";
      picked = [];
      only = [];
    } catch (err) {
      show(err);
    }
    await refresh();
  }

  async function revoke(a: App) {
    const yes = await confirmDialog?.ask({
      title: `Revoke ${a.name}?`,
      description: "Its token stops working at once. To use the app again, authorise it anew.",
      action: "Revoke",
    });
    if (!yes) return;
    error = null;
    try {
      await revokeApp(a.id);
    } catch (err) {
      show(err);
    }
    await refresh();
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success("Token copied");
    } catch (e) {
      show(e);
    }
  }

  const instanceNames = (ids: number[] | null) =>
    ids === null
      ? "All Instances"
      : ids.length === 0
        ? "No Instance"
        : ids.map((id) => instances.list?.find((i) => i.id === id)?.name ?? `#${id}`).join(", ");
</script>

<section class="grid gap-4">
  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if created}
    <Card.Root>
      <Card.Header>
        <Card.Title>Token for {created.name}</Card.Title>
        <Card.Description>
          Copy it now: it is shown only this once. Anyone who has it acts for you within its scopes.
        </Card.Description>
      </Card.Header>
      <Card.Content class="grid gap-2">
        <code class="rounded-md border p-2 text-sm break-all select-all">{created.token}</code>
        <div class="flex gap-2">
          <Button size="sm" onclick={() => copy(created!.token)}>Copy</Button>
          <Button size="sm" variant="ghost" onclick={() => (created = null)}>Done</Button>
        </div>
      </Card.Content>
    </Card.Root>
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title>My apps</Card.Title>
      <Card.Description>
        Apps such as a Stream Deck act for you with these grants, never with more than your own
        Permissions. Revoke one you no longer use. <a class="underline" href={apiDocs} target="_blank" rel="noreferrer">API docs</a>
      </Card.Description>
    </Card.Header>
    <Card.Content class="grid gap-4">
      {#if apps && apps.length > 0}
        <ul class="grid gap-3 text-sm">
          {#each apps as a (a.id)}
            <li class="flex items-start justify-between gap-2">
              <div class="grid gap-0.5">
                <span class="font-medium">
                  {a.name}
                  <span class="text-muted-foreground font-normal">
                    · {a.kind === "personal" ? "Personal token" : "Paired"}
                  </span>
                </span>
                <span>{a.scopes.join(", ")} · {instanceNames(a.instances)}</span>
                <span class="text-muted-foreground">
                  Authorised {formatWhen(a.createdAt)} · {a.lastUsedAt ? `last used ${formatWhen(a.lastUsedAt)}` : "never used"}
                </span>
              </div>
              <Button size="sm" variant="ghost" class="text-destructive" onclick={() => revoke(a)}>Revoke</Button>
            </li>
          {/each}
        </ul>
      {:else if apps}
        <p class="text-sm text-muted-foreground">No apps authorised yet.</p>
      {/if}

      {#if creating}
        <form class="grid gap-3 rounded-md border p-3" onsubmit={create}>
          <div class="grid gap-1">
            <Label for="app-name">Name</Label>
            <Input id="app-name" bind:value={name} maxlength={64} required class="w-64" />
          </div>
          <fieldset class="grid gap-1 text-sm">
            <legend class="mb-1 font-medium">Scopes</legend>
            {#each scopes as s (s.scope)}
              <label class="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={picked.includes(s.scope)}
                  onchange={(e) => (picked = toggle(picked, s.scope, e.currentTarget.checked))}
                />
                <code>{s.scope}</code>
                <span class="text-muted-foreground">{s.label}</span>
              </label>
            {/each}
          </fieldset>
          {#if instances.list && instances.list.length > 0}
            <fieldset class="grid gap-1 text-sm">
              <legend class="mb-1 font-medium">Instances</legend>
              <p class="text-muted-foreground">None picked: every Instance.</p>
              {#each instances.list as i (i.id)}
                <label class="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={only.includes(i.id)}
                    onchange={(e) => (only = toggle(only, i.id, e.currentTarget.checked))}
                  />
                  {i.name}
                </label>
              {/each}
            </fieldset>
          {/if}
          <div class="flex gap-2">
            <Button size="sm" type="submit" disabled={picked.length === 0 || name.trim() === ""}>Create token</Button>
            <Button size="sm" variant="ghost" onclick={() => (creating = false)}>Cancel</Button>
          </div>
        </form>
      {:else}
        <div>
          <Button size="sm" onclick={() => (creating = true)}>Create a personal token</Button>
        </div>
      {/if}
    </Card.Content>
  </Card.Root>
</section>

<ConfirmDialog bind:this={confirmDialog} />
