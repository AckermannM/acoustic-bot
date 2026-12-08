<script lang="ts">
  // The Host's Users: create them, make them Owners, delete them. What a
  // User may do comes from Grants, on the Roles & Grants page.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import {
    createUser,
    deleteUser,
    linkVoiceIdentity,
    listUsers,
    setOwner,
    unlinkVoiceIdentity,
    type Session,
    type User,
  } from "$lib/api";

  let { session }: { session: Session } = $props();
  const owner = $derived(session.user.owner);

  let users = $state<User[] | null>(null);
  let error = $state<string | null>(null);
  let username = $state("");
  let password = $state("");

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  async function refresh() {
    try {
      users = await listUsers();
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

  // The UID being typed in for each User, by User ID.
  let newUid = $state<Record<number, string>>({});

  async function link(e: SubmitEvent, u: User) {
    e.preventDefault();
    await act(async () => {
      await linkVoiceIdentity(u.id, newUid[u.id] ?? "");
      newUid[u.id] = "";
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

  <div class="overflow-x-auto">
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
                    <code class="break-all text-xs">{v.uid}</code>
                    <Button
                      size="sm"
                      variant="ghost"
                      class="text-destructive"
                      aria-label="Unlink {v.uid} from {u.username}"
                      onclick={() => act(() => unlinkVoiceIdentity(u.id, v.id))}
                    >
                      Unlink
                    </Button>
                  </li>
                {/each}
              </ul>
              <form class="mt-1 flex gap-1" onsubmit={(e) => link(e, u)}>
                <Input
                  class="h-8 min-w-40"
                  placeholder="TeamSpeak UID"
                  aria-label="Voice identity to link to {u.username}"
                  required
                  bind:value={newUid[u.id]}
                />
                <Button type="submit" size="sm" variant="secondary">Link</Button>
              </form>
            </td>
            <td class="py-1 text-right">
              {#if owner || !u.owner}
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
