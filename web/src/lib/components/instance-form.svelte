<script lang="ts">
  // Creates an Instance, or edits one when `instance` is given.
  import { untrack } from "svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import {
    createInstance,
    editInstance,
    listChannels,
    type Channel,
    type Instance,
    type InstanceSettings,
  } from "$lib/api";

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
  // The channel is given by path or by ID; the other is sent empty.
  let channelBy = $state<"path" | "id">(initial?.channelId ? "id" : "path");
  let channel = $state(initial?.channel ?? "");
  let channelId = $state(initial?.channelId ?? "");
  // A connected Instance offers the Voice server's channels to pick from.
  let channels = $state<Channel[]>([]);
  if (initial?.status.state === "connected") {
    listChannels(initial.id).then(
      (c) => (channels = c),
      () => {}, // no list: the fields still work
    );
  }

  function pick(e: Event) {
    const id = (e.currentTarget as HTMLSelectElement).value;
    if (!id) return;
    channelBy = "id";
    channelId = id;
  }
  let commandPrefix = $state(initial?.commandPrefix ?? "!");
  let nowPlayingInChat = $state(initial?.nowPlayingInChat ?? false);
  let nowPlayingInDescription = $state(initial?.nowPlayingInDescription ?? false);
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
      channel: channelBy === "path" ? channel : "",
      channelId: channelBy === "id" ? channelId : "",
      serverPassword: password(serverPassword, clearServerPassword),
      channelPassword: password(channelPassword, clearChannelPassword),
      commandPrefix,
      nowPlayingInChat,
      nowPlayingInDescription,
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
    <div class="flex gap-2">
      <select
        class="h-9 rounded-md border bg-background px-2 text-sm"
        aria-label="Give the channel by"
        bind:value={channelBy}
      >
        <option value="path">Path</option>
        <option value="id">ID</option>
      </select>
      {#if channelBy === "path"}
        <Input id="{key}-channel" placeholder="Music/Lounge" bind:value={channel} />
      {:else}
        <Input id="{key}-channel" inputmode="numeric" pattern="[0-9]*" placeholder="12" bind:value={channelId} />
      {/if}
    </div>
    {#if channels.length > 0}
      <select
        class="h-9 rounded-md border bg-background px-2 text-sm"
        aria-label="Pick a channel from the Voice server"
        onchange={pick}
      >
        <option value="">Pick from the Voice server…</option>
        {#each channels as ch (ch.id)}
          <option value={ch.id} selected={channelBy === "id" && ch.id === channelId}>{ch.path}</option>
        {/each}
      </select>
    {/if}
    <p class="text-xs text-muted-foreground">
      A path names parents first; an ID stays right when the channel is renamed. Set one: the Voice
      server's default channel may be a spacer.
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
  <div class="grid gap-2">
    <Label for="{key}-prefix">Command prefix</Label>
    <Input
      id="{key}-prefix"
      required
      maxlength={8}
      pattern="\S+"
      class="w-24"
      bind:value={commandPrefix}
    />
    <p class="text-xs text-muted-foreground">
      Chat commands start with it, such as {commandPrefix || "!"}help.
    </p>
  </div>
  <fieldset class="grid gap-2">
    <legend class="mb-2 text-sm font-medium">When a Track starts</legend>
    <label class="flex items-center gap-2 text-sm">
      <input type="checkbox" bind:checked={nowPlayingInChat} /> Announce it in the channel's chat
    </label>
    <label class="flex items-center gap-2 text-sm">
      <input type="checkbox" bind:checked={nowPlayingInDescription} /> Show it in the Instance's
      description on the Voice server
    </label>
  </fieldset>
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
