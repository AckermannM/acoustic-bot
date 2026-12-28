<script lang="ts">
  // Creates an Instance, or edits one when `instance` is given.
  import { untrack } from "svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import {
    checkAccount,
    createInstance,
    editInstance,
    listChannels,
    listPlaylists,
    listTracks,
    type Account,
    type Channel,
    type Instance,
    type InstanceSettings,
    type Platform,
    type Playlist,
    type Source,
    type Track,
    type AloneMode,
  } from "$lib/api";
  import { canJoin, channelLabel } from "$lib/connection";
  import { channelsOf, onlyCommunity, platforms, settingsFor } from "$lib/instance-settings";

  let {
    instance,
    onSaved,
    onCancel,
  }: { instance?: Instance; onSaved: (i: Instance) => void; onCancel: () => void } = $props();

  // The form edits a copy of the Instance as it was when the form opened.
  const initial = untrack(() => instance);
  const editing = initial !== undefined;
  const key = initial ? `instance-${initial.id}` : "instance-new";

  let platform = $state<Platform>(initial?.platform ?? "teamspeak3");
  const traits = $derived(platforms[platform]);

  let name = $state(initial?.name ?? "");
  let nickname = $state(initial?.nickname ?? "");
  let serverAddress = $state(initial?.serverAddress ?? "");
  let serverPassword = $state("");
  let clearServerPassword = $state(false);
  // The channel is given by path or by ID; the other is sent empty.
  let channelBy = $state<"path" | "id">(initial?.channelId ? "id" : "path");
  let channel = $state(initial?.channel ?? "");
  let channelId = $state(initial?.channelId ?? "");
  // A connected Instance offers the Voice server's channels to pick from; one
  // with a bot account offers them always.
  let channels = $state<Channel[]>([]);
  if (initial && (initial.status.state === "connected" || platforms[initial.platform].botAccounts)) {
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

  // A new Instance's bot account: once its address and token are given, the
  // Host checks them, and the community and channel are picked from what the
  // account can see.
  let token = $state("");
  let account = $state<Account | null>(null);
  let communityId = $state("");
  let checking = $state(false);
  let accountError = $state<string | null>(null);
  // Counts the checks, so that a late answer to an earlier one is dropped.
  let checks = 0;

  function forgetAccount() {
    checks++;
    checking = false;
    account = null;
    accountError = null;
    pickCommunity("");
  }

  function pickCommunity(id: string) {
    communityId = id;
    channelId = "";
  }

  async function check() {
    if (serverAddress.trim() === "" || token.trim() === "") return;
    forgetAccount();
    const n = checks;
    checking = true;
    try {
      const found = await checkAccount(platform, serverAddress, token);
      if (n !== checks) return;
      account = found;
      pickCommunity(onlyCommunity(found));
    } catch (err) {
      if (n === checks) accountError = err instanceof Error ? err.message : String(err);
    } finally {
      if (n === checks) checking = false;
    }
  }

  // Leaving a field checks what hasn't been checked yet.
  function checkNew() {
    if (!account && !accountError && !checking) check();
  }

  function changePlatform(p: Platform) {
    platform = p;
    // An address, a channel or an account means nothing on the other platform.
    serverAddress = "";
    followUid = "";
    token = "";
    forgetAccount();
  }

  // What the voice channel is picked from. The stored channel stays on offer
  // even if the list can't be had.
  const accountChannels = $derived(editing ? channels : channelsOf(account, communityId));
  const channelUnlisted = $derived(channelId !== "" && !accountChannels.some((c) => c.id === channelId));

  // The idle and startup sources, as "" for nothing, "t:ID" for a Track or
  // "p:ID" for a Playlist. They are offered, and sent, only once the
  // Library's Tracks and Playlists are known, so a User who can't see them
  // never clears them by saving.
  const sourceKey = (s: Source | null | undefined) =>
    !s ? "" : "trackId" in s ? `t:${s.trackId}` : `p:${s.playlistId}`;
  const sourceOf = (k: string): Source | null =>
    k.startsWith("t:")
      ? { trackId: Number(k.slice(2)) }
      : k.startsWith("p:")
        ? { playlistId: Number(k.slice(2)) }
        : null;
  let idleSource = $state(sourceKey(initial?.idleSource));
  let startupSource = $state(sourceKey(initial?.startupSource));
  let library = $state<{ tracks: Track[]; playlists: Playlist[] } | null>(null);
  Promise.all([listTracks(), listPlaylists()]).then(
    ([tracks, playlists]) => (library = { tracks, playlists }),
    () => {}, // no Library: the sources stay as they are
  );
  const trackName = (t: Track) => (t.artist ? `${t.artist} – ${t.title}` : t.title);

  let commandPrefix = $state(initial?.commandPrefix ?? "!");
  let nowPlayingInChat = $state(initial?.nowPlayingInChat ?? false);
  let nowPlayingInDescription = $state(initial?.nowPlayingInDescription ?? false);
  let talkDuckVolume = $state(initial?.talkDuckVolume ?? 50);
  let aloneMode = $state<AloneMode>(initial?.aloneMode ?? "off");
  let followUid = $state(initial?.followUid ?? "");
  let rememberChannel = $state(initial?.rememberChannel ?? false);
  let returnAfterKick = $state(initial?.returnAfterKick ?? true);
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
      ...settingsFor(
        platform,
        {
          name,
          nickname,
          serverAddress,
          serverPassword: password(serverPassword, clearServerPassword),
          channelBy,
          channel,
          channelId,
          channelPassword: password(channelPassword, clearChannelPassword),
          token,
          communityId,
          commandPrefix,
          nowPlayingInChat,
          nowPlayingInDescription,
          talkDuckVolume,
          aloneMode,
          followUid,
          rememberChannel,
          returnAfterKick,
        },
        !editing,
      ),
      ...(library ? { idleSource: sourceOf(idleSource), startupSource: sourceOf(startupSource) } : {}),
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

<form class="grid items-start gap-4 sm:grid-cols-2" onsubmit={submit}>
  {#if !editing}
    <div class="grid gap-2 sm:col-span-2">
      <Label for="{key}-platform">Voice platform</Label>
      <select
        id="{key}-platform"
        class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm"
        value={platform}
        onchange={(e) => changePlatform(e.currentTarget.value as Platform)}
      >
        {#each Object.entries(platforms) as [id, p] (id)}
          <option value={id}>{p.name}</option>
        {/each}
      </select>
      <p class="text-xs text-muted-foreground">
        {traits.botAccounts
          ? `It uses a bot account you create on ${traits.name}. Each Instance needs its own.`
          : `It gets a fresh ${traits.name} identity of its own.`}
        The platform can't be changed later.
      </p>
    </div>
  {/if}
  <div class="grid gap-2">
    <Label for="{key}-name">Name</Label>
    <Input id="{key}-name" required maxlength={64} bind:value={name} />
  </div>
  <div class="grid gap-2">
    <Label for="{key}-nickname">Nickname on the Voice server</Label>
    <Input id="{key}-nickname" required minlength={3} maxlength={30} bind:value={nickname} />
  </div>
  {#if traits.botAccounts}
    {#if !editing}
      <div class="grid gap-2">
        <Label for="{key}-address">{traits.name} address</Label>
        <Input
          id="{key}-address"
          required
          placeholder="fluxer.example.org"
          bind:value={serverAddress}
          oninput={forgetAccount}
          onblur={checkNew}
        />
      </div>
      <div class="grid gap-2">
        <Label for="{key}-token">Bot token</Label>
        <div class="flex gap-2">
          <Input
            id="{key}-token"
            type="password"
            autocomplete="off"
            required
            bind:value={token}
            oninput={forgetAccount}
            onblur={checkNew}
          />
          <Button type="button" variant="outline" disabled={checking || !serverAddress || !token} onclick={check}>
            {checking ? "Checking…" : "Check"}
          </Button>
        </div>
        <p class="text-xs text-muted-foreground">It is never shown again after saving.</p>
      </div>
      {#if accountError}
        <p class="text-sm text-destructive sm:col-span-2" role="alert">{accountError}</p>
      {/if}
      {#if account && account.communities.length === 0}
        <p class="text-sm sm:col-span-2" role="status">
          The bot account "{account.name}" is in no community yet.
          <a class="underline" href={account.inviteLink} target="_blank" rel="noreferrer">Invite it to one</a>, then
          press Check again.
        </p>
      {:else if account}
        <p class="text-sm text-muted-foreground sm:col-span-2" role="status">
          Signed in as "{account.name}".
        </p>
      {/if}
      {#if account && account.communities.length > 0}
        <div class="grid gap-2">
          <Label for="{key}-community">Community</Label>
          <select
            id="{key}-community"
            required
            class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm"
            value={communityId}
            onchange={(e) => pickCommunity(e.currentTarget.value)}
          >
            {#if account.communities.length > 1}
              <option value="">Pick a community…</option>
            {/if}
            {#each account.communities as c (c.id)}
              <option value={c.id}>{c.name}</option>
            {/each}
          </select>
        </div>
      {/if}
    {/if}
    {#if editing || communityId}
      <div class="grid gap-2">
        <Label for="{key}-voice-channel">Voice channel</Label>
        <select
          id="{key}-voice-channel"
          required
          class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm"
          bind:value={channelId}
        >
          {#if !editing}
            <option value="">Pick a voice channel…</option>
          {/if}
          {#if channelUnlisted}
            <option value={channelId}>ID {channelId}</option>
          {/if}
          {#each accountChannels as ch (ch.id)}
            <option value={ch.id} disabled={!canJoin(ch)}>{channelLabel(ch)}</option>
          {/each}
        </select>
        {#if !editing && accountChannels.length === 0}
          <p class="text-xs text-muted-foreground">The community has no voice channel the bot account can see.</p>
        {/if}
      </div>
    {/if}
    {#if editing}
      <div class="grid gap-2">
        <Label for="{key}-token">Bot token</Label>
        <Input id="{key}-token" type="password" autocomplete="off" placeholder="unchanged" bind:value={token} />
        <p class="text-xs text-muted-foreground">
          After resetting it on {traits.name}, enter the new one here. It must be of the same bot account, and is never
          shown again.
        </p>
      </div>
    {/if}
  {:else}
    <div class="grid gap-2">
      <Label for="{key}-address">Voice server address</Label>
      <Input id="{key}-address" required placeholder="ts.example.org:9987" bind:value={serverAddress} />
    </div>
    <div class="grid gap-2">
      <Label for="{key}-server-password">Voice server password</Label>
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
          class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm"
          aria-label="Pick a channel from the Voice server"
          onchange={pick}
        >
          <option value="">Pick from the Voice server…</option>
          {#each channels as ch (ch.id)}
            <option
              value={ch.id}
              disabled={!canJoin(ch)}
              selected={channelBy === "id" && ch.id === channelId}>{channelLabel(ch)}</option
            >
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
  {/if}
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
  {#if traits.nowPlaying}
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
  {/if}
  <div class="grid gap-2">
    <Label for="{key}-talk-duck">Volume while others talk (%)</Label>
    <Input
      id="{key}-talk-duck"
      type="number"
      required
      min={0}
      max={100}
      class="w-24"
      bind:value={talkDuckVolume}
    />
    <p class="text-xs text-muted-foreground">
      Music plays at this share of its volume while someone talks in the Instance's channel.
    </p>
  </div>
  <div class="grid gap-2">
    <Label for="{key}-alone">When alone in its channel</Label>
    <select id="{key}-alone" class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm" bind:value={aloneMode}>
      <option value="off">Play on</option>
      <option value="mute">Mute until someone joins</option>
      <option value="stop">Stop, and resume the Track when someone joins</option>
    </select>
    {#if traits.tellsBots}
      <p class="text-xs text-muted-foreground">Other bots in the channel don't count as company.</p>
    {/if}
  </div>
  <div class="grid gap-2">
    <Label for="{key}-follow">Follow me</Label>
    <Input id="{key}-follow" maxlength={255} placeholder="nobody" bind:value={followUid} />
    <p class="text-xs text-muted-foreground">
      {traits.follow}
    </p>
  </div>
  <fieldset class="grid gap-2">
    <legend class="mb-2 text-sm font-medium">Channel and kicks</legend>
    <label class="flex items-center gap-2 text-sm">
      <input type="checkbox" bind:checked={rememberChannel} /> Remember the last channel: a channel
      it is moved to becomes its channel
    </label>
    <label class="flex items-center gap-2 text-sm">
      <input type="checkbox" bind:checked={returnAfterKick} /> Return after a server kick (up to 10
      tries)
    </label>
  </fieldset>
  {#if library}
    {@const lib = library}
    {#snippet sourcePicker(id: string, label: string, hint: string, value: string, set: (v: string) => void)}
      <div class="grid gap-2">
        <Label for={id}>{label}</Label>
        <select
          {id}
          class="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-sm"
          {value}
          onchange={(e) => set(e.currentTarget.value)}
        >
          <option value="">Nothing</option>
          {#if lib.playlists.length > 0}
            <optgroup label="Playlists">
              {#each lib.playlists as p (p.id)}
                <option value="p:{p.id}">{p.name}</option>
              {/each}
            </optgroup>
          {/if}
          {#if lib.tracks.length > 0}
            <optgroup label="Tracks">
              {#each lib.tracks as t (t.id)}
                <option value="t:{t.id}">{trackName(t)}</option>
              {/each}
            </optgroup>
          {/if}
        </select>
        <p class="text-xs text-muted-foreground">{hint}</p>
      </div>
    {/snippet}
    {@render sourcePicker(
      `${key}-idle`,
      "Idle source",
      "Plays, again and again, whenever the Queue and the Playlist run out. Stop silences it until something plays.",
      idleSource,
      (v) => (idleSource = v),
    )}
    {@render sourcePicker(
      `${key}-startup`,
      "Startup source",
      "Plays when the Instance connects; with nothing here, the idle source does.",
      startupSource,
      (v) => (startupSource = v),
    )}
  {/if}
  {#if error}
    <p class="text-sm text-destructive sm:col-span-2" role="alert">{error}</p>
  {/if}
  {#if editing && instance?.status.state !== "disconnected"}
    <p class="text-sm text-muted-foreground sm:col-span-2">
      A connected Instance uses {traits.botAccounts ? "a new token, channel or nickname" : "new server, channel and nickname settings"}
      the next time it connects; how it behaves in its channel changes at once.
    </p>
  {/if}
  <div class="flex gap-2 sm:col-span-2">
    <Button type="submit" disabled={busy || (traits.botAccounts && !channelId)}>{editing ? "Save" : "Create Instance"}</Button>
    <Button type="button" variant="ghost" onclick={onCancel}>Cancel</Button>
  </div>
</form>
