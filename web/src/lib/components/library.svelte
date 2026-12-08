<script lang="ts">
  // The Library as a file manager: the open folder's subfolders and Tracks
  // in one table, and its Stations below, uploading more, adding Stations,
  // searching, fixing metadata, and playing and queueing Tracks and
  // Stations on the Instance picked in the sidebar. Audio never
  // plays or downloads in the browser: it leaves the Host only into voice
  // channels. The pieces live in ./library/.
  import FolderPlusIcon from "@lucide/svelte/icons/folder-plus";
  import ListChecksIcon from "@lucide/svelte/icons/list-checks";
  import RadioIcon from "@lucide/svelte/icons/radio";
  import SearchIcon from "@lucide/svelte/icons/search";
  import UploadIcon from "@lucide/svelte/icons/upload";
  import { untrack } from "svelte";
  import { MediaQuery, SvelteMap } from "svelte/reactivity";
  import { toast } from "svelte-sonner";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import {
    ApiError,
    connectInstance,
    createFolder,
    editFolder,
    enqueue,
    enqueueFolder,
    enqueueFront,
    enqueueStation,
    folderContents,
    listFolders,
    moveItems,
    playFolderOnInstance,
    playOnInstance,
    playStationOnInstance,
    searchLibrary,
    type Folder,
    type FolderContents,
    type Instance,
    type LibraryItems,
    type MovedItems,
    type SearchResult,
    type Station,
    type Track,
  } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";
  import { combine, onLibraryChange, touches, type LibraryChange } from "$lib/library-events";
  import type { Sort } from "$lib/router";
  import AddToPlaylistDialog from "./library/add-to-playlist-dialog.svelte";
  import DeleteDialog from "./library/delete-dialog.svelte";
  import EditTrackDialog from "./library/edit-track-dialog.svelte";
  import FolderPath from "./library/folder-path.svelte";
  import MoveDialog from "./library/move-dialog.svelte";
  import { freeName } from "./library/naming";
  import { RowDrag } from "./library/row-drag.svelte";
  import { itemKey, prune, split, undoMoves, type Item, type Move } from "./library/selection";
  import type { FolderItem, Row, TrackItem } from "./library/sort";
  import Table, { type Naming } from "./library/table.svelte";
  import StationDialog from "./library/station-dialog.svelte";
  import StationList from "./library/station-list.svelte";
  import UploadDialog from "./library/upload-dialog.svelte";
  import DropOverlay from "./library/drop-overlay.svelte";
  import UploadList from "./library/upload-list.svelte";
  import { uploads, type UploadTarget } from "$lib/uploads.svelte";

  let {
    permissions,
    userId,
    instances,
    folderId,
    query,
    sort,
    onSort,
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
    /** How the table is sorted, from the URL. */
    sort: Sort;
    onSort: (sort: Sort) => void;
    onOpenFolder: (id: number | null) => void;
    /** The URL of a folder, for its link. */
    folderHref: (id: number | null) => string;
    /** Puts a search in the URL; committed adds a history entry. */
    onSearch: (query: string, committed: boolean) => void;
    /** Called when the folder in the URL doesn't exist. */
    onFolderGone: () => void;
  } = $props();
  const can = (p: string) => permissions.includes(p);

  /** The open folder's contents, once loaded. */
  let contents = $state<FolderContents | null>(null);
  /** Every folder, for the Move to… picker and search results' folders. */
  let allFolders = $state<Folder[]>([]);
  let error = $state<string | null>(null);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
  const show = (e: unknown) => (error = message(e));

  /** Loads the open folder; a missing one drops back to the top. */
  async function load(id: number | null) {
    try {
      const got = await folderContents(id);
      if (id === folderId) [contents, error] = [got, null];
    } catch (e) {
      if (id !== folderId) return;
      // A link to a deleted folder, or the open folder deleted meanwhile.
      if (e instanceof ApiError && e.status === 404 && id !== null) onFolderGone();
      else show(e);
    }
  }

  async function loadFolders() {
    try {
      allFolders = await listFolders();
    } catch (e) {
      show(e);
    }
  }

  /** Shows the Library afresh after a change. */
  async function refresh() {
    await Promise.all([load(folderId), loadFolders(), search()]);
  }

  loadFolders();
  // Opening another folder loads only that folder.
  $effect(() => {
    const id = folderId;
    untrack(() => load(id));
  });

  // --- Folders -------------------------------------------------------

  const folderById = $derived(new Map(allFolders.map((f) => [f.id, f])));

  /** A folder's path from the top, "Library" for null. */
  function pathName(id: number | null) {
    const names: string[] = [];
    for (let f = id === null ? undefined : folderById.get(id); f && names.length <= allFolders.length; f = f.parentId === null ? undefined : folderById.get(f.parentId)) {
      names.unshift(f.name);
    }
    return ["Library", ...names].join(" / ");
  }

  /**
   * Where the keyboard goes once folder in shows: onto the row of folder
   * from, the one just left when going up, else onto the first row.
   */
  let refocus = $state<{ in: number | null; from: number | null } | null>(null);

  /**
   * Opens a folder. The keyboard stays in the table if it was there, or
   * nowhere, as it is once a folder's rows go: Enter, Alt+↑ and ↑/↓ go on
   * working without the mouse.
   */
  function openFolder(id: number | null) {
    const at = document.activeElement;
    const inTable = !at || at === document.body || at.closest("[data-library-table]") !== null;
    refocus = inTable ? { in: id, from: folderId } : null;
    onOpenFolder(id);
  }

  // The request lapses on going elsewhere (Back, Forward), and in an
  // empty folder, which has no row to focus.
  $effect(() => {
    if (!refocus) return;
    const empty = current !== null && !searching && current.folders.length + current.tracks.length === 0;
    if (refocus.in !== folderId || empty) refocus = null;
  });

  /** The open folder as loaded, and whether contents are for it. */
  const current = $derived(contents && (contents.folder?.id ?? null) === folderId ? contents : null);
  const openName = $derived(current?.folder?.name ?? "the Library");

  // --- Search --------------------------------------------------------

  /** What the query found in the whole Library, or null while not searching. */
  let results = $state<SearchResult | null>(null);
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
      if (run === searchRun) results = found;
    } catch (e) {
      if (run === searchRun) show(e);
    }
  }

  // Search as the User types, once they pause.
  $effect(() => {
    void query;
    const timer = setTimeout(search, 150);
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
  /** The open folder's Stations; a search finds none. */
  const shownStations = $derived<Station[]>(searching ? [] : (current?.stations ?? []));
  const shownFolders = $derived<FolderItem[]>(results?.folders ?? current?.folders ?? []);
  const shownTracks = $derived<TrackItem[]>(results?.tracks ?? current?.tracks ?? []);
  /** How many folders and Tracks a search found, as words. */
  const found = $derived(
    [
      shownFolders.length > 0 && (shownFolders.length === 1 ? "1 folder" : `${shownFolders.length} folders`),
      shownTracks.length > 0 && (shownTracks.length === 1 ? "1 Track" : `${shownTracks.length} Tracks`),
    ]
      .filter(Boolean)
      .join(" and "),
  );

  // --- Live changes --------------------------------------------------

  // Changes anyone makes, in this browser or another, arrive as the
  // folders they touched. What is shown is fetched again shortly after the
  // first, so a burst of changes, such as an upload of many files, costs one
  // fetch.
  let heard: LibraryChange = [];
  let catchUp: ReturnType<typeof setTimeout> | undefined;

  function hear(c: LibraryChange) {
    heard = combine(heard, c);
    catchUp ??= setTimeout(followChanges, 150);
  }

  function followChanges() {
    const c = heard;
    [heard, catchUp] = [[], undefined];
    if (touches(c, folderId, current?.ancestors.map((f) => f.id) ?? [])) load(folderId);
    if (results !== null) search();
    loadFolders();
  }

  $effect(() => {
    const stop = onLibraryChange(hear);
    return () => {
      stop();
      clearTimeout(catchUp);
    };
  });

  // --- Editing -------------------------------------------------------

  const organise = $derived(can("library.folders"));
  const mayEdit = (t: Track) =>
    can("library.edit.any") || (can("library.edit.own") && t.addedBy?.id === userId);
  const mayDelete = (t: Track | Station) =>
    can("library.delete.any") || (can("library.delete.own") && t.addedBy?.id === userId);
  const mayEditStation = (s: Station) =>
    can("library.edit.any") || (can("library.edit.own") && s.addedBy?.id === userId);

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

  // --- Uploading -----------------------------------------------------

  /** A folder's name for uploads into it, "the Library" for the top. */
  const folderLabel = (id: number | null) =>
    id === folderId
      ? openName
      : (folderById.get(id ?? 0)?.name ?? current?.folders.find((f) => f.id === id)?.name ?? "the folder");

  const uploadTarget = (id: number | null): UploadTarget => ({
    folderId: id,
    folderName: folderLabel(id),
    mayCreateFolders: organise,
  });

  /** Whether the Upload dialog is open. */
  let uploadOpen = $state(false);

  /** The folder row files dragged from the desktop would go into. */
  let dropFolder = $state<number | null>(null);

  let editDialog = $state<EditTrackDialog>();
  let moveDialog = $state<MoveDialog>();
  let deleteDialog = $state<DeleteDialog>();
  let playlistDialog = $state<AddToPlaylistDialog>();
  let stationDialog = $state<StationDialog>();

  // --- Selecting -----------------------------------------------------

  // Selecting is for moving and deleting several folders and Tracks.
  const mayDeleteSome = $derived(can("library.delete.own") || can("library.delete.any"));
  const selectable = $derived(organise || mayDeleteSome);
  let selecting = $state(false);
  /**
   * The selected folders and Tracks by key. It outlives opening folders
   * and searching, and goes with the Library page or with selecting.
   */
  const picked = new SvelteMap<string, Item>();
  const selection = $derived(selecting ? picked : null);

  function stopSelecting() {
    picked.clear();
    selecting = false;
  }

  // The selection keeps only what still exists, as the Library loads
  // afresh after any change, here or elsewhere.
  $effect(() => {
    const known = {
      folders: allFolders,
      listed: current ? { folder: current.folder?.id ?? null, tracks: current.tracks } : undefined,
      seen: results?.tracks ?? [],
    };
    untrack(() => {
      if (picked.size === 0) return;
      const kept = prune([...picked.values()], known);
      const keys = new Set(kept.map(itemKey));
      for (const key of picked.keys()) if (!keys.has(key)) picked.delete(key);
      for (const it of kept) picked.set(itemKey(it), it);
    });
  });

  const count = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n} ${many}`);

  // --- Moving and deleting -------------------------------------------

  /** Moves folders and Tracks, offering Undo, which puts each back where it was. */
  async function move(m: Move) {
    let moved: MovedItems;
    try {
      moved = await moveItems(m, m.target);
    } catch (e) {
      toast.error(message(e));
      return false;
    }
    const n = moved.folders.length + moved.tracks.length + moved.stations.length;
    toast.success(n === 1 ? "Moved" : `${n} items moved`, {
      description: `To ${pathName(m.target)}`,
      action: { label: "Undo", onClick: () => undoMove(moved) },
    });
    await refresh();
    return true;
  }

  async function undoMove(moved: MovedItems) {
    try {
      for (const back of undoMoves(moved)) await moveItems(back, back.target);
      toast.success("Move undone");
    } catch (e) {
      toast.error(message(e));
    }
    await refresh();
  }

  // With organise folders and a pointer that hovers, rows drag onto
  // folders to move there; touch screens keep Move to… only.
  const hovers = new MediaQuery("(hover: hover) and (pointer: fine)");
  const rowDrag = new RowDrag(
    (id) => folderById.get(id)?.parentId,
    (m) => void move(m),
  );
  const drag = $derived(organise && hovers.current ? rowDrag : null);

  function moveSelection() {
    const items = split(picked.values());
    moveDialog?.start(items, count(picked.size, "selected item", "selected items"));
  }

  /** Asks to delete folders and Tracks, in the dialog every delete goes through. */
  const askDelete = (items: LibraryItems) => deleteDialog?.start(items);

  const removeTrack = (t: Track) => askDelete({ folderIds: [], trackIds: [t.id] });
  const removeFolder = (f: Folder) => askDelete({ folderIds: [f.id], trackIds: [] });

  /** The Delete key: the selection while selecting, or else the row, if the User may. */
  function deleteKey(row: Row) {
    if (selecting) {
      if (picked.size > 0) askDelete(split(picked.values()));
    } else if (row.kind === "track" && mayDelete(row.track)) removeTrack(row.track);
    else if (row.kind === "folder" && organise) removeFolder(row.folder);
  }

  const removeStation = (s: Station) => askDelete({ folderIds: [], trackIds: [], stationIds: [s.id] });

  async function deleted(items: LibraryItems) {
    for (const id of items.folderIds) picked.delete(`f${id}`);
    for (const id of items.trackIds) picked.delete(`t${id}`);
    toast.success("Deleted");
    await refresh();
  }

  // --- Naming folders in place --------------------------------------

  /** The folder being named on its row, if any. */
  let naming = $state<Naming | null>(null);

  /** Starts naming a new folder in the open one. */
  function newFolder() {
    naming = { folder: null, initial: freeName("New folder", (current?.folders ?? []).map((f) => f.name)) };
  }

  // Naming ends on opening another folder or searching.
  $effect(() => {
    void [folderId, searching];
    naming = null;
  });

  /** Renames f, or creates a folder in the open one for null. */
  async function name(f: Folder | null, to: string): Promise<{ id: number } | { error: string }> {
    if (f && to === f.name) return { id: f.id };
    return saveFolder(() => (f ? editFolder(f.id, { name: to }) : createFolder(to, folderId)));
  }

  /** Creates a folder named to in parent, as Move to… does. */
  const createIn = (to: string, parent: number | null) => saveFolder(() => createFolder(to, parent));

  /** Saves a folder, then loads the Library afresh so every list holds it. */
  async function saveFolder(save: () => Promise<Folder>): Promise<{ id: number } | { error: string }> {
    try {
      const saved = await save();
      await refresh();
      return { id: saved.id };
    } catch (e) {
      return { error: message(e) };
    }
  }

  // --- Playlists -----------------------------------------------------

  // Adding to a Playlist needs one the User may edit, or may create.
  const playlistsEditable = $derived(
    ["playlists.create", "playlists.edit.own", "playlists.edit.any"].some(can),
  );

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
    needs: "playback.control",
    call: enqueueFront,
    callFolder: (i, f) => enqueueFolder(i, f, true),
    queues: true,
  };
  const addToQueue: Action = {
    label: "Add to Queue",
    needs: "playback.control",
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
  // What double-click, Enter and ▶ do. Without Control there is none.
  const primary = $derived(offered.includes(playNow) ? playNow : null);
  const connected = $derived(target?.status.state === "connected");
  // Whether Track and folder rows have a menu of things to do.
  const trackActionable = $derived(
    offered.length > 0 ||
      organise ||
      playlistsEditable ||
      ["library.edit.own", "library.edit.any", "library.delete.own", "library.delete.any"].some(can),
  );
  const folderActionable = $derived(organise || offered.length > 0 || playlistsEditable);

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
        const mine = !old.has(it.id) && it.addedBy === userId && !it.track.station && it.track.id === t.id;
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

  // Stations play now or join the Queue as Tracks do.
  const stationCalls = new Map<Action, (instance: number, station: number) => Promise<Instance>>([
    [playNow, playStationOnInstance],
    [playNext, (i, s) => enqueueStation(i, s, true)],
    [addToQueue, (i, s) => enqueueStation(i, s)],
  ]);

  async function runStation(a: Action, s: Station) {
    const i = target;
    const call = stationCalls.get(a);
    if (!i || !connected || !call) return;
    try {
      instances.replace(await call(i.id, s.id));
      toast.success(a.queues ? `Added to ${i.name}'s Queue` : `Playing on ${i.name}`, { description: s.name });
    } catch (e) {
      toast.error(message(e));
    }
  }

  const stationActionable = $derived(
    offered.length > 0 ||
      organise ||
      ["library.edit.own", "library.edit.any", "library.delete.own", "library.delete.any"].some(can),
  );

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
</script>

{#snippet trackItems(t: Track, Item: typeof DropdownMenu.Item, Separator: typeof DropdownMenu.Separator)}
  {#each offered as a (a.label)}
    <Item disabled={!connected} onSelect={() => run(a, t)}>{a.label}</Item>
  {/each}
  {#if playlistsEditable}
    <Item onSelect={() => playlistDialog?.start(trackName(t), { trackIds: [t.id] })}>Add to Playlist…</Item>
  {/if}
  {#if (offered.length > 0 || playlistsEditable) && (mayEdit(t) || organise || mayDelete(t))}
    <Separator />
  {/if}
  {#if mayEdit(t)}
    <Item onSelect={() => editDialog?.start(t)}>Edit details…</Item>
  {/if}
  {#if organise}
    <Item onSelect={() => moveDialog?.start({ folderIds: [], trackIds: [t.id] }, `"${t.title}"`, t.folderId)}>Move to…</Item>
  {/if}
  {#if mayDelete(t)}
    <Item variant="destructive" onSelect={() => removeTrack(t)}>Delete</Item>
  {/if}
{/snippet}

{#snippet stationItems(s: Station, Item: typeof DropdownMenu.Item, Separator: typeof DropdownMenu.Separator)}
  {#each offered as a (a.label)}
    <Item disabled={!connected} onSelect={() => runStation(a, s)}>{a.label}</Item>
  {/each}
  {#if offered.length > 0 && (mayEditStation(s) || organise || mayDelete(s))}
    <Separator />
  {/if}
  {#if mayEditStation(s)}
    <Item onSelect={() => stationDialog?.edit(s)}>Edit…</Item>
  {/if}
  {#if organise}
    <Item onSelect={() => moveDialog?.start({ folderIds: [], trackIds: [], stationIds: [s.id] }, `"${s.name}"`, s.folderId)}>Move to…</Item>
  {/if}
  {#if mayDelete(s)}
    <Item variant="destructive" onSelect={() => removeStation(s)}>Delete</Item>
  {/if}
{/snippet}

{#snippet folderItems(f: Folder, Item: typeof DropdownMenu.Item, Separator: typeof DropdownMenu.Separator)}
  {#each offered as a (a.label)}
    <Item disabled={!connected} onSelect={() => runFolder(a, f)}>{a.label}</Item>
  {/each}
  {#if playlistsEditable}
    <Item onSelect={() => playlistDialog?.start(`Everything in ${f.name}`, { folderIds: [f.id] })}>Add to Playlist…</Item>
  {/if}
  {#if organise}
    {#if offered.length > 0 || playlistsEditable}
      <Separator />
    {/if}
    <Item onSelect={() => (naming = { folder: f, initial: f.name })}>Rename…</Item>
    <Item onSelect={() => moveDialog?.start({ folderIds: [f.id], trackIds: [] }, `the folder "${f.name}"`, f.parentId)}>Move to…</Item>
    <Item variant="destructive" onSelect={() => removeFolder(f)}>Delete</Item>
  {/if}
{/snippet}

<section class="grid gap-4">
  {#if searching}
    <p class="text-sm text-muted-foreground" role="status">
      {#if results?.more}
        Showing the best {shownTracks.length} — type more to narrow it down.
      {:else if found}
        {found} found in the whole Library.
      {/if}
    </p>
  {:else}
    <FolderPath
      folder={current?.folder ?? null}
      ancestors={current?.ancestors ?? []}
      {folderHref}
      onOpenFolder={openFolder}
      {drag}
    />
  {/if}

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

  {#if uploads.items.length > 0}
    <UploadList {uploads} />
  {/if}

  {#if selecting}
    <div class="flex flex-wrap items-center gap-2 rounded-md border px-3 py-2 text-sm" role="toolbar" aria-label="Selection">
      <span class="mr-auto" role="status">{picked.size} selected</span>
      {#if organise}
        <Button size="sm" variant="outline" disabled={picked.size === 0} onclick={moveSelection}>Move to…</Button>
      {/if}
      <Button size="sm" variant="destructive" disabled={picked.size === 0} onclick={() => askDelete(split(picked.values()))}>
        Delete
      </Button>
      <Button size="sm" variant="ghost" disabled={picked.size === 0} onclick={() => picked.clear()}>Clear</Button>
    </div>
  {/if}

  <!-- One row of controls right above the table, all one height. -->
  <div class="flex flex-wrap items-center gap-2" role="toolbar" aria-label="Library">
    {#if selectable}
      <Button
        size="sm"
        variant={selecting ? "secondary" : "outline"}
        aria-pressed={selecting}
        onclick={() => (selecting ? stopSelecting() : (selecting = true))}
      >
        <ListChecksIcon />
        Select
      </Button>
    {/if}
    {#if organise}
      <!-- New folders go into the open folder, which search results hide. -->
      <Button size="sm" variant="outline" disabled={searching} onclick={newFolder}>
        <FolderPlusIcon />
        New folder
      </Button>
    {/if}
    {#if can("library.add")}
      <Button size="sm" variant="outline" onclick={() => (uploadOpen = true)}>
        <UploadIcon />
        Upload
      </Button>
      <!-- Stations go into the open folder, which search results hide. -->
      <Button size="sm" variant="outline" disabled={searching} onclick={() => stationDialog?.add(folderId, openName)}>
        <RadioIcon />
        Add Station
      </Button>
    {/if}
    <label class="relative min-w-48 flex-1">
      <span class="sr-only">Search the Library</span>
      <SearchIcon class="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input class="h-8 pl-8" type="search" placeholder="Search title, artist, album"
        value={query}
        oninput={(e) => onSearch(e.currentTarget.value, false)}
        onkeydown={(e) => e.key === "Enter" && commitSearch()}
        onblur={commitSearch}
      />
    </label>
  </div>

  {#if shownFolders.length === 0 && shownTracks.length === 0 && !naming}
    {#if (searching || current) && shownStations.length === 0}
      <p class="text-muted-foreground">
        {searching ? "Nothing in the Library matches." : folderId === null ? "No Tracks yet." : "This folder is empty."}
      </p>
    {/if}
  {:else}
    <Table
      folders={shownFolders}
      tracks={shownTracks}
      {sort}
      {onSort}
      {searching}
      folderName={(id) => (id === null ? "Library" : (folderById.get(id)?.name ?? ""))}
      {folderHref}
      onOpenFolder={openFolder}
      focus={refocus && refocus.in === folderId && current && !searching ? refocus : null}
      onFocused={() => (refocus = null)}
      {primary}
      {connected}
      onPlay={(t) => primary && run(primary, t)}
      trackMenu={trackActionable ? trackItems : null}
      folderMenu={folderActionable ? folderItems : null}
      onCopyTitle={copyTitle}
      {dropFolder}
      bind:naming
      onName={organise ? name : null}
      {selection}
      onDelete={deleteKey}
      onLeaveSelection={stopSelecting}
      {drag}
    />
  {/if}

  {#if shownStations.length > 0}
    <StationList
      stations={shownStations}
      {connected}
      onPlay={primary ? (s) => runStation(playNow, s) : null}
      menu={stationActionable ? stationItems : null}
    />
  {/if}
</section>

{#if can("library.add")}
  <UploadDialog
    bind:open={uploadOpen}
    folderName={openName}
    onFiles={(files) => uploads.addFiles(files, uploadTarget(folderId))}
  />
  <DropOverlay
    {folderId}
    folderName={folderLabel}
    bind:rowFolder={dropFolder}
    onDrop={(entries, files, into) => {
      uploadOpen = false;
      if (entries.length) void uploads.addEntries(entries, uploadTarget(into));
      else uploads.addFiles(files, uploadTarget(into));
    }}
  />
{/if}

<EditTrackDialog bind:this={editDialog} {change} />
<StationDialog bind:this={stationDialog} {change} />
<MoveDialog bind:this={moveDialog} folders={allFolders} {pathName} {move} onCreateFolder={createIn} />
<DeleteDialog bind:this={deleteDialog} onDeleted={deleted} />
<AddToPlaylistDialog bind:this={playlistDialog} {permissions} {userId} />
