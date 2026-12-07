<script lang="ts">
  // Creates an Instance, or edits one when `instance` is given.
  import { untrack } from "svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { createInstance, editInstance, type Instance, type InstanceSettings } from "$lib/api";

  let {
    instance,
    onSaved,
    onCancel,
  }: { instance?: Instance; onSaved: (i: Instance) => void; onCancel: () => void } = $props();

  // The form edits a copy of the Instance as it was when the form opened.
  const initial = untrack(() => instance);
  const editing = initial !== undefined;
  const key = initial ? `instance-${initial.id}` : "instance-new";

  let name = $state(initial?.name ?? "");
  let nickname = $state(initial?.nickname ?? "");
  let serverAddress = $state(initial?.serverAddress ?? "");
  let serverPassword = $state("");
  let clearServerPassword = $state(false);
  let channel = $state(initial?.channel ?? "");
  let channelPassword = $state("");
  let clearChannelPassword = $state(false);
  let error = $state<string | null>(null);
  let busy = $state(false);

  // When editing, an empty password field keeps the stored password.
  function password(typed: string, clear: boolean): string | undefined {
    if (clear) return "";
    if (typed !== "" || !editing) return typed;
    return undefined;
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = null;
    const s: InstanceSettings = {
      name,
      nickname,
      serverAddress,
      channel,
      serverPassword: password(serverPassword, clearServerPassword),
      channelPassword: password(channelPassword, clearChannelPassword),
    };
    try {
      onSaved(await (initial ? editInstance(initial.id, s) : createInstance(s)));
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
</script>

<form class="grid gap-4 sm:grid-cols-2" onsubmit={submit}>
  <div class="grid gap-2">
    <Label for="{key}-name">Name</Label>
    <Input id="{key}-name" required maxlength={64} bind:value={name} />
  </div>
  <div class="grid gap-2">
    <Label for="{key}-nickname">Nickname on the Voice server</Label>
    <Input id="{key}-nickname" required minlength={3} maxlength={30} bind:value={nickname} />
  </div>
  <div class="grid gap-2">
    <Label for="{key}-address">Voice server address</Label>
    <Input id="{key}-address" required placeholder="ts.example.org:9987" bind:value={serverAddress} />
  </div>
  <div class="grid gap-2">
    <Label for="{key}-server-password">Server password</Label>
    <Input
      id="{key}-server-password"
      type="password"
      autocomplete="off"
      placeholder={instance?.hasServerPassword ? "unchanged" : "none"}
      disabled={clearServerPassword}
      bind:value={serverPassword}
    />
    {#if instance?.hasServerPassword}
      <label class="flex items-center gap-2 text-sm text-muted-foreground">
        <input type="checkbox" bind:checked={clearServerPassword} /> Remove the password
      </label>
    {/if}
  </div>
  <div class="grid gap-2">
    <Label for="{key}-channel">Channel</Label>
    <Input id="{key}-channel" placeholder="Music/Lounge" bind:value={channel} />
    <p class="text-xs text-muted-foreground">
      The channel's path, parents first. Set it: the server's default channel may be a spacer.
    </p>
  </div>
  <div class="grid gap-2">
    <Label for="{key}-channel-password">Channel password</Label>
    <Input
      id="{key}-channel-password"
      type="password"
      autocomplete="off"
      placeholder={instance?.hasChannelPassword ? "unchanged" : "none"}
      disabled={clearChannelPassword}
      bind:value={channelPassword}
    />
    {#if instance?.hasChannelPassword}
      <label class="flex items-center gap-2 text-sm text-muted-foreground">
        <input type="checkbox" bind:checked={clearChannelPassword} /> Remove the password
      </label>
    {/if}
  </div>
  {#if error}
    <p class="text-sm text-destructive sm:col-span-2" role="alert">{error}</p>
  {/if}
  {#if editing && instance?.status.state !== "disconnected"}
    <p class="text-sm text-muted-foreground sm:col-span-2">
      A connected Instance uses new settings the next time it connects.
    </p>
  {/if}
  <div class="flex gap-2 sm:col-span-2">
    <Button type="submit" disabled={busy}>{editing ? "Save" : "Create Instance"}</Button>
    <Button type="button" variant="ghost" onclick={onCancel}>Cancel</Button>
  </div>
</form>
