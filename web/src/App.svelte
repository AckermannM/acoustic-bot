<script lang="ts">
  import { ModeWatcher } from "mode-watcher";
  import ThemeMenu from "$lib/components/theme-menu.svelte";
  import SignInForm from "$lib/components/sign-in-form.svelte";
  import Instances from "$lib/components/instances.svelte";
  import Library from "$lib/components/library.svelte";
  import Users from "$lib/components/users.svelte";
  import Roles from "$lib/components/roles.svelte";
  import VoiceIdentities from "$lib/components/voice-identities.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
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

  // The pages the signed-in User may open; the first is the default.
  type View = "music" | "users" | "roles" | "voice";
  let view = $state<View>("music");
  const views = $derived(
    (
      [
        ["music", "Instances & Library", null],
        ["users", "Users", "users.manage"],
        ["roles", "Roles & Grants", "roles.manage"],
        ["voice", "Voice identities", null],
      ] as const
    ).filter(([, , p]) => p === null || session?.permissions.includes(p)),
  );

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

<div class="grid min-h-svh grid-rows-[auto_1fr_auto]">
  <header class="flex items-center justify-between border-b px-4 py-2">
    <span class="font-semibold">acoustic-bot</span>
    <div class="flex items-center gap-2">
      {#if session}
        <span class="text-sm text-muted-foreground">{session.user.username}</span>
        <Button variant="ghost" size="sm" onclick={doSignOut}>Sign out</Button>
      {/if}
      <ThemeMenu />
    </div>
  </header>

  <main class="mx-auto w-full max-w-5xl px-4 py-6">
    {#if error}
      <p class="text-destructive" role="alert">The Host isn't answering: {error}</p>
    {:else if session === null}
      <SignInForm setup={setupRequired} onSignedIn={(s) => (session = s)} />
    {:else if session}
      {#if views.length > 1}
        <nav class="mb-6 flex flex-wrap gap-1" aria-label="Pages">
          {#each views as [v, label] (v)}
            <Button
              size="sm"
              variant={view === v ? "secondary" : "ghost"}
              aria-current={view === v ? "page" : undefined}
              onclick={() => (view = v)}
            >
              {label}
            </Button>
          {/each}
        </nav>
      {/if}
      {#if view === "users" && session.permissions.includes("users.manage")}
        <Users {session} />
      {:else if view === "roles" && session.permissions.includes("roles.manage")}
        <Roles {session} onChanged={reloadSession} />
      {:else if view === "voice"}
        <VoiceIdentities />
      {:else}
        <div class="grid gap-10">
          <Instances permissions={session.permissions} userId={session.user.id} {tracks} />
          {#if session.permissions.includes("library.view")}
            <Library permissions={session.permissions} bind:tracks />
          {/if}
        </div>
      {/if}
    {/if}
  </main>

  <footer class="flex flex-wrap items-center gap-2 border-t px-4 py-3 text-sm text-muted-foreground">
    {#if about}
      <span>{about.name} {about.version}</span>
      <span aria-hidden="true">·</span>
      <span>{about.licence}</span>
      <span aria-hidden="true">·</span>
      <a class="underline-offset-4 hover:underline" href={about.sourceUrl} rel="noopener noreferrer">Source code</a>
    {:else if error}
      <a class="underline-offset-4 hover:underline" href={upstreamSourceUrl} rel="noopener noreferrer">Source code</a>
    {/if}
  </footer>
</div>
