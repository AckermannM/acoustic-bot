<script lang="ts">
  import { ModeWatcher } from "mode-watcher";
  import ThemeMenu from "$lib/components/theme-menu.svelte";
  import SignInForm from "$lib/components/sign-in-form.svelte";
  import Instances from "$lib/components/instances.svelte";
  import Library from "$lib/components/library.svelte";
  import Queue from "$lib/components/queue.svelte";
  import Playlists from "$lib/components/playlists.svelte";
  import Users from "$lib/components/users.svelte";
  import Roles from "$lib/components/roles.svelte";
  import Activity from "$lib/components/activity.svelte";
  import Account from "$lib/components/account.svelte";
  import VoiceIdentities from "$lib/components/voice-identities.svelte";
  import MyApps from "$lib/components/my-apps.svelte";
  import PairApp from "$lib/components/pair-app.svelte";
  import Egresses from "$lib/components/egresses.svelte";
  import Sounds from "$lib/components/sounds.svelte";
  import ImportReport from "$lib/components/import-report.svelte";
  import AboutPage from "$lib/components/about.svelte";
  import AppSidebar from "$lib/components/app-sidebar.svelte";
  import PlayerBar from "$lib/components/player-bar.svelte";
  import { Toaster } from "$lib/components/ui/sonner/index.js";
  import * as Breadcrumb from "$lib/components/ui/breadcrumb/index.js";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import { Separator } from "$lib/components/ui/separator/index.js";
  import { Instances as InstanceStore } from "$lib/instances.svelte";
  import HostSettings from "$lib/components/host-settings.svelte";
  import TokenPage from "$lib/components/token-page.svelte";
  import { mayOpen, pageInfo, type Page } from "$lib/pages";
  import { isOn, type Features } from "$lib/features";
  import { tokenLink, type TokenLink } from "$lib/token-links";
  import { Navigation, follow, pageView } from "$lib/navigation.svelte";
  import { defaultSort, type Sort } from "$lib/router";
  import { toast } from "svelte-sonner";
  import { untrack } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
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
  const loadAbout = () => getAbout().then((a) => (about = a), showError);
  loadAbout();
  const emailEnabled = $derived(about?.emailEnabled ?? false);
  const resetByEmail = $derived(about?.passwordResetByEmail ?? false);
  // Which Feature switches are on; what is off is hidden.
  const features: Features = $derived(about?.features ?? {});

  // undefined while loading; null when signed out.
  let session = $state<Session | null | undefined>(undefined);
  let setupRequired = $state(false);

  // Where the User is, kept in the URL.
  const nav = new Navigation();
  $effect(() => nav.listen());
  const view = $derived(nav.route.view);
  /** The page shown; null for an unknown path. */
  const page = $derived<Page | null>(view.page === "notFound" ? null : view.page);
  const may = (s: Session, p: Page) => mayOpen(pageInfo(p), s, features, instances.permissions);

  // A link with a one-time token (an invite, a password reset, an email
  // confirmation) shows its own page, signed in or not, until it's done.
  let link = $state<TokenLink | null>(tokenLink(location.pathname, location.hash));
  function leaveLink() {
    link = null;
    // Leaves the token's URL without a history entry, so Back can't
    // return to a used link.
    nav.go({ view: { page: "instance" }, instance: null }, "redirect");
  }
  const info = $derived(page && pageInfo(page));
  const open = (p: Page) => nav.visit(pageView(p));

  // The Instances, followed live while someone is signed in. The URL names
  // the picked one; picking another changes the URL without a history
  // entry.
  const instances = new InstanceStore(
    () => nav.route.instance,
    (id) => nav.go({ ...nav.route, instance: id }, "pick"),
  );
  $effect(() => {
    if (session) return instances.watch();
  });
  // A link naming an Instance that's gone works without it, and says so,
  // unless the Instance was listed here before it went.
  const listedInstances = new SvelteSet<number>();
  $effect(() => {
    const named = nav.route.instance;
    const list = instances.list;
    if (!list) return;
    untrack(() => {
      if (named !== null && !list.some((i) => i.id === named)) {
        nav.go({ ...nav.route, instance: null }, "redirect");
        if (!listedInstances.has(named)) toast.error("That Instance doesn't exist any more");
      }
      for (const i of list) listedInstances.add(i.id);
    });
  });

  function newInstance() {
    open("instance");
    instances.creating = true;
  }

  // The Library's folder, search and sort, and the open Playlist, kept in
  // the URL. The sort stays the same from folder to folder. The folder and
  // search are passed on only when they change, not whenever the route
  // does (a sort, an Instance picked), so the Library fetches only then.
  const librarySort = () => (view.page === "library" ? view.sort : defaultSort);
  const libraryFolder = $derived(view.page === "library" ? view.folder : null);
  const libraryQuery = $derived(view.page === "library" ? view.query : "");
  const openFolder = (folder: number | null) =>
    nav.visit({ page: "library", folder, query: "", sort: librarySort() });
  const folderHref = (folder: number | null) =>
    nav.href({ page: "library", folder, query: "", sort: librarySort() });
  function sortLibrary(sort: Sort) {
    if (view.page !== "library") return;
    nav.go({ ...nav.route, view: { ...view, sort } }, "sort");
  }
  function search(query: string, committed: boolean) {
    if (view.page !== "library") return;
    nav.go({ ...nav.route, view: { ...view, query } }, committed ? "visit" : "type");
  }
  function folderGone() {
    nav.go({ ...nav.route, view: { page: "library", folder: null, query: "", sort: librarySort() } }, "redirect");
    toast.error("That folder doesn't exist any more", { description: "Showing the top of the Library." });
  }
  const openPlaylist = (playlist: number) => nav.visit({ page: "playlists", playlist });
  // A link to a Playlist that's gone says so; one deleted while open goes quietly.
  function playlistGone(shown: boolean) {
    nav.go({ ...nav.route, view: pageView("playlists") }, "redirect");
    if (!shown) toast.error("That Playlist doesn't exist any more", { description: "Showing all Playlists." });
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
      open("instance");
    } catch (e) {
      showError(e);
    }
  }
</script>

<ModeWatcher />
<Toaster position="top-center" />

{#if session && !link}
  <Sidebar.Provider>
    <AppSidebar
      {session}
      {instances}
      current={page}
      onOpen={open}
      href={(p) => nav.href(pageView(p))}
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
            {#if info}
              <Breadcrumb.Item class="hidden md:block">{info.section}</Breadcrumb.Item>
              <Breadcrumb.Separator class="hidden md:block" />
              {#if info.section === "Music" && instances.selected}
                <Breadcrumb.Item class="hidden md:block">{instances.selected.name}</Breadcrumb.Item>
                <Breadcrumb.Separator class="hidden md:block" />
              {/if}
            {/if}
            <Breadcrumb.Item>
              <Breadcrumb.Page>{info?.title ?? "Not found"}</Breadcrumb.Page>
            </Breadcrumb.Item>
          </Breadcrumb.List>
        </Breadcrumb.Root>
      </div>

      <main class="min-h-0 flex-1 overflow-y-auto">
        <div class="p-4">
          {#if error}
            <p class="text-destructive" role="alert">The Host isn't answering: {error}</p>
          {:else if !page || !info}
            <section class="grid justify-items-start gap-2">
              <h1 class="text-xl font-semibold">Not found</h1>
              <p class="text-muted-foreground">There's no page at this address.</p>
              <a
                class="underline underline-offset-4"
                href={nav.href(pageView("library"))}
                onclick={(e) => follow(e, () => open("library"))}>Go to the Library</a
              >
            </section>
          {:else if info.feature && !isOn(features, info.feature)}
            <p class="text-muted-foreground" role="status">{features[info.feature]?.reason}</p>
          {:else if !may(session, page)}
            <p class="text-muted-foreground" role="status">
              You don't have the Permission to open {info.title}.
            </p>
          {:else if view.page === "users"}
            <Users {session} {emailEnabled} />
          {:else if view.page === "roles"}
            <Roles {session} {features} onChanged={reloadSession} />
          {:else if view.page === "activity"}
            <Activity />
          {:else if view.page === "settings"}
            <HostSettings {session} {features} onChanged={loadAbout} />
          {:else if view.page === "import"}
            <ImportReport />
          {:else if view.page === "account"}
            <Account {session} {emailEnabled} onSignOut={doSignOut} onChanged={reloadSession} />
          {:else if view.page === "egresses"}
            <Egresses {session} hostVersion={about?.version} />
          {:else if view.page === "sounds"}
            <Sounds {instances} manage={session.permissions.includes("sounds.manage")} />
          {:else if view.page === "voice"}
            <VoiceIdentities />
          {:else if view.page === "apps"}
            <MyApps {instances} onPair={() => open("pair")} />
          {:else if view.page === "pair"}
            <PairApp
              code={view.code}
              {instances}
              onCode={(code) => nav.go({ ...nav.route, view: { page: "pair", code } }, "redirect")}
              onApproved={() => open("apps")}
            />
          {:else if view.page === "about"}
            <AboutPage {about} sourceUrl={upstreamSourceUrl} />
          {:else if view.page === "queue"}
            <Queue
              {instances}
              {features}
              onCreateInstance={session.permissions.includes("instances.manage") ? newInstance : undefined}
            />
          {:else if view.page === "playlists"}
            <Playlists
              permissions={session.permissions}
              {features}
              userId={session.user.id}
              {instances}
              openId={view.playlist}
              onOpen={openPlaylist}
              playlistHref={(playlist) => nav.href({ page: "playlists", playlist })}
              onGone={playlistGone}
            />
          {:else if view.page === "library"}
            <Library
              permissions={session.permissions}
              userId={session.user.id}
              {instances}
              folderId={libraryFolder}
              query={libraryQuery}
              sort={view.sort}
              onSort={sortLibrary}
              onOpenFolder={openFolder}
              {folderHref}
              onSearch={search}
              onFolderGone={folderGone}
            />
          {:else}
            <Instances {instances} permissions={session.permissions} />
          {/if}
        </div>
      </main>

      {#if instances.selected}
        <footer class="shrink-0 border-t bg-background px-4 py-3">
          <PlayerBar {instances} {features} />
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
      {:else if link}
        <TokenPage
          {link}
          onSignedIn={(s) => {
            session = s;
            leaveLink();
          }}
          onDone={() => {
            leaveLink();
            reloadSession();
          }}
        />
      {:else if session === null}
        <SignInForm setup={setupRequired} {resetByEmail} onSignedIn={(s) => (session = s)} />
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
