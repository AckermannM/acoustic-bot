<script lang="ts">
  // Roles and the Grants that hand them out. A Grant gives a Role to a User,
  // a TeamSpeak server group or the Guests, Host-wide or on one Instance.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import * as Tooltip from "$lib/components/ui/tooltip/index.js";
  import { isOn, type FeatureKey, type Features } from "$lib/features";
  import { platforms } from "$lib/instance-settings";
  import {
    createGrant,
    createRole,
    deleteGrant,
    deleteRole,
    editRole,
    listGrants,
    listInstances,
    listPermissions,
    listRoles,
    listUsers,
    type Grant,
    type Instance,
    type PermissionInfo,
    type Role,
    type Session,
    type Subject,
    type User,
  } from "$lib/api";

  // The catalogue's areas and wording, after PRD section 2.
  const areas: { title: string; perms: [string, string][] }[] = [
    {
      title: "Library",
      perms: [
        ["library.view", "View"],
        ["library.add", "Add (upload)"],
        ["library.edit.own", "Edit own"],
        ["library.edit.any", "Edit any"],
        ["library.delete.own", "Delete own"],
        ["library.delete.any", "Delete any"],
        ["library.folders", "Organise folders"],
      ],
    },
    {
      title: "Links",
      perms: [
        ["links.stream", "Stream from links"],
        ["links.download", "Download to Library"],
      ],
    },
    {
      title: "Playlists",
      perms: [
        ["playlists.create", "Create"],
        ["playlists.edit.own", "Edit own"],
        ["playlists.edit.any", "Edit any"],
        ["playlists.delete.own", "Delete own"],
        ["playlists.delete.any", "Delete any"],
      ],
    },
    {
      title: "Playback",
      perms: [
        ["playback.control", "Control"],
        ["sounds.play", "Play a Sound"],
      ],
    },
    { title: "Sounds", perms: [["sounds.manage", "Manage Sounds"]] },
    {
      title: "Instance",
      perms: [
        ["instance.connect", "Connect, disconnect, move"],
        ["instance.settings", "Edit settings"],
      ],
    },
    {
      title: "Host admin",
      perms: [
        ["instances.manage", "Create and delete Instances"],
        ["users.manage", "Manage Users"],
        ["roles.manage", "Manage Roles & Grants"],
        ["host.settings", "Edit Host settings"],
        ["egress.pair", "Pair an egress"],
      ],
    },
    { title: "Companion Apps", perms: [["companion.authorise", "Authorise my own"]] },
  ];

  // onChanged runs after every change, since it may change what the
  // signed-in User may do.
  let {
    session,
    features,
    onChanged,
  }: {
    session: Session;
    /** Which Feature switches are on, by key. */
    features: Features;
    onChanged: () => void;
  } = $props();

  // The Permissions of a feature switched off aren't offered; a Role
  // keeps them for when it is back on.
  const featureOf: Record<string, FeatureKey> = {
    "egress.pair": "egress",
    "sounds.play": "soundboard",
    "sounds.manage": "soundboard",
  };
  const offered = (p: string) => !(p in featureOf) || isOn(features, featureOf[p]);

  let catalogue = $state<PermissionInfo[]>([]);
  let roles = $state<Role[]>([]);
  let grants = $state<Grant[]>([]);
  let users = $state<User[]>([]);
  let instances = $state<Instance[]>([]);
  let error = $state<string | null>(null);

  // The Role being edited, or a new one (id null).
  let draft = $state<{ id: number | null; name: string; permissions: string[] } | null>(null);

  let grantRole = $state<number | undefined>(undefined);
  let grantKind = $state<Subject["kind"]>("user");
  let grantUser = $state<number | undefined>(undefined);
  let grantServer = $state("");
  let grantGroup = $state<number | undefined>(undefined);
  let grantInstance = $state<number | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));
  const instanceLevel = (p: string) => catalogue.find((c) => c.name === p)?.instanceLevel ?? false;

  async function refresh() {
    try {
      [catalogue, roles, grants, users, instances] = await Promise.all([
        listPermissions(),
        listRoles(),
        listGrants(),
        listUsers(),
        listInstances(),
      ]);
    } catch (e) {
      show(e);
    }
  }
  refresh();

  async function act(f: () => Promise<unknown>) {
    error = null;
    try {
      await f();
    } catch (e) {
      show(e);
    }
    onChanged();
    await refresh();
  }

  async function removeGrant(g: Grant) {
    const own = g.subject.kind === "user" && g.subject.userId === session.user.id;
    if (own && !session.user.owner) {
      const yes = await confirmDialog?.ask({
        title: `Remove your own ${roleName(g.roleId)} Grant?`,
        description: "You may lose access to this page.",
        action: "Remove",
      });
      if (!yes) return;
    }
    act(() => deleteGrant(g.id));
  }

  function saveRole(e: SubmitEvent) {
    e.preventDefault();
    const d = draft;
    if (!d) return;
    act(async () => {
      if (d.id === null) await createRole(d.name, d.permissions);
      else await editRole(d.id, d.name, d.permissions);
      draft = null;
    });
  }

  async function removeRole(r: Role) {
    const yes = await confirmDialog?.ask({
      title: `Delete the Role "${r.name}"?`,
      description: "Its Grants go with it.",
      action: "Delete",
    });
    if (!yes) return;
    act(() => deleteRole(r.id));
  }

  function toggle(p: string, on: boolean) {
    if (!draft) return;
    draft.permissions = on
      ? [...draft.permissions, p]
      : draft.permissions.filter((x) => x !== p);
  }

  function subject(): Subject | null {
    switch (grantKind) {
      case "user":
        return grantUser === undefined ? null : { kind: "user", userId: grantUser };
      case "serverGroup":
        return grantGroup === undefined
          ? null
          : { kind: "serverGroup", voiceServer: grantServer, serverGroup: grantGroup };
      case "guests":
        return { kind: "guests" };
    }
  }

  function addGrant(e: SubmitEvent) {
    e.preventDefault();
    const s = subject();
    if (grantRole === undefined || !s) return;
    const roleId = grantRole;
    act(() => createGrant({ roleId, subject: s, instanceId: grantInstance }));
  }

  // A server-group Grant on one Instance names that Instance's Voice server.
  $effect(() => {
    if (grantKind !== "serverGroup" || grantInstance === null) return;
    const i = instances.find((x) => x.id === grantInstance);
    if (i) grantServer = i.serverAddress;
  });

  const roleName = (id: number) => roles.find((r) => r.id === id)?.name ?? `Role ${id}`;

  function subjectLabel(s: Subject) {
    switch (s.kind) {
      case "user":
        return users.find((u) => u.id === s.userId)?.username ?? `User ${s.userId}`;
      case "serverGroup":
        return `Server group ${s.serverGroup} on ${s.voiceServer}`;
      case "guests":
        return "Guests";
    }
  }

  const scopeLabel = (id: number | null) =>
    id === null ? "Host-wide" : (instances.find((i) => i.id === id)?.name ?? `Instance ${id}`);

  const hasServerGroups = (i: Instance) => platforms[i.platform].serverGroups;
  const voiceServers = $derived([...new Set(instances.filter(hasServerGroups).map((i) => i.serverAddress))]);

  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Roles & Grants</h1>

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  <div class="flex items-center justify-between">
    <h2 class="text-lg font-semibold">Roles</h2>
    {#if !draft}
      <Button size="sm" onclick={() => (draft = { id: null, name: "", permissions: [] })}>
        New Role
      </Button>
    {/if}
  </div>

  {#if draft}
    <Card.Root>
      <Card.Header>
        <Card.Title>{draft.id === null ? "New Role" : `Edit ${draft.name}`}</Card.Title>
      </Card.Header>
      <Card.Content>
        <form class="grid gap-4" onsubmit={saveRole}>
          <div class="grid max-w-xs gap-1">
            <Label for="role-name">Name</Label>
            <Input id="role-name" required maxlength={64} bind:value={draft.name} />
          </div>
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {#each areas as area (area.title)}
              <fieldset class="grid content-start gap-1 text-sm">
                <legend class="mb-1 font-medium">{area.title}</legend>
                {#each area.perms.filter(([name]) => offered(name)) as [name, label] (name)}
                  <div class="flex items-center gap-2">
                    <label class="flex items-center gap-2">
                      <input
                        type="checkbox"
                        checked={draft.permissions.includes(name)}
                        onchange={(e) => toggle(name, e.currentTarget.checked)}
                      />
                      {label}
                    </label>
                    {#if instanceLevel(name)}
                      <Tooltip.Root>
                        <Tooltip.Trigger
                          type="button"
                          class="cursor-default rounded-sm border px-1 text-xs text-muted-foreground"
                        >
                          Instance
                        </Tooltip.Trigger>
                        <Tooltip.Content class="max-w-xs">
                          Instance-level: it can be granted on one Instance alone. A Grant on one
                          Instance gives only the Role's Instance-level Permissions, and only there.
                        </Tooltip.Content>
                      </Tooltip.Root>
                    {/if}
                  </div>
                {/each}
              </fieldset>
            {/each}
          </div>
          <div class="flex gap-2">
            <Button type="submit" size="sm">Save</Button>
            <Button type="button" size="sm" variant="ghost" onclick={() => (draft = null)}>
              Cancel
            </Button>
          </div>
        </form>
      </Card.Content>
    </Card.Root>
  {/if}

  <div class="relative overflow-x-auto">
    <table class="w-full text-sm">
      <thead class="text-left text-muted-foreground">
        <tr>
          <th class="py-1 pr-4 font-normal">Role</th>
          <th class="py-1 pr-4 font-normal">Permissions</th>
          <th class="py-1 font-normal"><span class="sr-only">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each roles as r (r.id)}
          <tr class="border-t align-top">
            <td class="py-1 pr-4">
              {r.name}{r.shipped ? " (shipped)" : ""}
            </td>
            <td class="py-1 pr-4 text-muted-foreground">
              {r.permissions.length === catalogue.length ? "all" : r.permissions.length || "none"}
            </td>
            <td class="py-1 text-right whitespace-nowrap">
              <Button
                size="sm"
                variant="outline"
                onclick={() =>
                  (draft = { id: r.id, name: r.name, permissions: [...r.permissions] })}
              >
                Edit
              </Button>
              {#if !r.shipped}
                <Button
                  size="sm"
                  variant="ghost"
                  class="text-destructive"
                  onclick={() => removeRole(r)}
                >
                  Delete
                </Button>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>

  <h2 class="text-lg font-semibold">Grants</h2>

  <Card.Root>
    <Card.Content>
      <form class="flex flex-wrap items-end gap-2 text-sm" onsubmit={addGrant}>
        <label class="grid gap-1">
          Role
          <select class="h-9 rounded-md border bg-background px-2" required bind:value={grantRole}>
            {#each roles as r (r.id)}
              <option value={r.id}>{r.name}</option>
            {/each}
          </select>
        </label>
        <label class="grid gap-1">
          To
          <select class="h-9 rounded-md border bg-background px-2" bind:value={grantKind}>
            <option value="user">a User</option>
            <option value="serverGroup">a TeamSpeak server group</option>
            <option value="guests">the Guests</option>
          </select>
        </label>
        {#if grantKind === "user"}
          <label class="grid gap-1">
            User
            <select class="h-9 rounded-md border bg-background px-2" required bind:value={grantUser}>
              {#each users as u (u.id)}
                <option value={u.id}>{u.username}</option>
              {/each}
            </select>
          </label>
        {:else if grantKind === "serverGroup"}
          <label class="grid gap-1">
            Voice server
            <input
              class="h-9 rounded-md border bg-background px-2"
              list="voice-servers"
              required
              placeholder="ts.example.org"
              disabled={grantInstance !== null}
              bind:value={grantServer}
            />
            <datalist id="voice-servers">
              {#each voiceServers as v (v)}
                <option value={v}></option>
              {/each}
            </datalist>
          </label>
          <label class="grid gap-1">
            Server group ID
            <input
              class="h-9 w-28 rounded-md border bg-background px-2"
              type="number"
              min="1"
              required
              bind:value={grantGroup}
            />
          </label>
        {/if}
        <label class="grid gap-1">
          Where
          <select class="h-9 rounded-md border bg-background px-2" bind:value={grantInstance}>
            <option value={null}>Host-wide</option>
            {#each instances as i (i.id)}
              <option value={i.id} disabled={grantKind === "serverGroup" && !hasServerGroups(i)}>on {i.name} (Instance-level only)</option>
            {/each}
          </select>
        </label>
        <Button type="submit" size="sm">Grant</Button>
      </form>
      <p class="mt-2 text-xs text-muted-foreground">
        Server groups exist only on TeamSpeak. For Fluxer, grant to a User or the Guests: Grants to Fluxer
        roles aren't supported yet.
      </p>
    </Card.Content>
  </Card.Root>

  <div class="relative overflow-x-auto">
    <table class="w-full text-sm">
      <thead class="text-left text-muted-foreground">
        <tr>
          <th class="py-1 pr-4 font-normal">Role</th>
          <th class="py-1 pr-4 font-normal">To</th>
          <th class="py-1 pr-4 font-normal">Where</th>
          <th class="py-1 font-normal"><span class="sr-only">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each grants as g (g.id)}
          <tr class="border-t">
            <td class="py-1 pr-4">{roleName(g.roleId)}</td>
            <td class="py-1 pr-4">{subjectLabel(g.subject)}</td>
            <td class="py-1 pr-4">{scopeLabel(g.instanceId)}</td>
            <td class="py-1 text-right">
              <Button
                size="sm"
                variant="ghost"
                class="text-destructive"
                onclick={() => removeGrant(g)}
              >
                Remove
              </Button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
</section>

<ConfirmDialog bind:this={confirmDialog} />
