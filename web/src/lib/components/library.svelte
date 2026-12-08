<script lang="ts">
  // The Library: its folders and Tracks, uploading more, searching, fixing
  // metadata, and playing and queueing Tracks on the Instance picked in the
  // sidebar. Audio never plays or downloads in the browser: it leaves the
  // Host only into voice channels.
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import FolderIcon from "@lucide/svelte/icons/folder";
  import FolderPlusIcon from "@lucide/svelte/icons/folder-plus";
  import MusicIcon from "@lucide/svelte/icons/music";
  import PlayIcon from "@lucide/svelte/icons/play";
  import SearchIcon from "@lucide/svelte/icons/search";
  import { SvelteSet } from "svelte/reactivity";
  import { toast } from "svelte-sonner";
  import { formatTime } from "$lib/utils";
  import * as Breadcrumb from "$lib/components/ui/breadcrumb/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as ContextMenu from "$lib/components/ui/context-menu/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import * as Tooltip from "$lib/components/ui/tooltip/index.js";
  import {
    addToPlaylist,
    connectInstance,
    createFolder,
    createPlaylist,
    deleteFolder,
    deleteTrack,
    editFolder,
    editTrack,
    enqueue,
    enqueueFolder,
    enqueueFront,
    listFolders,
    listPlaylists,
    listTracks,
    playFolderOnInstance,
    searchLibrary,
    playOnInstance,
    trackCoverUrl,
    uploadTracks,
    type Folder,
    type Instance,
    type Playlist,
    type PlaylistItems,
    type Track,
  } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";
  import { follow } from "$lib/navigation.svelte";

  let {
    permissions,
    userId,
    instances,
    folderId,
    query,
    onOpenFolder,
    folderHref,
    onSearch,
    onFolderGone,
  }: {
    permissions: string[];
    userId: number;
    instances: Instances;
    /** The folder being looked at, from the URL; null is the top of the Library. */
    folderId: number | null;
    /** The search typed, from the URL; "" for none. */
    query: string;
    onOpenFolder: (id: number | null) => void;
    /** The URL of a folder, for its link. */
    folderHref: (id: number | null) => string;
    /** Puts a search in the URL; committed adds a history entry. */
    onSearch: (query: string, committed: boolean) => void;
    /** Called when the folder in the URL doesn't exist. */
    onFolderGone: () => void;
  } = $props();
  const can = (p: string) => permissions.includes(p);

  let tracks = $state<Track[]>([]);
  let folders = $state<Folder[]>([]);
  /** Whether folders has been loaded. */
  let loaded = $state(false);
  let error = $state<string | null>(null);
  let uploading = $state(false);
  let input = $state<HTMLInputElement | null>(null);
  let chosen = $state<FileList | null>(null);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
  const show = (e: unknown) => (error = message(e));

  async function refresh() {
    try {
      [tracks, folders] = await Promise.all([listTracks(), listFolders()]);
      loaded = true;
    } catch (e) {
      show(e);
    }
    await search();
  }
  refresh();

  // --- Folders -------------------------------------------------------

  const folderById = $derived(new Map(folders.map((f) => [f.id, f])));

  /** The folders from the top down to id, id included. */
  function ancestry(id: number | null): Folder[] {
    const out: Folder[] = [];
    for (let f = id === null ? undefined : folderById.get(id); f; f = f.parentId === null ? undefined : folderById.get(f.parentId)) {
      out.unshift(f);
      if (out.length > folders.length) break; // a cycle can't happen, but never loop
    }
    return out;
  }
  const pathName = (id: number | null) =>
    ["Library", ...ancestry(id).map((f) => f.name)].join(" / ");

  // A link to a deleted folder, or the open folder deleted meanwhile,
  // drops back to the top.
  $effect(() => {
    if (loaded && folderId !== null && !folderById.has(folderId)) onFolderGone();
  });

  const crumbs = $derived(ancestry(folderId));
  const subfolders = $derived(folders.filter((f) => f.parentId === folderId));

  /** Whether folder id is f or inside it. */
  function within(id: number | null, f: Folder) {
    return ancestry(id).some((a) => a.id === f.id);
  }

  // --- Search --------------------------------------------------------

  /** The Tracks found for the query, or null while not searching. */
  let results = $state<Track[] | null>(null);
  /** Whether more Tracks matched than results holds. */
  let more = $state(false);
  let searchRun = 0;

  async function search() {
    const q = query.trim();
    const run = ++searchRun;
    if (!q) {
      results = null;
      return;
    }
    try {
      const found = await searchLibrary(q);
      if (run === searchRun) [results, more] = [found.tracks, found.more];
    } catch (e) {
      if (run === searchRun) show(e);
    }
  }

  // Search as the User types, once they pause.
  $effect(() => {
    void query;
    const timer = setTimeout(search, 250);
    return () => clearTimeout(timer);
  });

  // Each keystroke only replaces the URL; a search is committed, with a
  // history entry, on Enter, on leaving the box, or after 1 s without
  // typing.
  const commitSearch = () => onSearch(query, true);
  $effect(() => {
    void query;
    const timer = setTimeout(commitSearch, 1000);
    return () => clearTimeout(timer);
  });

  const searching = $derived(results !== null);
  const shown = $derived(results ?? tracks.filter((t) => t.folderId === folderId));

  // --- Uploads -------------------------------------------------------

  async function upload(e: SubmitEvent) {
    e.preventDefault();
    if (!chosen?.length) return;
    error = null;
    uploading = true;
    try {
      const added = await uploadTracks(chosen, folderId);
      if (input) input.value = "";
      chosen = null;
      toast.success(added.length === 1 ? "1 Track added" : `${added.length} Tracks added`, {
        description: pathName(folderId),
      });
    } catch (e) {
      show(e);
    } finally {
      uploading = false;
    }
    await refresh();
  }

  // --- Editing -------------------------------------------------------

  const organise = $derived(can("library.folders"));
  const mayEdit = (t: Track) =>
    can("library.edit.any") || (can("library.edit.own") && t.addedBy?.id === userId);
  const mayDelete = (t: Track) =>
    can("library.delete.any") || (can("library.delete.own") && t.addedBy?.id === userId);

  /** Runs a change to the Library, then shows it afresh; reports what went wrong. */
  async function change(f: () => Promise<unknown>, done?: string) {
    try {
      await f();
      if (done) toast.success(done);
      await refresh();
      return true;
    } catch (e) {
      toast.error(message(e));
      return false;
    }
  }

  // The Track whose details are being edited.
  let editing = $state<{ track: Track; title: string; artist: string; album: string } | null>(null);

  function startEdit(t: Track) {
    editing = { track: t, title: t.title, artist: t.artist, album: t.album };
  }

  async function saveEdit(e: SubmitEvent) {
    e.preventDefault();
    const ed = editing;
    if (!ed) return;
    const { title, artist, album } = ed;
    if (await change(() => editTrack(ed.track.id, { title, artist, album }))) editing = null;
  }

  async function removeTrack(t: Track) {
    // Warn about every Playlist the Track leaves.
    let usedIn: Playlist[];
    try {
      usedIn = await listPlaylists(t.id);
    } catch (e) {
      toast.error(message(e));
      return;
    }
    let question = `Delete "${trackName(t)}" from the Library? This can't be undone.`;
    if (usedIn.length > 0) {
      const names = usedIn.map((p) => `• ${p.name}`).join("\n");
      question += `\n\nIt will also be taken out of ${usedIn.length === 1 ? "this Playlist" : `these ${usedIn.length} Playlists`}:\n${names}`;
    }
    if (!window.confirm(question)) return;
    await change(() => deleteTrack(t.id), "Track deleted");
  }

  // A folder being created (folder null) or renamed.
  let naming = $state<{ folder: Folder | null; name: string } | null>(null);

  async function saveName(e: SubmitEvent) {
    e.preventDefault();
    const n = naming;
    if (!n) return;
    const ok = await change(() =>
      n.folder ? editFolder(n.folder.id, { name: n.name }) : createFolder(n.name, folderId),
    );
    if (ok) naming = null;
  }

  async function removeFolder(f: Folder) {
    if (!window.confirm(`Delete the empty folder "${f.name}"?`)) return;
    await change(() => deleteFolder(f.id), "Folder deleted");
  }

  // A Track or folder being moved, and the folder it goes to ("" for the
  // top).
  let moving = $state<{ track?: Track; folder?: Folder; to: string } | null>(null);

  function startMove(item: { track?: Track; folder?: Folder }) {
    const from = item.track?.folderId ?? item.folder?.parentId ?? null;
    moving = { ...item, to: from === null ? "" : String(from) };
  }

  // Where the item being moved can go, as paths: a folder never into
  // itself or its own subfolders.
  const targets = $derived(
    [
      { value: "", label: "Library" },
      ...folders
        .filter((f) => !moving?.folder || !within(f.id, moving.folder))
        .map((f) => ({ value: String(f.id), label: pathName(f.id) })),
    ].sort((a, b) => a.label.localeCompare(b.label)),
  );

  async function saveMove(e: SubmitEvent) {
    e.preventDefault();
    const m = moving;
    if (!m) return;
    const to = m.to === "" ? null : Number(m.to);
    const ok = await change(() =>
      m.track ? editTrack(m.track.id, { folderId: to }) : editFolder(m.folder!.id, { parentId: to }),
    );
    if (ok) moving = null;
  }

  // --- Playlists -----------------------------------------------------

  // Adding to a Playlist needs one the User may edit, or may create.
  const playlistsEditable = $derived(
    ["playlists.create", "playlists.edit.own", "playlists.edit.any"].some(can),
  );

  // Tracks or a folder being added to a Playlist: an existing one by ID,
  // or "" for a new one with name.
  let adding = $state<{
    label: string;
    items: PlaylistItems;
    choices: Playlist[];
    to: string;
    name: string;
  } | null>(null);

  async function startAdd(label: string, items: PlaylistItems) {
    let all: Playlist[];
    try {
      all = await listPlaylists();
    } catch (e) {
      toast.error(message(e));
      return;
    }
    const choices = all.filter(
      (p) => can("playlists.edit.any") || (can("playlists.edit.own") && p.createdBy?.id === userId),
    );
    if (choices.length === 0 && !can("playlists.create")) {
      toast.error("There's no Playlist you may add to");
      return;
    }
    adding = { label, items, choices, to: choices.length ? String(choices[0].id) : "", name: "" };
  }

  async function saveAdd(e: SubmitEvent) {
    e.preventDefault();
    const a = adding;
    if (!a) return;
    try {
      const p = a.to === "" ? await createPlaylist(a.name, a.items) : await addToPlaylist(Number(a.to), a.items);
      adding = null;
      toast.success(`Added to ${p.name}`, { description: `${a.label} · ${p.length === 1 ? "1 Track" : `${p.length} Tracks`} now` });
    } catch (err) {
      toast.error(message(err));
    }
  }

  // --- Playing -------------------------------------------------------

  // What a row can do with its Track or folder on the picked Instance, each
  // with the Permission it needs there, in menu order.
  type Action = {
    label: string;
    needs: string;
    call: (instance: number, track: number) => Promise<Instance>;
    /** The same for a folder's Tracks, in tree order. */
    callFolder: (instance: number, folder: number) => Promise<Instance>;
    /** Whether the Track joins the Queue rather than replacing what plays. */
    queues: boolean;
  };
  const playNow: Action = {
    label: "Play now",
    needs: "playback.control",
    call: playOnInstance,
    callFolder: playFolderOnInstance,
    queues: false,
  };
  const playNext: Action = {
    label: "Play next",
    needs: "queue.add_front",
    call: enqueueFront,
    callFolder: (i, f) => enqueueFolder(i, f, true),
    queues: true,
  };
  const addToQueue: Action = {
    label: "Add to Queue",
    needs: "queue.add",
    call: enqueue,
    callFolder: (i, f) => enqueueFolder(i, f),
    queues: true,
  };

  const target = $derived(instances.selected);
  // Without an Instance, Host-wide Permissions say which actions to show.
  const offered = $derived(
    [playNow, playNext, addToQueue].filter((a) =>
      (target?.permissions ?? permissions).includes(a.needs),
    ),
  );
  // What double-click, Enter and ▶ do.
  const primary = $derived(
    offered.includes(playNow) ? playNow : offered.includes(addToQueue) ? addToQueue : null,
  );
  const connected = $derived(target?.status.state === "connected");
  // Whether any row has a menu of things to do.
  const actionable = $derived(
    offered.length > 0 ||
      organise ||
      playlistsEditable ||
      ["library.edit.own", "library.edit.any", "library.delete.own", "library.delete.any"].some(can),
  );

  const trackName = (t: Track) => (t.artist ? `${t.artist} – ${t.title}` : t.title);

  /**
   * What the toast says once the Host has done a with t on before,
   * answering with after.
   */
  function confirmation(a: Action, t: Track, before: Instance, after: Instance) {
    if (a.queues) {
      // The item just added is the User's for t that wasn't queued before,
      // the newest of them if they added t again meanwhile: Queue item IDs
      // only grow. With none, the Instance was idle and plays t at once.
      const old = new Set(before.status.queue.map((it) => it.id));
      const q = after.status.queue;
      let at = -1;
      q.forEach((it, n) => {
        const mine = !old.has(it.id) && it.addedBy === userId && it.track.id === t.id;
        if (mine && (at < 0 || it.id > q[at].id)) at = n;
      });
      if (at >= 0) return `Added to ${after.name}'s Queue at position ${at + 1}`;
    }
    return `Playing on ${after.name}`;
  }

  async function run(a: Action, t: Track) {
    const i = target;
    if (!i || !connected) return;
    try {
      const after = await a.call(i.id, t.id);
      instances.replace(after);
      toast.success(confirmation(a, t, i, after), { description: trackName(t) });
    } catch (e) {
      toast.error(message(e));
    }
  }

  async function runFolder(a: Action, f: Folder) {
    const i = target;
    if (!i || !connected) return;
    try {
      instances.replace(await a.callFolder(i.id, f.id));
      toast.success(a.queues ? `Added to ${i.name}'s Queue` : `Playing on ${i.name}`, {
        description: `Everything in ${f.name}`,
      });
    } catch (e) {
      toast.error(message(e));
    }
  }

  // Rows can't be selected, as right-click opens their menu: it copies
  // the title instead.
  async function copyTitle(t: Track) {
    try {
      await navigator.clipboard.writeText(t.title);
      toast.success("Title copied", { description: t.title });
    } catch {
      toast.error("The browser didn't allow copying here");
    }
  }

  async function connect(i: Instance) {
    try {
      instances.replace(await connectInstance(i.id));
    } catch (e) {
      toast.error(message(e));
    }
  }

  // The row's own Enter and double-click, not those of its ▶ and ⋯, nor a
  // held key's repeats.
  function onRowKey(e: KeyboardEvent, t: Track) {
    if (e.key !== "Enter" || e.repeat || e.target !== e.currentTarget || !primary) return;
    e.preventDefault();
    run(primary, t);
  }

  function onRowDoubleClick(e: MouseEvent, t: Track) {
    if (!primary || (e.target as Element).closest("button")) return;
    run(primary, t);
  }

  // Cover art that failed to load shows the placeholder instead.
  const brokenCovers = new SvelteSet<number>();

  // ▶ and ⋯ show on hover and focus, and always on touch screens.
  const reveal =
    "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100 group-data-[state=open]:opacity-100 pointer-coarse:opacity-100";
</script>

{#snippet trackItems(t: Track, Item: typeof DropdownMenu.Item, Separator: typeof DropdownMenu.Separator)}
  {#each offered as a (a.label)}
    <Item disabled={!connected} onSelect={() => run(a, t)}>{a.label}</Item>
  {/each}
  {#if playlistsEditable}
    <Item onSelect={() => startAdd(trackName(t), { trackIds: [t.id] })}>Add to Playlist…</Item>
  {/if}
  {#if (offered.length > 0 || playlistsEditable) && (mayEdit(t) || organise || mayDelete(t))}
    <Separator />
  {/if}
  {#if mayEdit(t)}
    <Item onSelect={() => startEdit(t)}>Edit details…</Item>
  {/if}
  {#if organise}
    <Item onSelect={() => startMove({ track: t })}>Move to…</Item>
  {/if}
  {#if mayDelete(t)}
    <Item variant="destructive" onSelect={() => removeTrack(t)}>Delete</Item>
  {/if}
{/snippet}

<section class="grid gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h1 class="text-xl font-semibold">Library</h1>
    <label class="relative w-full sm:w-72">
      <span class="sr-only">Search the Library</span>
      <SearchIcon class="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input class="pl-8" type="search" placeholder="Search title, artist, album"
        value={query}
        oninput={(e) => onSearch(e.currentTarget.value, false)}
        onkeydown={(e) => e.key === "Enter" && commitSearch()}
        onblur={commitSearch}
      />
    </label>
  </div>

  {#if offered.length > 0 && instances.list && !connected}
    <div class="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2 text-sm" role="status">
      {#if !target}
        <span class="text-muted-foreground">There's no Instance to play on yet.</span>
      {:else if target.status.state === "disconnected"}
        <span class="text-muted-foreground">{target.name} isn't connected.</span>
        {#if target.permissions.includes("instance.connect")}
          <Button size="sm" onclick={() => connect(target)}>Connect</Button>
        {/if}
      {:else}
        <span class="text-muted-foreground">{target.name} is {target.status.state}…</span>
      {/if}
    </div>
  {/if}

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if searching}
    <p class="text-sm text-muted-foreground" role="status">
      {#if more}
        The best {shown.length} Tracks in the whole Library. Type more to narrow it down.
      {:else}
        {shown.length === 1 ? "1 Track" : `${shown.length} Tracks`} found in the whole Library.
      {/if}
    </p>
  {:else}
    <div class="flex flex-wrap items-center justify-between gap-2">
      <Breadcrumb.Root>
        <Breadcrumb.List>
          <Breadcrumb.Item>
            {#if folderId === null}
              <Breadcrumb.Page>Library</Breadcrumb.Page>
            {:else}
              <Breadcrumb.Link href={folderHref(null)} onclick={(e) => follow(e, () => onOpenFolder(null))}>Library</Breadcrumb.Link>
            {/if}
          </Breadcrumb.Item>
          {#each crumbs as f, n (f.id)}
            <Breadcrumb.Separator />
            <Breadcrumb.Item>
              {#if n === crumbs.length - 1}
                <Breadcrumb.Page>{f.name}</Breadcrumb.Page>
              {:else}
                <Breadcrumb.Link href={folderHref(f.id)} onclick={(e) => follow(e, () => onOpenFolder(f.id))}>{f.name}</Breadcrumb.Link>
              {/if}
            </Breadcrumb.Item>
          {/each}
        </Breadcrumb.List>
      </Breadcrumb.Root>
      {#if organise}
        <Button size="sm" variant="outline" onclick={() => (naming = { folder: null, name: "" })}>
          <FolderPlusIcon />
          New folder
        </Button>
      {/if}
    </div>

    {#if can("library.add")}
      <Card.Root>
        <Card.Content>
          <form class="flex flex-wrap items-end gap-2" onsubmit={upload}>
            <label class="grid gap-1 text-sm">
              Audio files to add to {crumbs.at(-1)?.name ?? "the Library"}
              <input
                bind:this={input}
                bind:files={chosen}
                class="text-sm file:mr-2 file:rounded-md file:border file:bg-background file:px-2 file:py-1"
                type="file"
                accept="audio/*"
                multiple
              />
            </label>
            <Button type="submit" size="sm" disabled={uploading || !chosen?.length}>
              {uploading ? "Uploading…" : "Upload"}
            </Button>
          </form>
        </Card.Content>
      </Card.Root>
    {/if}

    {#if subfolders.length > 0}
      <ul class="grid gap-1 sm:grid-cols-2 lg:grid-cols-3" aria-label="Folders">
        {#each subfolders as f (f.id)}
          <li class="group flex items-center gap-1 rounded-md border pr-1 hover:bg-muted/50">
            <a
              href={folderHref(f.id)}
              class="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-md"
              onclick={(e) => follow(e, () => onOpenFolder(f.id))}
            >
              <FolderIcon class="size-4 shrink-0 text-muted-foreground" />
              <span class="truncate">{f.name}</span>
            </a>
            {#if organise || offered.length > 0 || playlistsEditable}
              <DropdownMenu.Root>
                <DropdownMenu.Trigger>
                  {#snippet child({ props })}
                    <Button {...props} size="icon-xs" variant="ghost" class={reveal} aria-label="More for folder {f.name}">
                      <EllipsisIcon />
                    </Button>
                  {/snippet}
                </DropdownMenu.Trigger>
                <DropdownMenu.Content align="end" class="min-w-44">
                  {#each offered as a (a.label)}
                    <DropdownMenu.Item disabled={!connected} onSelect={() => runFolder(a, f)}>{a.label}</DropdownMenu.Item>
                  {/each}
                  {#if playlistsEditable}
                    <DropdownMenu.Item onSelect={() => startAdd(`Everything in ${f.name}`, { folderIds: [f.id] })}>
                      Add to Playlist…
                    </DropdownMenu.Item>
                  {/if}
                  {#if organise}
                    {#if offered.length > 0 || playlistsEditable}
                      <DropdownMenu.Separator />
                    {/if}
                    <DropdownMenu.Item onSelect={() => (naming = { folder: f, name: f.name })}>Rename…</DropdownMenu.Item>
                    <DropdownMenu.Item onSelect={() => startMove({ folder: f })}>Move to…</DropdownMenu.Item>
                    <DropdownMenu.Item variant="destructive" onSelect={() => removeFolder(f)}>Delete</DropdownMenu.Item>
                  {/if}
                </DropdownMenu.Content>
              </DropdownMenu.Root>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}

  {#if shown.length === 0}
    <p class="text-muted-foreground">
      {searching ? "No Track matches." : subfolders.length > 0 ? "No Tracks in this folder." : folderId === null ? "No Tracks yet." : "This folder is empty."}
    </p>
  {:else}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="text-left text-muted-foreground">
          <tr>
            {#if primary}
              <th class="w-8 py-1"><span class="sr-only">{primary.label}</span></th>
            {/if}
            <th class="w-10 py-1"><span class="sr-only">Cover</span></th>
            <th class="py-1 pr-4 font-normal">Title</th>
            <th class="py-1 pr-4 font-normal">Artist</th>
            <th class="py-1 pr-4 font-normal">Album</th>
            {#if searching}
              <th class="py-1 pr-4 font-normal">Folder</th>
            {/if}
            <th class="py-1 pr-4 font-normal">Added by</th>
            <th class="py-1 pr-4 text-right font-normal">Length</th>
            <th class="py-1 text-right font-normal">Plays</th>
            {#if actionable}
              <th class="w-8 py-1"><span class="sr-only">More</span></th>
            {/if}
          </tr>
        </thead>
        <tbody>
          {#each shown as t (t.id)}
            <ContextMenu.Root>
              <ContextMenu.Trigger
                class={[
                  "group border-t",
                  actionable &&
                    "outline-none hover:bg-muted/50 focus-visible:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset data-[state=open]:bg-muted",
                ]}
                tabindex={actionable ? 0 : undefined}
                ondblclick={primary ? (e) => onRowDoubleClick(e, t) : undefined}
                onkeydown={actionable ? (e) => onRowKey(e, t) : undefined}
              >
                {#snippet child({ props })}
                  <tr {...props}>
                    {#if primary}
                      <td class="py-1">
                        <Tooltip.Root>
                          <Tooltip.Trigger>
                            {#snippet child({ props })}
                              <Button
                                {...props}
                                size="icon-xs"
                                variant="ghost"
                                class={reveal}
                                aria-label="{primary.label}: {t.title}"
                                disabled={!connected}
                                onclick={() => run(primary, t)}
                              >
                                <PlayIcon />
                              </Button>
                            {/snippet}
                          </Tooltip.Trigger>
                          <Tooltip.Content>{primary.label}</Tooltip.Content>
                        </Tooltip.Root>
                      </td>
                    {/if}
                    <td class="py-1 pr-2">
                      {#if t.hasCover && !brokenCovers.has(t.id)}
                        <img
                          src={trackCoverUrl(t.id)}
                          alt=""
                          loading="lazy"
                          class="size-8 rounded object-cover"
                          onerror={() => brokenCovers.add(t.id)}
                        />
                      {:else}
                        <div class="grid size-8 place-items-center rounded bg-muted text-muted-foreground">
                          <MusicIcon class="size-4" />
                        </div>
                      {/if}
                    </td>
                    <td class="py-1 pr-4">{t.title}</td>
                    <td class="py-1 pr-4">{t.artist}</td>
                    <td class="py-1 pr-4">{t.album}</td>
                    {#if searching}
                      <td class="py-1 pr-4">
                        <a
                          href={folderHref(t.folderId)}
                          class="text-left text-muted-foreground underline-offset-4 hover:underline"
                          onclick={(e) => follow(e, () => onOpenFolder(t.folderId))}
                        >
                          {t.folderId === null ? "Library" : (folderById.get(t.folderId)?.name ?? "")}
                        </a>
                      </td>
                    {/if}
                    <td class="py-1 pr-4 text-muted-foreground">{t.addedBy?.username ?? ""}</td>
                    <td class="py-1 pr-4 text-right tabular-nums">{t.durationMs ? formatTime(t.durationMs) : ""}</td>
                    <td class="py-1 text-right tabular-nums">{t.playCount}</td>
                    {#if actionable}
                      <td class="py-1 pl-2">
                        <DropdownMenu.Root>
                          <DropdownMenu.Trigger>
                            {#snippet child({ props })}
                              <Button
                                {...props}
                                size="icon-xs"
                                variant="ghost"
                                class={reveal}
                                aria-label="More for {t.title}"
                              >
                                <EllipsisIcon />
                              </Button>
                            {/snippet}
                          </DropdownMenu.Trigger>
                          <DropdownMenu.Content align="end">
                            {@render trackItems(t, DropdownMenu.Item, DropdownMenu.Separator)}
                          </DropdownMenu.Content>
                        </DropdownMenu.Root>
                      </td>
                    {/if}
                  </tr>
                {/snippet}
              </ContextMenu.Trigger>
              <ContextMenu.Content>
                {@render trackItems(t, ContextMenu.Item, ContextMenu.Separator)}
                {#if actionable}
                  <ContextMenu.Separator />
                {/if}
                <ContextMenu.Item onSelect={() => copyTitle(t)}>Copy title</ContextMenu.Item>
              </ContextMenu.Content>
            </ContextMenu.Root>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<Dialog.Root open={editing !== null} onOpenChange={(o) => !o && (editing = null)}>
  <Dialog.Content>
    {#if editing}
      <form class="grid gap-4" onsubmit={saveEdit}>
        <Dialog.Header>
          <Dialog.Title>Edit details</Dialog.Title>
          <Dialog.Description>Changes are kept in the Library; the uploaded file stays as it is.</Dialog.Description>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="track-title">Title</Label>
          <Input id="track-title" required maxlength={255} bind:value={editing.title} />
        </div>
        <div class="grid gap-2">
          <Label for="track-artist">Artist</Label>
          <Input id="track-artist" maxlength={255} bind:value={editing.artist} />
        </div>
        <div class="grid gap-2">
          <Label for="track-album">Album</Label>
          <Input id="track-album" maxlength={255} bind:value={editing.album} />
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (editing = null)}>Cancel</Button>
          <Button type="submit">Save</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root open={naming !== null} onOpenChange={(o) => !o && (naming = null)}>
  <Dialog.Content>
    {#if naming}
      <form class="grid gap-4" onsubmit={saveName}>
        <Dialog.Header>
          <Dialog.Title>{naming.folder ? "Rename folder" : "New folder"}</Dialog.Title>
          {#if !naming.folder}
            <Dialog.Description>In {pathName(folderId)}.</Dialog.Description>
          {/if}
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="folder-name">Name</Label>
          <Input id="folder-name" autocomplete="off" data-1p-ignore data-lpignore="true" data-bwignore required maxlength={255} bind:value={naming.name} />
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (naming = null)}>Cancel</Button>
          <Button type="submit">{naming.folder ? "Rename" : "Create"}</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root open={moving !== null} onOpenChange={(o) => !o && (moving = null)}>
  <Dialog.Content>
    {#if moving}
      <form class="grid gap-4" onsubmit={saveMove}>
        <Dialog.Header>
          <Dialog.Title>Move {moving.track ? `"${moving.track.title}"` : `the folder "${moving.folder?.name}"`}</Dialog.Title>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="move-to">To</Label>
          <select
            id="move-to"
            class="h-9 rounded-md border bg-background px-2 text-sm"
            bind:value={moving.to}
          >
            {#each targets as o (o.value)}
              <option value={o.value}>{o.label}</option>
            {/each}
          </select>
        </div>
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (moving = null)}>Cancel</Button>
          <Button type="submit">Move</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root open={adding !== null} onOpenChange={(o) => !o && (adding = null)}>
  <Dialog.Content>
    {#if adding}
      <form class="grid gap-4" onsubmit={saveAdd}>
        <Dialog.Header>
          <Dialog.Title>Add to Playlist</Dialog.Title>
          <Dialog.Description>{adding.label}</Dialog.Description>
        </Dialog.Header>
        <div class="grid gap-2">
          <Label for="add-to-playlist">Playlist</Label>
          <select id="add-to-playlist" class="h-9 rounded-md border bg-background px-2 text-sm" bind:value={adding.to}>
            {#each adding.choices as p (p.id)}
              <option value={String(p.id)}>{p.name}</option>
            {/each}
            {#if can("playlists.create")}
              <option value="">New Playlist…</option>
            {/if}
          </select>
        </div>
        {#if adding.to === ""}
          <div class="grid gap-2">
            <Label for="new-playlist-name">Name of the new Playlist</Label>
            <Input id="new-playlist-name" autocomplete="off" data-1p-ignore data-lpignore="true" data-bwignore required maxlength={255} bind:value={adding.name} />
          </div>
        {/if}
        <Dialog.Footer>
          <Button type="button" variant="outline" onclick={() => (adding = null)}>Cancel</Button>
          <Button type="submit">Add</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
