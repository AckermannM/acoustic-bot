<script lang="ts">
  import { ModeWatcher } from "mode-watcher";
  import ThemeMenu from "$lib/components/theme-menu.svelte";
  import SignInForm from "$lib/components/sign-in-form.svelte";
  import Instances from "$lib/components/instances.svelte";
  import Library from "$lib/components/library.svelte";
  import Playlists from "$lib/components/playlists.svelte";
  import Users from "$lib/components/users.svelte";
  import Roles from "$lib/components/roles.svelte";
  import Account from "$lib/components/account.svelte";
  import VoiceIdentities from "$lib/components/voice-identities.svelte";
  import AppSidebar from "$lib/components/app-sidebar.svelte";
  import PlayerBar from "$lib/components/player-bar.svelte";
  import { Toaster } from "$lib/components/ui/sonner/index.js";
  import * as Breadcrumb from "$lib/components/ui/breadcrumb/index.js";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import { Separator } from "$lib/components/ui/separator/index.js";
  import { Instances as InstanceStore } from "$lib/instances.svelte";
  import { pageInfo, type Page } from "$lib/pages";
  import {
    getAbout,
    getSession,
    getSetupRequired,
    onForbidden,
    signOut,
    type About,
    type Session,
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

  let page = $state<Page>("instance");
  const may = (s: Session, p: Page) => {
    const needs = pageInfo(p).needs;
    return !needs || s.permissions.includes(needs);
  };
  // A page the User may no longer open falls back to the first.
  const shown = $derived(session && may(session, page) ? page : "instance");
  const info = $derived(pageInfo(shown));

  // The Instances, followed live while someone is signed in.
  const instances = new InstanceStore();
  $effect(() => {
    if (session) return instances.watch();
  });

  function newInstance() {
    page = "instance";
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
      page = "instance";
    } catch (e) {
      showError(e);
    }
  }
</script>

<ModeWatcher />
<Toaster position="top-center" />

{#if session}
  <Sidebar.Provider>
    <AppSidebar
      {session}
      {instances}
      current={shown}
      onOpen={(p) => (page = p)}
      onCreateInstance={newInstance}
      onSignOut={doSignOut}
      {about}
      sourceUrl={upstreamSourceUrl}
    />
    <Sidebar.Inset class="h-svh">
      <div
        class="flex h-12 shrink-0 items-center gap-2 border-b px-4 transition-[width,height] ease-linear"
      >
        <Sidebar.Trigger class="-ms-1" />
        <Separator orientation="vertical" class="me-2 data-vertical:h-4 data-vertical:self-auto" />
        <Breadcrumb.Root>
          <Breadcrumb.List>
            <Breadcrumb.Item class="hidden md:block">{info.section}</Breadcrumb.Item>
            <Breadcrumb.Separator class="hidden md:block" />
            {#if info.section === "Music" && instances.selected}
              <Breadcrumb.Item class="hidden md:block">{instances.selected.name}</Breadcrumb.Item>
              <Breadcrumb.Separator class="hidden md:block" />
            {/if}
            <Breadcrumb.Item>
              <Breadcrumb.Page>{info.title}</Breadcrumb.Page>
            </Breadcrumb.Item>
          </Breadcrumb.List>
        </Breadcrumb.Root>
      </div>

      <main class="min-h-0 flex-1 overflow-y-auto">
        <div class="p-4">
          {#if error}
            <p class="text-destructive" role="alert">The Host isn't answering: {error}</p>
          {:else if shown === "users"}
            <Users {session} />
          {:else if shown === "roles"}
            <Roles {session} onChanged={reloadSession} />
          {:else if shown === "account"}
            <Account {session} onSignOut={doSignOut} />
          {:else if shown === "voice"}
            <VoiceIdentities />
          {:else if shown === "playlists"}
            <Playlists permissions={session.permissions} userId={session.user.id} {instances} />
          {:else if shown === "library"}
            <Library permissions={session.permissions} userId={session.user.id} {instances} />
          {:else}
            <Instances
              {instances}
              permissions={session.permissions}
              userId={session.user.id}
            />
          {/if}
        </div>
      </main>

      {#if instances.selected}
        <footer class="shrink-0 border-t bg-background px-4 py-3">
          <PlayerBar {instances} />
        </footer>
      {/if}
    </Sidebar.Inset>
  </Sidebar.Provider>
{:else}
  <div class="grid min-h-svh grid-rows-[auto_1fr_auto]">
    <div class="flex items-center justify-between px-4 py-2">
      <span class="font-semibold">acoustic-bot</span>
      <ThemeMenu />
    </div>
    <main class="mx-auto w-full max-w-5xl px-4 py-6">
      {#if error}
        <p class="text-destructive" role="alert">The Host isn't answering: {error}</p>
      {:else if session === null}
        <SignInForm setup={setupRequired} onSignedIn={(s) => (session = s)} />
      {/if}
    </main>
    <footer class="flex flex-wrap items-center gap-2 px-4 py-3 text-sm text-muted-foreground">
      {#if about}
        <span>{about.name} {about.version}</span>
        <span aria-hidden="true">·</span>
        <span>{about.licence}</span>
        <span aria-hidden="true">·</span>
      {/if}
      <a
        class="underline-offset-4 hover:underline"
        href={about?.sourceUrl ?? upstreamSourceUrl}
        rel="noopener noreferrer">Source code</a
      >
    </footer>
  </div>
{/if}
