<script lang="ts">
  // The Host's Instances: create, edit, delete, connect, disconnect, move,
  // and what they play: now playing, the Queue and playback controls. The
  // list stays current through the Host's live events, without polling.
  import { onDestroy } from "svelte";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import ChevronUpIcon from "@lucide/svelte/icons/chevron-up";
  import XIcon from "@lucide/svelte/icons/x";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import InstanceForm from "$lib/components/instance-form.svelte";
  import {
    connectInstance,
    deleteInstance,
    disconnectInstance,
    enqueue,
    enqueueFront,
    listChannels,
    listInstances,
    moveInQueue,
    moveInstance,
    nextOnInstance,
    playOnInstance,
    removeFromQueue,
    setInstanceVolume,
    stopInstance,
    watchEvents,
    type Channel,
    type Instance,
    type InstanceState,
    type PlayingTrack,
    type QueueItem,
    type Track,
  } from "$lib/api";

  let {
    permissions,
    userId,
    tracks = [],
  }: { permissions: string[]; userId: number; tracks?: Track[] } = $props();
  // Host-wide Permissions, and those on one Instance, where Grants for that
  // Instance count too.
  const can = (p: string) => permissions.includes(p);
  const canOn = (i: Instance, p: string) => i.permissions.includes(p);
  // Whether the User may reorder and remove a Queue item. With manage Queue
  // own, an item moves only past others the User may manage.
  const mayManage = (i: Instance, it: QueueItem) =>
    canOn(i, "queue.manage.any") || (canOn(i, "queue.manage.own") && it.addedBy === userId);

  let instances = $state<Instance[] | null>(null);
  let error = $state<string | null>(null);
  // Whether live events arrive; without them the list may be out of date.
  let live = $state(true);
  let creating = $state(false);
  let editing = $state<number | null>(null);
  // The channel list of the Instance being moved.
  let moving = $state<{ id: number; channels: Channel[]; target: string; password: string } | null>(
    null,
  );

  // The Track picked to play or queue, per Instance.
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

  function replace(i: Instance) {
    const all = instances ?? [];
    instances = all.some((x) => x.id === i.id)
      ? all.map((x) => (x.id === i.id ? i : x))
      : [...all, i].sort((a, b) => a.id - b.id);
  }

  const stopWatching = watchEvents(
    (e) => {
      if (e.type === "instances") instances = e.instances;
      else if (e.type === "instance") replace(e.instance);
      else instances = (instances ?? []).filter((x) => x.id !== e.id);
    },
    (l) => (live = l),
  );
  onDestroy(stopWatching);

  async function act(f: () => Promise<unknown>) {
    error = null;
    try {
      await f();
    } catch (e) {
      show(e);
    }
  }

  // act on an Instance with a call that answers with it.
  const update = (f: () => Promise<Instance>) => act(async () => replace(await f()));

  const pickedTrack = (i: Instance) => picked[i.id] ?? tracks[0]?.id;
  const trackName = (t: PlayingTrack) => (t.artist ? `${t.artist} – ${t.title}` : t.title);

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
    act(async () => {
      await deleteInstance(i.id);
      instances = (instances ?? []).filter((x) => x.id !== i.id);
    });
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
  {#if !live}
    <p class="text-sm text-muted-foreground" role="status">
      Live updates are interrupted; reconnecting…
    </p>
  {/if}

  {#if creating}
    <Card.Root>
      <Card.Header>
        <Card.Title>New Instance</Card.Title>
        <Card.Description>It gets a fresh TeamSpeak identity of its own.</Card.Description>
      </Card.Header>
      <Card.Content>
        <InstanceForm
          onSaved={(i) => {
            creating = false;
            replace(i);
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

        {#if i.status.state !== "disconnected"}
          {@const control = canOn(i, "playback.control")}
          {@const add = canOn(i, "queue.add")}
          {@const front = canOn(i, "queue.add_front")}
          <div class="grid gap-3 text-sm">
            <div class="flex flex-wrap items-center gap-2">
              <p class="mr-auto">
                {#if i.status.playing}
                  Playing <span class="font-medium">{trackName(i.status.playing)}</span
                  >{i.status.state === "reconnecting" ? " (paused while reconnecting)" : ""}
                {:else}
                  <span class="text-muted-foreground">Nothing playing</span>
                {/if}
              </p>
              {#if control}
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!i.status.playing && i.status.queue.length === 0}
                  onclick={() => update(() => nextOnInstance(i.id))}
                >
                  Next
                </Button>
                {#if i.status.playing}
                  <Button size="sm" variant="outline" onclick={() => update(() => stopInstance(i.id))}>
                    Stop
                  </Button>
                {/if}
              {/if}
            </div>

            {#if (control || add || front) && tracks.length > 0}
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
                {#if control}
                  <Button size="sm" onclick={() => update(() => playOnInstance(i.id, pickedTrack(i)))}>
                    Play now
                  </Button>
                {/if}
                {#if add}
                  <Button
                    size="sm"
                    variant="secondary"
                    onclick={() => update(() => enqueue(i.id, pickedTrack(i)))}
                  >
                    Add to Queue
                  </Button>
                {/if}
                {#if front}
                  <Button
                    size="sm"
                    variant="secondary"
                    onclick={() => update(() => enqueueFront(i.id, pickedTrack(i)))}
                  >
                    Play next
                  </Button>
                {/if}
              </div>
            {/if}

            {#if control}
              <label class="grid w-fit gap-1">
                Volume {i.volume} %
                <input
                  class="h-9 w-40"
                  type="range"
                  min="0"
                  max="100"
                  value={i.volume}
                  onchange={(e) => update(() => setInstanceVolume(i.id, Number(e.currentTarget.value)))}
                />
              </label>
            {/if}

            <div class="grid gap-1">
              <h2 class="font-medium">Queue</h2>
              {#if i.status.queue.length === 0}
                <p class="text-muted-foreground">The Queue is empty.</p>
              {:else}
                <ol class="grid gap-1">
                  {#each i.status.queue as it, n (it.id)}
                    <li class="flex items-center gap-2">
                      <span class="w-6 text-right text-muted-foreground tabular-nums">{n + 1}.</span>
                      <span class="mr-auto">
                        {trackName(it.track)}
                        <span class="text-muted-foreground">· {it.by}</span>
                      </span>
                      {#if mayManage(i, it)}
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          aria-label="Move up"
                          disabled={n === 0 || !mayManage(i, i.status.queue[n - 1])}
                          onclick={() => update(() => moveInQueue(i.id, it.id, n))}
                        >
                          <ChevronUpIcon />
                        </Button>
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          aria-label="Move down"
                          disabled={n === i.status.queue.length - 1 ||
                            !mayManage(i, i.status.queue[n + 1])}
                          onclick={() => update(() => moveInQueue(i.id, it.id, n + 2))}
                        >
                          <ChevronDownIcon />
                        </Button>
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          aria-label="Remove from the Queue"
                          onclick={() => update(() => removeFromQueue(i.id, it.id))}
                        >
                          <XIcon />
                        </Button>
                      {/if}
                    </li>
                  {/each}
                </ol>
              {/if}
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
            <Button size="sm" onclick={() => update(() => connectInstance(i.id))}>Connect</Button>
          {:else}
            <Button size="sm" variant="outline" onclick={() => update(() => disconnectInstance(i.id))}>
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
