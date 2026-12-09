<script lang="ts">
  // Pair an app: the page an app's link opens, with its user code filled
  // in, or where the User types the code it shows. It shows the app and
  // the scopes it asks for, of which the User may keep fewer, and the
  // Instances it may use; Approve hands the app its token, Deny refuses.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import { approvePairing, denyPairing, getPairing, type Pairing, type Scope } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";
  import { scopeLabels } from "$lib/scopes";

  let {
    code,
    instances,
    onCode,
    onApproved,
  }: {
    /** The user code from the URL; "" for none yet. */
    code: string;
    instances: Instances;
    /** Puts a typed code in the URL. */
    onCode: (code: string) => void;
    onApproved: () => void;
  } = $props();

  let pairing = $state<Pairing | null>(null);
  let error = $state<string | null>(null);
  let typed = $state("");
  let kept = $state<Scope[]>([]);
  let only = $state<number[]>([]);
  let busy = $state(false);
  /** The app just denied, said so until another code is entered. */
  let denied = $state<string | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  $effect(() => {
    const c = code;
    pairing = null;
    error = null;
    if (c === "") return;
    typed = c;
    getPairing(c).then(
      (p) => {
        if (c !== code) return;
        pairing = p;
        kept = [...p.scopes];
        only = [];
      },
      (e) => {
        if (c === code) show(e);
      },
    );
  });

  const toggle = <T,>(list: T[], v: T, on: boolean) => (on ? [...list, v] : list.filter((x) => x !== v));

  function enter(e: SubmitEvent) {
    e.preventDefault();
    denied = null;
    onCode(typed.trim().toUpperCase());
  }

  async function approve() {
    if (!pairing) return;
    busy = true;
    error = null;
    try {
      const app = await approvePairing(pairing.userCode, kept, only);
      toast.success(`${app.name} is paired`, { description: "It receives its token the next time it asks." });
      onApproved();
    } catch (e) {
      show(e);
    } finally {
      busy = false;
    }
  }

  async function deny() {
    if (!pairing) return;
    busy = true;
    error = null;
    try {
      await denyPairing(pairing.userCode);
      denied = pairing.name;
      typed = "";
      onCode("");
    } catch (e) {
      show(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="grid max-w-xl gap-4">
  {#if denied}
    <p class="text-sm text-muted-foreground" role="status">{denied} was denied and gets no token.</p>
  {/if}
  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if pairing}
    <Card.Root>
      <Card.Header>
        <Card.Title>Pair {pairing.name}?</Card.Title>
        <Card.Description>
          Code <code>{pairing.userCode}</code>. Approve only if this app shows the same code. It acts for
          you within what you keep here, never with more than your own Permissions.
        </Card.Description>
      </Card.Header>
      <Card.Content class="grid gap-4">
        <fieldset class="grid gap-1 text-sm">
          <legend class="mb-1 font-medium">Scopes</legend>
          {#each scopeLabels.filter((s) => pairing!.scopes.includes(s.scope)) as s (s.scope)}
            <label class="flex items-center gap-2">
              <input
                type="checkbox"
                checked={kept.includes(s.scope)}
                onchange={(e) => (kept = toggle(kept, s.scope, e.currentTarget.checked))}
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
          <Button size="sm" disabled={busy || kept.length === 0} onclick={approve}>Approve</Button>
          <Button size="sm" variant="ghost" class="text-destructive" disabled={busy} onclick={deny}>Deny</Button>
        </div>
      </Card.Content>
    </Card.Root>
  {:else}
    <Card.Root>
      <Card.Header>
        <Card.Title>Pair an app</Card.Title>
        <Card.Description>Enter the code the app shows, such as BCDF-GHJK.</Card.Description>
      </Card.Header>
      <Card.Content>
        <form class="flex items-end gap-2" onsubmit={enter}>
          <div class="grid gap-1">
            <Label for="pair-code">Code</Label>
            <Input id="pair-code" bind:value={typed} autocomplete="off" required class="w-40 font-mono uppercase" />
          </div>
          <Button size="sm" type="submit" disabled={typed.trim() === ""}>Continue</Button>
        </form>
      </Card.Content>
    </Card.Root>
  {/if}
</section>
