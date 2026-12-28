<script lang="ts">
  // The Instance picked in the sidebar: edit, delete, connect, disconnect
  // and move; and the form for a new Instance. The player bar has its
  // playback controls, the Queue page its Queue, and the Library plays and
  // queues Tracks.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import InstanceForm from "$lib/components/instance-form.svelte";
  import {
    connectInstance,
    deleteInstance,
    disconnectInstance,
    listChannels,
    moveInstance,
    type Channel,
    type Instance,
  } from "$lib/api";

  import { stateDot, type Instances } from "$lib/instances.svelte";
  import { canJoin, channelLabel, stateLabel } from "$lib/connection";
  import { platforms } from "$lib/instance-settings";

  let { instances, permissions }: { instances: Instances; permissions: string[] } = $props();
  // Host-wide Permissions, and those on one Instance, where Grants for that
  // Instance count too.
  const can = (p: string) => permissions.includes(p);
  const canOn = (i: Instance, p: string) => i.permissions.includes(p);

  let error = $state<string | null>(null);
  let editing = $state<number | null>(null);
  // The channel list of the Instance being moved.
  let moving = $state<{ id: number; channels: Channel[]; target: string; password: string } | null>(
    null,
  );

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  const replace = (i: Instance) => instances.replace(i);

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

  async function remove(i: Instance) {
    const yes = await confirmDialog?.ask({
      title: `Delete the Instance "${i.name}"?`,
      description: platforms[i.platform].botAccounts
        ? `Its bot account stays on ${platforms[i.platform].name}.`
        : "Its TeamSpeak identity is lost for good.",
      action: "Delete",
    });
    if (!yes) return;
    act(async () => {
      await deleteInstance(i.id);
      instances.remove(i.id);
    });
  }


  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">

  {#if error ?? instances.error}
    <p class="text-sm text-destructive" role="alert">{error ?? instances.error}</p>
  {/if}
  {#if !instances.live}
    <p class="text-sm text-muted-foreground" role="status">
      Live updates are interrupted; reconnecting…
    </p>
  {/if}

  {#if instances.creating}
    <Card.Root>
      <Card.Header>
        <Card.Title>New Instance</Card.Title>
      </Card.Header>
      <Card.Content>
        <InstanceForm
          onSaved={(i) => {
            instances.creating = false;
            replace(i);
            instances.select(i.id);
          }}
          onCancel={() => (instances.creating = false)}
        />
      </Card.Content>
    </Card.Root>
  {/if}

  {#if instances.list?.length === 0 && !instances.creating}
    <div class="grid justify-items-start gap-3">
      <p class="text-muted-foreground">No Instances yet.</p>
      {#if can("instances.manage")}
        <Button onclick={() => (instances.creating = true)}>New Instance</Button>
      {/if}
    </div>
  {/if}

  {#if instances.selected}
    {@const i = instances.selected}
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
          <p class="text-sm text-destructive" role="status">
            {i.status.state === "disconnected" ? "It gave up:" : "The last attempt failed:"}
            {i.status.error}
          </p>
        {:else if i.status.state === "connecting"}
          <p class="text-sm text-muted-foreground" role="status">
            Each attempt waits up to 30 seconds for the Voice server to answer.
          </p>
        {/if}
        {#if i.status.channel?.silenced}
          <p class="text-sm text-destructive" role="status">
            Nobody hears it: {i.status.channel.silenced}.
          </p>
        {/if}
        {#if i.status.nicknameProblem}
          <p class="text-sm text-muted-foreground" role="status">
            It has another name on the Voice server: {i.status.nicknameProblem}.
          </p>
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
            <dt class="text-muted-foreground">Voice platform</dt>
            <dd>{platforms[i.platform].name}</dd>
            <dt class="text-muted-foreground">Nickname</dt>
            <dd>{i.nickname}</dd>
            <dt class="text-muted-foreground">
              {platforms[i.platform].botAccounts ? `${platforms[i.platform].name} address` : "Voice server"}
            </dt>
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
            <dt class="text-muted-foreground">{platforms[i.platform].identity}</dt>
            <dd class="font-mono text-xs break-all">{i.identity}</dd>
          </dl>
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
                  <option value={ch.id} disabled={!canJoin(ch)}>{channelLabel(ch)}</option>
                {/each}
              </select>
            </label>
            {#if !platforms[i.platform].botAccounts}
              <label class="grid gap-1 text-sm">
                Channel password
                <input
                  class="h-9 rounded-md border bg-background px-2 text-sm"
                  type="password"
                  autocomplete="off"
                  bind:value={moving.password}
                />
              </label>
            {/if}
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
  {/if}
</section>

<ConfirmDialog bind:this={confirmDialog} />
