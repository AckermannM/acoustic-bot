<script lang="ts">
  // The Host's Users: create or invite them, make them Owners, issue reset
  // links, delete them. What a User may do comes from Grants, on the
  // Roles & Grants page.
  import { formatWhen } from "$lib/format";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import {
    createInvite,
    createUser,
    deleteUser,
    issuePasswordReset,
    linkVoiceIdentity,
    listInvites,
    listUsers,
    revokeInvite,
    setOwner,
    unlinkVoiceIdentity,
    type Invite,
    type Platform,
    type Session,
    type User,
  } from "$lib/api";
  import { platforms } from "$lib/instance-settings";
  import { tokenUrl } from "$lib/token-links";
  import { whereItCounts } from "$lib/voice-identities";

  let { session, emailEnabled }: { session: Session; emailEnabled: boolean } = $props();
  const owner = $derived(session.user.owner);

  let users = $state<User[] | null>(null);
  let error = $state<string | null>(null);
  let username = $state("");
  let password = $state("");

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  let invites = $state<Invite[]>([]);

  async function refresh() {
    try {
      [users, invites] = await Promise.all([listUsers(), listInvites()]);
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
    await refresh();
  }

  async function add(e: SubmitEvent) {
    e.preventDefault();
    await act(async () => {
      await createUser(username, password);
      username = "";
      password = "";
    });
  }

  // The Voice identity being typed in for each User, by User ID.
  type NewIdentity = { platform: Platform; installation: string; uid: string };
  const noIdentity: NewIdentity = { platform: "teamspeak3", installation: "", uid: "" };
  let newIdentities = $state<Record<number, NewIdentity>>({});
  const newIdentity = (u: User) => newIdentities[u.id] ?? noIdentity;
  const typeIdentity = (u: User, typed: Partial<NewIdentity>) =>
    (newIdentities[u.id] = { ...newIdentity(u), ...typed });

  async function link(e: SubmitEvent, u: User) {
    e.preventDefault();
    await act(async () => {
      const v = newIdentity(u);
      await linkVoiceIdentity(u.id, platforms[v.platform].botAccounts ? v : { ...v, installation: "" });
      typeIdentity(u, { uid: "" });
    });
  }

  async function remove(u: User) {
    const yes = await confirmDialog?.ask({
      title: `Delete the User "${u.username}"?`,
      description: "Their Grants go with them.",
      action: "Delete",
    });
    if (!yes) return;
    act(() => deleteUser(u.id));
  }

  let confirmDialog = $state<ConfirmDialog>();

  // A link just issued, to pass on by hand: an invite or a User's reset.
  let issued = $state<{ what: string; url: string; expiresAt: string } | null>(null);
  let inviteEmail = $state("");

  const inviteByLink = () =>
    act(async () => {
      const inv = await createInvite();
      issued = {
        what: "Invite link",
        url: tokenUrl(location.origin, "invite", inv.token ?? ""),
        expiresAt: inv.expiresAt,
      };
    });

  async function inviteByEmail(e: SubmitEvent) {
    e.preventDefault();
    await act(async () => {
      await createInvite(inviteEmail);
      toast.success(`Invite sent to ${inviteEmail}`);
      inviteEmail = "";
    });
  }

  const resetLink = (u: User) =>
    act(async () => {
      const link = await issuePasswordReset(u.id);
      issued = {
        what: `Password reset link for ${u.username}`,
        url: tokenUrl(location.origin, "reset", link.token),
        expiresAt: link.expiresAt,
      };
    });

  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url);
      toast.success("Link copied");
    } catch (e) {
      show(e);
    }
  }

</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Users</h1>

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title>New User</Card.Title>
      <Card.Description>They start with no Grants. Give them a Role under Roles & Grants.</Card.Description>
    </Card.Header>
    <Card.Content>
      <form class="flex flex-wrap items-end gap-2" onsubmit={add}>
        <div class="grid gap-1">
          <Label for="new-username">Username</Label>
          <Input id="new-username" autocomplete="off" required bind:value={username} />
        </div>
        <div class="grid gap-1">
          <Label for="new-password">Password</Label>
          <Input
            id="new-password"
            type="password"
            autocomplete="new-password"
            minlength={8}
            required
            bind:value={password}
          />
        </div>
        <Button type="submit" size="sm">Create</Button>
      </form>
    </Card.Content>
  </Card.Root>

  <Card.Root>
    <Card.Header>
      <Card.Title>Invite</Card.Title>
      <Card.Description>
        An invite lets one person choose their own username and password. It works once, for 7 days.
      </Card.Description>
    </Card.Header>
    <Card.Content class="grid gap-4">
      <div class="flex flex-wrap items-end gap-2">
        <Button size="sm" variant="secondary" onclick={inviteByLink}>Create invite link</Button>
        {#if emailEnabled}
          <form class="flex flex-wrap items-end gap-2" onsubmit={inviteByEmail}>
            <div class="grid gap-1">
              <Label for="invite-email">or send one to</Label>
              <Input id="invite-email" type="email" autocomplete="off" required bind:value={inviteEmail} />
            </div>
            <Button type="submit" size="sm">Send invite</Button>
          </form>
        {/if}
      </div>
      {#if invites.length > 0}
        <ul class="grid gap-1 text-sm">
          {#each invites as inv (inv.id)}
            <li class="flex flex-wrap items-center gap-2">
              <span>{inv.email ?? "Invite link"}</span>
              <span class="text-muted-foreground">until {formatWhen(inv.expiresAt)}</span>
              <Button
                size="sm"
                variant="ghost"
                class="text-destructive"
                aria-label="Revoke the invite {inv.email ?? inv.id}"
                onclick={() => act(() => revokeInvite(inv.id))}
              >
                Revoke
              </Button>
            </li>
          {/each}
        </ul>
      {/if}
    </Card.Content>
  </Card.Root>

  {#if issued}
    <Card.Root>
      <Card.Header>
        <Card.Title>{issued.what}</Card.Title>
        <Card.Description>
          Pass it on privately: whoever opens it gets in. It works once, until {formatWhen(issued.expiresAt)}, and
          isn't shown again.
        </Card.Description>
      </Card.Header>
      <Card.Content>
        <div class="flex flex-wrap items-center gap-2">
          <Input readonly class="w-auto min-w-64 flex-1 font-mono text-xs" value={issued.url} aria-label={issued.what} />
          <Button size="sm" variant="secondary" onclick={() => issued && copy(issued.url)}>Copy</Button>
          <Button size="sm" variant="ghost" onclick={() => (issued = null)}>Done</Button>
        </div>
      </Card.Content>
    </Card.Root>
  {/if}

  <div class="relative overflow-x-auto">
    <table class="w-full text-sm">
      <thead class="text-left text-muted-foreground">
        <tr>
          <th class="py-1 pr-4 font-normal">Username</th>
          <th class="py-1 pr-4 font-normal">Owner</th>
          <th class="py-1 pr-4 font-normal">Voice identities</th>
          <th class="py-1 font-normal"><span class="sr-only">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each users ?? [] as u (u.id)}
          <tr class="border-t">
            <td class="py-1 pr-4">
              {u.username}{u.id === session.user.id ? " (you)" : ""}
            </td>
            <td class="py-1 pr-4">
              {#if owner}
                <input
                  type="checkbox"
                  aria-label="{u.username} is an Owner"
                  checked={u.owner}
                  onchange={(e) => act(() => setOwner(u.id, e.currentTarget.checked))}
                />
              {:else}
                {u.owner ? "Owner" : ""}
              {/if}
            </td>
            <td class="py-1 pr-4">
              <ul class="grid gap-1">
                {#each u.voiceIdentities as v (v.id)}
                  <li class="flex items-center gap-1">
                    <span class="grid">
                      <span class="text-xs text-muted-foreground">{whereItCounts(v)}</span>
                      <code class="break-all text-xs">{v.uid}</code>
                    </span>
                    <Button
                      size="sm"
                      variant="ghost"
                      class="text-destructive"
                      aria-label="Unlink {v.uid} on {whereItCounts(v)} from {u.username}"
                      onclick={() => act(() => unlinkVoiceIdentity(u.id, v.id))}
                    >
                      Unlink
                    </Button>
                  </li>
                {/each}
              </ul>
              <form class="mt-1 flex flex-wrap gap-1" onsubmit={(e) => link(e, u)}>
                <select
                  class="h-8 rounded-md border bg-background px-2 text-sm"
                  aria-label="Voice platform of the identity to link to {u.username}"
                  value={newIdentity(u).platform}
                  onchange={(e) => typeIdentity(u, { platform: e.currentTarget.value as Platform })}
                >
                  {#each Object.entries(platforms) as [id, p] (id)}
                    <option value={id}>{p.name}</option>
                  {/each}
                </select>
                {#if platforms[newIdentity(u).platform].botAccounts}
                  <Input
                    class="h-8 w-auto min-w-40 flex-1"
                    placeholder="fluxer.example.org"
                    aria-label="Installation of the identity to link to {u.username}"
                    maxlength={255}
                    required
                    bind:value={
                      () => newIdentity(u).installation, (installation) => typeIdentity(u, { installation })
                    }
                  />
                {/if}
                <Input
                  class="h-8 w-auto min-w-40 flex-1"
                  placeholder={platforms[newIdentity(u).platform].botAccounts ? "User ID" : "TeamSpeak UID"}
                  aria-label="Voice identity to link to {u.username}"
                  required
                  bind:value={() => newIdentity(u).uid, (uid) => typeIdentity(u, { uid })}
                />
                <Button type="submit" size="sm" variant="secondary">Link</Button>
              </form>
            </td>
            <td class="py-1 text-right">
              {#if owner || !u.owner}
                <Button size="sm" variant="ghost" onclick={() => resetLink(u)}>Reset link</Button>
                <Button size="sm" variant="ghost" class="text-destructive" onclick={() => remove(u)}>
                  Delete
                </Button>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
</section>

<ConfirmDialog bind:this={confirmDialog} />
