<script lang="ts">
  // The Host's Instances: create, edit, delete, connect, disconnect, move,
  // and play Tracks on them.
  import { onDestroy } from "svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import InstanceForm from "$lib/components/instance-form.svelte";
  import {
    connectInstance,
    deleteInstance,
    disconnectInstance,
    listChannels,
    listInstances,
    moveInstance,
    playOnInstance,
    setInstanceVolume,
    stopInstance,
    type Channel,
    type Instance,
    type InstanceState,
    type Track,
  } from "$lib/api";

  let { permissions, tracks = [] }: { permissions: string[]; tracks?: Track[] } = $props();
  // Host-wide Permissions, and those on one Instance, where Grants for that
  // Instance count too.
  const can = (p: string) => permissions.includes(p);
  const canOn = (i: Instance, p: string) => i.permissions.includes(p);

  let instances = $state<Instance[] | null>(null);
  let error = $state<string | null>(null);
  let creating = $state(false);
  let editing = $state<number | null>(null);
  // The channel list of the Instance being moved.
  let moving = $state<{ id: number; channels: Channel[]; target: string; password: string } | null>(
    null,
  );

  // The Track picked to play, per Instance.
  let picked = $state<Record<number, number>>({});

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  async function refresh() {
    try {
      instances = await listInstances();
    } catch (e) {
      show(e);
    }
  }
  refresh();
  // Connection status changes on its own; poll until the API's live events
  // arrive.
  const timer = setInterval(refresh, 2000);
  onDestroy(() => clearInterval(timer));

  function replace(i: Instance) {
    instances = (instances ?? []).map((x) => (x.id === i.id ? i : x));
  }

  async function act(f: () => Promise<unknown>) {
    error = null;
    try {
      await f();
    } catch (e) {
      show(e);
    }
    await refresh();
  }

  async function startMove(i: Instance) {
    await act(async () => {
      const channels = await listChannels(i.id);
      moving = { id: i.id, channels, target: i.status.channel?.id ?? "", password: "" };
    });
  }

  async function finishMove() {
    const m = moving;
    if (!m) return;
    await act(async () => {
      replace(await moveInstance(m.id, m.target, m.password));
      moving = null;
    });
  }

  function remove(i: Instance) {
    if (!window.confirm(`Delete the Instance "${i.name}"? Its TeamSpeak identity is lost for good.`))
      return;
    act(() => deleteInstance(i.id));
  }

  const stateLabel: Record<InstanceState, string> = {
    disconnected: "Disconnected",
    connecting: "Connecting…",
    connected: "Connected",
    reconnecting: "Reconnecting…",
  };
  const stateDot: Record<InstanceState, string> = {
    disconnected: "bg-muted-foreground",
    connecting: "bg-yellow-500",
    connected: "bg-green-500",
    reconnecting: "bg-yellow-500",
  };
</script>

<section class="grid gap-4">
  <div class="flex items-center justify-between">
    <h1 class="text-xl font-semibold">Instances</h1>
    {#if can("instances.manage") && !creating}
      <Button onclick={() => (creating = true)}>New Instance</Button>
    {/if}
  </div>

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if creating}
    <Card.Root>
      <Card.Header>
        <Card.Title>New Instance</Card.Title>
        <Card.Description>It gets a fresh TeamSpeak identity of its own.</Card.Description>
      </Card.Header>
      <Card.Content>
        <InstanceForm
          onSaved={() => {
            creating = false;
            refresh();
          }}
          onCancel={() => (creating = false)}
        />
      </Card.Content>
    </Card.Root>
  {/if}

  {#if instances?.length === 0 && !creating}
    <p class="text-muted-foreground">No Instances yet.</p>
  {/if}

  {#each instances ?? [] as i (i.id)}
    <Card.Root>
      <Card.Header>
        <Card.Title>{i.name}</Card.Title>
        <Card.Description>
          <span class="inline-flex items-center gap-2">
            <span class="size-2 rounded-full {stateDot[i.status.state]}" aria-hidden="true"></span>
            {stateLabel[i.status.state]}
            {#if i.status.channel}
              in <span class="font-medium">{i.status.channel.path || i.status.channel.name}</span>
            {/if}
          </span>
        </Card.Description>
      </Card.Header>
      <Card.Content class="grid gap-4">
        {#if i.status.error}
          <p class="text-sm text-destructive">{i.status.error}</p>
        {/if}
        {#if editing === i.id}
          <InstanceForm
            instance={i}
            onSaved={(saved) => {
              replace(saved);
              editing = null;
            }}
            onCancel={() => (editing = null)}
          />
        {:else}
          <dl class="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
            <dt class="text-muted-foreground">Nickname</dt>
            <dd>{i.nickname}</dd>
            <dt class="text-muted-foreground">Voice server</dt>
            <dd>{i.serverAddress}{i.hasServerPassword ? " (password set)" : ""}</dd>
            <dt class="text-muted-foreground">Channel</dt>
            <dd>
              {#if i.channelId}
                ID {i.channelId}{i.status.channel?.id === i.channelId
                  ? ` (${i.status.channel.path})`
                  : ""}
              {:else}
                {i.channel || "the Voice server's default"}
              {/if}{i.hasChannelPassword ? " (password set)" : ""}
            </dd>
            <dt class="text-muted-foreground">TeamSpeak UID</dt>
            <dd class="font-mono text-xs break-all">{i.identity}</dd>
          </dl>
        {/if}

        {#if canOn(i, "playback.control") && i.status.state !== "disconnected"}
          <div class="grid gap-2 text-sm">
            <p>
              {#if i.status.playing}
                Playing <span class="font-medium">{i.status.playing.title}</span>{i.status.state ===
                "reconnecting"
                  ? " (paused while reconnecting)"
                  : ""}
              {:else}
                <span class="text-muted-foreground">Nothing playing</span>
              {/if}
            </p>
            <div class="flex flex-wrap items-end gap-2">
              <label class="grid gap-1">
                Track
                <select
                  class="h-9 max-w-64 rounded-md border bg-background px-2 text-sm"
                  bind:value={picked[i.id]}
                >
                  {#each tracks as t (t.id)}
                    <option value={t.id}>{t.artist ? `${t.artist} – ${t.title}` : t.title}</option>
                  {/each}
                </select>
              </label>
              <Button
                size="sm"
                disabled={!tracks.length}
                onclick={() =>
                  act(async () => replace(await playOnInstance(i.id, picked[i.id] ?? tracks[0].id)))}
              >
                Play
              </Button>
              {#if i.status.playing}
                <Button
                  size="sm"
                  variant="outline"
                  onclick={() => act(async () => replace(await stopInstance(i.id)))}
                >
                  Stop
                </Button>
              {/if}
              <label class="grid gap-1">
                Volume {i.volume} %
                <input
                  class="h-9 w-40"
                  type="range"
                  min="0"
                  max="100"
                  value={i.volume}
                  onchange={(e) =>
                    act(async () =>
                      replace(await setInstanceVolume(i.id, Number(e.currentTarget.value))),
                    )}
                />
              </label>
            </div>
          </div>
        {/if}

        {#if moving?.id === i.id}
          <form
            class="flex flex-wrap items-end gap-2"
            onsubmit={(e) => {
              e.preventDefault();
              finishMove();
            }}
          >
            <label class="grid gap-1 text-sm">
              Move to
              <select
                class="h-9 rounded-md border bg-background px-2 text-sm"
                bind:value={moving.target}
              >
                {#each moving.channels as ch (ch.id)}
                  <option value={ch.id}>{ch.path}</option>
                {/each}
              </select>
            </label>
            <label class="grid gap-1 text-sm">
              Channel password
              <input
                class="h-9 rounded-md border bg-background px-2 text-sm"
                type="password"
                autocomplete="off"
                bind:value={moving.password}
              />
            </label>
            <Button type="submit" size="sm">Move</Button>
            <Button type="button" size="sm" variant="ghost" onclick={() => (moving = null)}>
              Cancel
            </Button>
          </form>
        {/if}
      </Card.Content>
      <Card.Footer class="flex flex-wrap gap-2">
        {#if canOn(i, "instance.connect")}
          {#if i.status.state === "disconnected"}
            <Button size="sm" onclick={() => act(() => connectInstance(i.id))}>Connect</Button>
          {:else}
            <Button size="sm" variant="outline" onclick={() => act(() => disconnectInstance(i.id))}>
              Disconnect
            </Button>
          {/if}
          {#if i.status.state === "connected" && moving?.id !== i.id}
            <Button size="sm" variant="outline" onclick={() => startMove(i)}>Move</Button>
          {/if}
        {/if}
        {#if canOn(i, "instance.settings") && editing !== i.id}
          <Button size="sm" variant="outline" onclick={() => (editing = i.id)}>Edit</Button>
        {/if}
        {#if can("instances.manage")}
          <Button size="sm" variant="ghost" class="text-destructive" onclick={() => remove(i)}>
            Delete
          </Button>
        {/if}
      </Card.Footer>
    </Card.Root>
  {/each}
</section>
