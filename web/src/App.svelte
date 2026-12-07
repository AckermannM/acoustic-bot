<script lang="ts">
  import { ModeWatcher } from "mode-watcher";
  import ThemeMenu from "$lib/components/theme-menu.svelte";
  import SignInForm from "$lib/components/sign-in-form.svelte";
  import Instances from "$lib/components/instances.svelte";
  import Library from "$lib/components/library.svelte";
  import Users from "$lib/components/users.svelte";
  import Roles from "$lib/components/roles.svelte";
  import Profile from "$lib/components/profile.svelte";
  import AppMenu from "$lib/components/app-menu.svelte";
  import UserMenu from "$lib/components/user-menu.svelte";
  import InstancePicker from "$lib/components/instance-picker.svelte";
  import PlayerBar from "$lib/components/player-bar.svelte";
  import { Instances as InstanceStore } from "$lib/instances.svelte";
  import {
    getAbout,
    getSession,
    getSetupRequired,
    onForbidden,
    signOut,
    type About,
    type Session,
    type Track,
  } from "$lib/api";

  // Shown only while /api/v1/about is unreachable, so the source link
  // (AGPL-3.0 §13) never disappears. Keep in step with
  // config.DefaultSourceURL.
  const upstreamSourceUrl = "https://github.com/AckermannM/acoustic-bot";

  let about = $state<About | null>(null);
  let error = $state<string | null>(null);
  const showError = (e: unknown) => (error = e instanceof Error ? e.message : String(e));
  getAbout().then((a) => (about = a), showError);

  // undefined while loading; null when signed out.
  let session = $state<Session | null | undefined>(undefined);
  let setupRequired = $state(false);
  let tracks = $state<Track[]>([]);

  // The pages the signed-in User may open from the menu; the first is the
  // default. The profile opens from the User's own menu.
  type View = "music" | "users" | "roles" | "profile";
  let view = $state<View>("music");
  const views = $derived(
    session
      ? (
          [
            ["music", "Instance & Library", null],
            ["users", "Users", "users.manage"],
            ["roles", "Roles & Grants", "roles.manage"],
          ] as const
        ).filter(([, , p]) => p === null || session?.permissions.includes(p))
      : [],
  );
  const pages = $derived(views.map(([v, label]) => [v, label] as const));

  // The Instances, followed live while someone is signed in.
  const instances = new InstanceStore();
  $effect(() => {
    if (session) return instances.watch();
  });

  function newInstance() {
    view = "music";
    instances.creating = true;
  }

  async function loadSession() {
    const s = await getSession();
    if (!s) setupRequired = await getSetupRequired();
    session = s;
  }
  loadSession().catch(showError);

  // Grants change while a User is signed in, their own included: reload
  // what they may do when the Host refuses something, so the UI stops
  // offering it.
  const reloadSession = () => loadSession().catch(showError);
  onForbidden(reloadSession);

  async function doSignOut() {
    try {
      await signOut();
      session = null;
      setupRequired = false;
      view = "music";
    } catch (e) {
      showError(e);
    }
  }
</script>

<ModeWatcher />

<div class="grid h-svh grid-rows-[auto_1fr_auto]">
  <header class="flex items-center gap-2 border-b px-2 py-2 sm:px-4">
    <AppMenu
      {pages}
      current={view}
      onOpen={(v) => (view = v as View)}
      {about}
      sourceUrl={upstreamSourceUrl}
    />
    <span class="font-semibold">acoustic-bot</span>
    {#if session}
      <InstancePicker
        {instances}
        canCreate={session.permissions.includes("instances.manage")}
        onCreate={newInstance}
      />
    {/if}
    <div class="ml-auto flex items-center gap-1">
      <ThemeMenu />
      {#if session}
        <UserMenu
          username={session.user.username}
          onProfile={() => (view = "profile")}
          onSignOut={doSignOut}
        />
      {/if}
    </div>
  </header>

  <main class="overflow-y-auto">
    <div class="mx-auto w-full max-w-5xl px-4 py-6">
      {#if error}
        <p class="text-destructive" role="alert">The Host isn't answering: {error}</p>
      {:else if session === null}
        <SignInForm setup={setupRequired} onSignedIn={(s) => (session = s)} />
      {:else if session}
        {#if view === "users" && session.permissions.includes("users.manage")}
          <Users {session} />
        {:else if view === "roles" && session.permissions.includes("roles.manage")}
          <Roles {session} onChanged={reloadSession} />
        {:else if view === "profile"}
          <Profile {session} onSignOut={doSignOut} />
        {:else}
          <div class="grid gap-10">
            <Instances
              {instances}
              permissions={session.permissions}
              userId={session.user.id}
              {tracks}
            />
            {#if session.permissions.includes("library.view")}
              <Library permissions={session.permissions} bind:tracks />
            {/if}
          </div>
        {/if}
      {/if}
    </div>
  </main>

  {#if session && instances.selected}
    <footer class="border-t px-4 py-3">
      <PlayerBar {instances} />
    </footer>
  {/if}
</div>
