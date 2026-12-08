<script lang="ts" module>
  import type { Folder } from "$lib/api";

  /** A folder being named in place: an existing one, or null for a new one. */
  export type Naming = { folder: Folder | null; initial: string };
</script>

<script lang="ts">
  // The Library's file-manager table: the open folder's subfolders, then
  // its Tracks (or a search's folders and Tracks), sortable by column with folders
  // always on top. ↑/↓, Home/End move between rows; Enter and double-click
  // open a folder or do a Track's primary action. F2 renames a folder in
  // place, and a new folder is named on its own row at the top. Delete
  // asks to delete the focused row. While selecting, checkboxes replace ▶:
  // Shift+click selects a range, Ctrl/⌘+click toggles a row, Ctrl/⌘+A
  // selects every row, Space, Enter and double-click toggle the focused
  // row, Shift+↑/↓ extend the selection, and Esc clears it, then leaves
  // selecting. Rows drag onto folder rows to move there (the whole
  // selection when a selected row is dragged). Long lists render only the
  // rows near the screen.
  import ArrowDownIcon from "@lucide/svelte/icons/arrow-down";
  import ArrowUpIcon from "@lucide/svelte/icons/arrow-up";
  import CheckIcon from "@lucide/svelte/icons/check";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import FolderIcon from "@lucide/svelte/icons/folder";
  import MinusIcon from "@lucide/svelte/icons/minus";
  import MusicIcon from "@lucide/svelte/icons/music";
  import PlayIcon from "@lucide/svelte/icons/play";
  import { tick, untrack, type Snippet } from "svelte";
  import { SvelteSet, type SvelteMap } from "svelte/reactivity";
  import { trackCoverUrl, type Track } from "$lib/api";
  import type { Sort, SortColumn } from "$lib/router";
  import { formatTime } from "$lib/utils";
  import { follow } from "$lib/navigation.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as ContextMenu from "$lib/components/ui/context-menu/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import * as Tooltip from "$lib/components/ui/tooltip/index.js";
  import FolderNameInput from "./folder-name-input.svelte";
  import Highlighted from "./highlighted.svelte";
  import { dropClass, type RowDrag } from "./row-drag.svelte";
  import { itemKey, rowItem, type Item } from "./selection";
  import { bestFirst, sortRows, type FolderItem, type Row, type TrackItem } from "./sort";

  type Menu<T> = Snippet<[T, typeof DropdownMenu.Item, typeof DropdownMenu.Separator]>;

  let {
    folders,
    tracks,
    sort,
    onSort,
    searching,
    folderName,
    folderHref,
    onOpenFolder,
    focus = null,
    onFocused,
    primary,
    connected,
    onPlay,
    trackMenu,
    folderMenu,
    onCopyTitle,
    dropFolder = null,
    naming = $bindable(),
    onName,
    selection,
    onDelete,
    onLeaveSelection,
    drag = null,
  }: {
    folders: FolderItem[];
    tracks: TrackItem[];
    sort: Sort;
    onSort: (sort: Sort) => void;
    /**
     * Whether folders and tracks are a search's results, best first, with
     * the letters matched in bold and the folder each is in shown.
     */
    searching: boolean;
    /** The name of a folder a search result is in. */
    folderName: (id: number | null) => string;
    folderHref: (id: number | null) => string;
    onOpenFolder: (id: number | null) => void;
    /**
     * Asks for the keyboard to go onto the row of folder from, or the first
     * row without one; onFocused is called once it has.
     */
    focus?: { from: number | null } | null;
    onFocused?: () => void;
    /** What Enter, double-click and ▶ do to a Track, if anything. */
    primary: { label: string } | null;
    /** Whether the primary action can run now. */
    connected: boolean;
    onPlay: (t: Track) => void;
    /** A Track's menu items, or null when there are none. */
    trackMenu: Menu<Track> | null;
    /** A folder's menu items, or null when there are none. */
    folderMenu: Menu<FolderItem> | null;
    onCopyTitle: (t: Track) => void;
    /** The folder row that files dragged from the desktop would drop into. */
    dropFolder?: number | null;
    /** The folder being named in place, if any; set it to start naming. */
    naming: Naming | null;
    /**
     * Names folder, or creates a new one for null; resolves to the folder's
     * ID once done, or to what went wrong.
     */
    onName: ((folder: Folder | null, name: string) => Promise<{ id: number } | { error: string }>) | null;
    /** The selected items by key while selecting, which the table changes; null otherwise. */
    selection: SvelteMap<string, Item> | null;
    /** Asks to delete the selection while selecting, or else the row. */
    onDelete: (row: Row) => void;
    /** Leaves selecting, on Esc with nothing selected. */
    onLeaveSelection: () => void;
    /** Dragging rows to move them, or null when rows can't be dragged. */
    drag?: RowDrag | null;
  } = $props();

  type Shown = Row | { kind: "new" };
  const sorted = $derived(sortRows(folders, tracks, sort, searching));
  // A new folder is named on a row of its own above the rest.
  const rows: Shown[] = $derived(naming && !naming.folder ? [{ kind: "new" }, ...sorted] : sorted);
  const rowKey = (row: Shown) => (row.kind === "new" ? "new" : itemKey(rowItem(row)));
  /** The folder a row shows; undefined for a Track's or the new folder's. */
  const rowFolder = (row: Shown) => (row.kind === "folder" ? row.folder : undefined);

  // --- Sorting -------------------------------------------------------

  const columns: { column: SortColumn; label: string; right?: boolean }[] = [
    { column: "name", label: "Name" },
    { column: "artist", label: "Artist" },
    { column: "album", label: "Album" },
    { column: "added", label: "Added by" },
    { column: "length", label: "Length", right: true },
    { column: "plays", label: "Plays", right: true },
  ];

  // A second click on the sorted column reverses it. A search best first
  // shows no column as sorted; Name then sorts it Z–A, and again best first.
  const sortBy = (column: SortColumn) =>
    onSort({ column, desc: sort.column === column ? !sort.desc : false });

  /** The column the rows are sorted by, if any. */
  const sortedBy = $derived(bestFirst(sort, searching) ? null : sort.column);

  const ariaSort = (column: SortColumn) =>
    sortedBy !== column ? "none" : sort.desc ? "descending" : "ascending";

  // --- Rendering only what is near the screen ------------------------

  /** Lists longer than this render only the rows near the screen. */
  const virtualFrom = 300;
  /** Rows rendered beyond the screen's edges, each way. */
  const overscan = 20;
  let body = $state<HTMLTableSectionElement | null>(null);
  /** One row's height in pixels, measured once rows render. */
  let rowHeight = $state(41);
  let start = $state(0);
  let end = $state(virtualFrom);
  const virtual = $derived(rows.length > virtualFrom);
  const first = $derived(virtual ? Math.min(start, rows.length) : 0);
  const last = $derived(virtual ? Math.min(end, rows.length) : rows.length);

  function measure() {
    if (!body || !virtual) return;
    const row = body.querySelector<HTMLElement>("tr[data-index]");
    if (row) rowHeight = row.getBoundingClientRect().height || rowHeight;
    const top = body.getBoundingClientRect().top;
    const from = Math.max(0, Math.floor(-top / rowHeight) - overscan);
    start = Math.min(from, rows.length);
    end = Math.min(rows.length, from + Math.ceil(innerHeight / rowHeight) + 2 * overscan);
  }

  $effect(() => {
    if (!virtual) return;
    void rows;
    untrack(measure);
    // Any scrolling element may move the table: listen on the document.
    const opts = { capture: true, passive: true };
    addEventListener("scroll", measure, opts);
    addEventListener("resize", measure, opts);
    return () => {
      removeEventListener("scroll", measure, opts);
      removeEventListener("resize", measure, opts);
    };
  });

  // A long list keeps the column widths its first rendered rows get, so
  // the columns don't shift as other rows render; they are taken afresh
  // when the rows, the columns or the window's width change.
  let head = $state<HTMLTableRowElement | null>(null);
  let widths = $state<number[] | null>(null);

  $effect(() => {
    void [rows, searching, selection !== null, primary !== null, hasMenu];
    widths = null;
    if (!virtual) return;
    let stale = false;
    const take = () =>
      tick().then(() => {
        if (!stale && head) widths = [...head.cells].map((c) => c.getBoundingClientRect().width);
      });
    take();
    const retake = () => {
      widths = null;
      take();
    };
    addEventListener("resize", retake);
    return () => {
      stale = true;
      removeEventListener("resize", retake);
    };
  });

  // --- Keyboard ------------------------------------------------------

  /** The row the keyboard is on: the one Tab reaches. */
  let active = $state(0);
  $effect(() => {
    if (active >= rows.length) active = Math.max(0, rows.length - 1);
  });

  // Tab reaches the active row, or the first one rendered while it is
  // scrolled away.
  const tabbable = $derived(active >= first && active < last ? active : first);

  const rowElement = (i: number) => body?.querySelector<HTMLElement>(`tr[data-index="${i}"]`) ?? null;

  /** The element that scrolls the table, or the page's. */
  function scroller(el: Element): Element {
    for (let p = el.parentElement; p; p = p.parentElement) {
      const y = getComputedStyle(p).overflowY;
      if ((y === "auto" || y === "scroll") && p.scrollHeight > p.clientHeight) return p;
    }
    return document.scrollingElement ?? document.documentElement;
  }

  /** Renders row i if it is scrolled away, and returns it. */
  async function showRow(i: number) {
    let el = rowElement(i);
    if (!el && body) {
      // Scroll the row near the middle of the screen so it renders.
      const top = body.getBoundingClientRect().top + i * rowHeight;
      scroller(body).scrollBy({ top: top - innerHeight / 2 });
      measure();
      await tick();
      el = rowElement(i);
    }
    return el;
  }

  async function focusRow(i: number) {
    if (rows.length === 0) return;
    active = Math.max(0, Math.min(rows.length - 1, i));
    (await showRow(active))?.focus();
  }

  /** Opens row i's folder or plays its Track; while selecting, toggles it. */
  function openRow(i: number, row: Shown) {
    if (selection) toggle(i);
    else if (row.kind === "folder") onOpenFolder(row.folder.id);
    else if (row.kind === "track" && primary) onPlay(row.track);
  }

  // The keyboard comes back onto a row once a folder opens.
  $effect(() => {
    const f = focus;
    if (!f || rows.length === 0) return;
    untrack(() => {
      const i = f.from === null ? -1 : folderIndex(f.from);
      focusRow(i >= 0 ? i : 0);
      onFocused?.();
    });
  });

  // --- Selecting -----------------------------------------------------

  /** The first column holds checkboxes while selecting, else ▶. */
  const lead = $derived(selection !== null || primary !== null);
  /** Where a Shift range starts: the row last toggled. */
  let anchor = $state(0);
  const items = $derived(rows.filter((r): r is Row => r.kind !== "new"));
  const isSelected = (row: Shown) => selection?.has(rowKey(row)) ?? false;
  const allSelected = $derived(items.length > 0 && items.every(isSelected));
  const someSelected = $derived(items.some(isSelected));

  function toggle(i: number) {
    const row = rows[i];
    if (!selection || !row || row.kind === "new") return;
    const key = rowKey(row);
    if (selection.has(key)) selection.delete(key);
    else selection.set(key, rowItem(row));
    anchor = i;
  }

  /** Selects every row from the anchor to i. */
  function selectTo(i: number) {
    if (!selection) return;
    const [from, to] = anchor <= i ? [anchor, i] : [i, anchor];
    for (const row of rows.slice(from, to + 1)) {
      if (row.kind !== "new") selection.set(rowKey(row), rowItem(row));
    }
  }

  /** Selects every row shown, or none of them. */
  function selectAll(on: boolean) {
    for (const row of items) {
      if (on) selection?.set(rowKey(row), rowItem(row));
      else selection?.delete(rowKey(row));
    }
  }

  function onRowClick(e: MouseEvent, i: number) {
    if (!selection || (e.target as Element).closest("button, a, input")) return;
    if (e.shiftKey) selectTo(i);
    else if (e.ctrlKey || e.metaKey) toggle(i);
  }

  // Shift+click selects rows, not their text.
  function onRowMouseDown(e: MouseEvent) {
    if (selection && e.shiftKey) e.preventDefault();
  }

  function onCheck(e: MouseEvent, i: number) {
    if (e.shiftKey) selectTo(i);
    else toggle(i);
  }

  // --- Naming folders in place ---------------------------------------

  const folderIndex = (id: number) => rows.findIndex((r) => rowFolder(r)?.id === id);

  // The row being named is brought on screen, where its box takes focus.
  $effect(() => {
    const n = naming;
    if (!n) return;
    untrack(() => {
      const i = n.folder ? folderIndex(n.folder.id) : 0;
      if (i >= 0) {
        active = i;
        showRow(i);
      }
    });
  });

  /** Ends naming and puts the keyboard back on the folder's row. */
  async function endNaming(id: number | null) {
    naming = null;
    await tick();
    const i = id === null ? -1 : folderIndex(id);
    focusRow(i >= 0 ? i : active);
  }

  // A menu that started naming leaves the keyboard in the name's box
  // rather than on the button or row it opened from.
  function onMenuClosed(e: Event) {
    const input = naming && body?.querySelector("input");
    if (!input) return;
    e.preventDefault();
    input.focus();
    input.select();
  }

  async function saveName(n: Naming, name: string) {
    if (!onName) return null;
    const got = await onName(n.folder, name);
    if ("error" in got) return got.error;
    endNaming(got.id);
    return null;
  }

  // Keys for the whole selection or for deleting work anywhere in a row
  // but the name being typed; the rest are the row's own, not those of its
  // checkbox, ▶ and ⋯, nor a held Enter's repeats.
  function onRowKey(e: KeyboardEvent, i: number, row: Shown) {
    if ((e.target as Element).closest("input")) return;
    const mod = e.ctrlKey || e.metaKey;
    if (selection && mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "a") {
      e.preventDefault();
      selectAll(true);
      return;
    }
    if (selection && e.key === "Escape" && !mod && !e.altKey && !e.shiftKey) {
      e.preventDefault();
      if (selection.size > 0) selection.clear();
      else onLeaveSelection();
      return;
    }
    if (e.key === "Delete" && row.kind !== "new" && !mod && !e.altKey && !e.shiftKey) {
      e.preventDefault();
      onDelete(row);
      return;
    }
    if (e.target !== e.currentTarget || e.altKey || mod) return;
    const moves: Record<string, number> = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: rows.length - 1 };
    if (e.key in moves) {
      e.preventDefault();
      const to = Math.max(0, Math.min(rows.length - 1, moves[e.key]));
      if (selection && e.shiftKey && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
        // A range starts at the row the keyboard leaves, unless one is under way.
        if (!isSelected(row)) anchor = i;
        selectTo(to);
      }
      focusRow(to);
    } else if (e.key === " " && selection && !e.shiftKey) {
      e.preventDefault();
      toggle(i);
    } else if (e.key === "Enter" && !e.repeat) {
      e.preventDefault();
      openRow(i, row);
    } else if (e.key === "F2" && row.kind === "folder" && onName && !e.shiftKey) {
      e.preventDefault();
      naming = { folder: row.folder, initial: row.folder.name };
    }
  }

  function onRowDoubleClick(e: MouseEvent, i: number, row: Shown) {
    if ((e.target as Element).closest("button, a, input")) return;
    openRow(i, row);
  }

  // --- Dragging to move ---------------------------------------------

  // Any row but one being named drags; folder rows take drops.
  const draggable = (row: Row) => {
    const f = rowFolder(row);
    return drag !== null && !(f && naming?.folder?.id === f.id);
  };

  function onRowDragStart(e: DragEvent, row: Row) {
    if (!drag || !draggable(row)) return;
    drag.start(e, rowItem(row), row.kind === "folder" ? row.folder.name : row.track.title, selection);
  }

  const dropTarget = (row: Row) => {
    const f = rowFolder(row);
    return drag && f ? drag.target(f.id, rowKey(row)) : {};
  };

  // Cover art that failed to load shows the placeholder instead.
  const brokenCovers = new SvelteSet<number>();

  // ▶ and ⋯ show on hover and focus, and always on touch screens.
  const reveal =
    "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100 group-data-[state=open]:opacity-100 pointer-coarse:opacity-100";
  const rowClass =
    `group h-10 border-t outline-none hover:bg-muted/50 focus-visible:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset data-[state=open]:bg-muted data-drop:ring-inset ${dropClass}`;
  const hasMenu = $derived(trackMenu !== null || folderMenu !== null);
</script>

{#snippet more(label: string, items: Snippet)}
  <DropdownMenu.Root>
    <DropdownMenu.Trigger>
      {#snippet child({ props })}
        <Button {...props} size="icon-xs" variant="ghost" class={reveal} aria-label={label}>
          <EllipsisIcon />
        </Button>
      {/snippet}
    </DropdownMenu.Trigger>
    <DropdownMenu.Content align="end" class="min-w-44" onCloseAutoFocus={onMenuClosed}>
      {@render items()}
    </DropdownMenu.Content>
  </DropdownMenu.Root>
{/snippet}

{#snippet check(checked: boolean | "mixed", label: string, onclick: (e: MouseEvent) => void)}
  <button
    type="button"
    role="checkbox"
    aria-checked={checked}
    aria-label={label}
    class="grid size-4 place-items-center rounded-[4px] border border-input outline-none focus-visible:ring-2 focus-visible:ring-ring aria-checked:border-primary aria-checked:bg-primary aria-checked:text-primary-foreground aria-[checked=mixed]:border-primary aria-[checked=mixed]:bg-primary aria-[checked=mixed]:text-primary-foreground"
    {onclick}
  >
    {#if checked === "mixed"}
      <MinusIcon class="size-3" />
    {:else if checked}
      <CheckIcon class="size-3" />
    {/if}
  </button>
{/snippet}

{#snippet folderLink(id: number | null)}
  <td class="py-1 pr-4">
    <a
      href={folderHref(id)}
      class="text-left text-muted-foreground underline-offset-4 hover:underline"
      onclick={(e) => follow(e, () => onOpenFolder(id))}
    >
      {folderName(id)}
    </a>
  </td>
{/snippet}

{#snippet nameInput(n: Naming)}
  <FolderNameInput
    initial={n.initial}
    label={n.folder ? `New name for folder ${n.folder.name}` : "Name of the new folder"}
    onSave={(name) => saveName(n, name)}
    onCancel={() => endNaming(n.folder?.id ?? null)}
  />
{/snippet}

{#snippet newFolderCells(n: Naming)}
  {#if lead}
    <td class="py-1 pr-2"></td>
  {/if}
  <td class="py-1 pr-2">
    <div class="grid size-8 place-items-center rounded bg-muted text-muted-foreground">
      <FolderIcon class="size-4" />
    </div>
  </td>
  <td class="py-1 pr-4 font-medium">{@render nameInput(n)}</td>
  <td colspan={(searching ? 6 : 5) + (hasMenu ? 1 : 0)}></td>
{/snippet}

{#snippet folderCells(f: FolderItem, i: number, selected: boolean)}
  {#if selection}
    <td class="py-1 pr-2">{@render check(selected, `Select folder ${f.name}`, (e) => onCheck(e, i))}</td>
  {:else if lead}
    <td class="py-1 pr-2"></td>
  {/if}
  <td class="py-1 pr-2">
    <div class="grid size-8 place-items-center rounded bg-muted text-muted-foreground">
      <FolderIcon class="size-4" />
    </div>
  </td>
  <td class="py-1 pr-4 font-medium">
    {#if naming?.folder?.id === f.id}
      {@render nameInput(naming)}
    {:else if selection}
      <!-- While selecting, double-click toggles: the name opens the folder. -->
      <a
        href={folderHref(f.id)}
        class="underline-offset-4 hover:underline"
        onclick={(e) => follow(e, () => onOpenFolder(f.id))}
      >
        <Highlighted text={f.name} matches={f.matches?.name} />
      </a>
    {:else}
      <Highlighted text={f.name} matches={f.matches?.name} />
    {/if}
  </td>
  <td class="py-1 pr-4"></td>
  <td class="py-1 pr-4"></td>
  {#if searching}
    {@render folderLink(f.parentId)}
  {/if}
  <td class="py-1 pr-4 text-muted-foreground">{f.createdBy?.username ?? ""}</td>
  <td class="py-1 pr-4 text-right tabular-nums">{f.durationMs === undefined ? "" : formatTime(f.durationMs)}</td>
  <td class="py-1"></td>
  {#if hasMenu}
    <td class="py-1 pl-2">
      {#if folderMenu}
        {#snippet items()}{@render folderMenu(f, DropdownMenu.Item, DropdownMenu.Separator)}{/snippet}
        {@render more(`More for folder ${f.name}`, items)}
      {/if}
    </td>
  {/if}
{/snippet}

{#snippet trackCells(t: TrackItem, i: number, selected: boolean)}
  {#if selection}
    <td class="py-1 pr-2">{@render check(selected, `Select ${t.title}`, (e) => onCheck(e, i))}</td>
  {:else if primary}
    <td class="py-1 pr-2">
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
              onclick={() => onPlay(t)}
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
        draggable="false"
        onerror={() => brokenCovers.add(t.id)}
      />
    {:else}
      <div class="grid size-8 place-items-center rounded bg-muted text-muted-foreground">
        <MusicIcon class="size-4" />
      </div>
    {/if}
  </td>
  <td class="py-1 pr-4"><Highlighted text={t.title} matches={t.matches?.title} /></td>
  <td class="py-1 pr-4"><Highlighted text={t.artist} matches={t.matches?.artist} /></td>
  <td class="py-1 pr-4"><Highlighted text={t.album} matches={t.matches?.album} /></td>
  {#if searching}
    {@render folderLink(t.folderId)}
  {/if}
  <td class="py-1 pr-4 text-muted-foreground">{t.addedBy?.username ?? ""}</td>
  <td class="py-1 pr-4 text-right tabular-nums">{t.durationMs ? formatTime(t.durationMs) : ""}</td>
  <td class="py-1 text-right tabular-nums">{t.playCount}</td>
  {#if hasMenu}
    <td class="py-1 pl-2">
      {#if trackMenu}
        {#snippet items()}{@render trackMenu(t, DropdownMenu.Item, DropdownMenu.Separator)}{/snippet}
        {@render more(`More for ${t.title}`, items)}
      {/if}
    </td>
  {/if}
{/snippet}

<div class="relative overflow-x-auto" data-library-table>
  <!-- Room at both ends of each row, so its first and last controls clear the edges. -->
  <table class={["w-full text-sm [&_tr>:first-child]:pl-2 [&_tr>:last-child]:pr-2", widths && "table-fixed"]}>
    {#if widths}
      <colgroup>
        {#each widths as w, k (k)}
          <col style:width="{w}px" />
        {/each}
      </colgroup>
    {/if}
    <thead class="text-left text-muted-foreground">
      <tr bind:this={head}>
        {#if selection}
          <!-- The ▶ / checkbox column keeps 8 px clear of the cover art. -->
          <th class="w-10 py-1 pr-2">
            {@render check(allSelected || (someSelected && "mixed"), "Select everything shown", () => selectAll(!allSelected))}
          </th>
        {:else if primary}
          <th class="w-10 py-1 pr-2"><span class="sr-only">{primary.label}</span></th>
        {/if}
        <th class="w-10 py-1"><span class="sr-only">Cover</span></th>
        {#each columns as c (c.column)}
          {#if c.column === "added" && searching}
            <th class="py-1 pr-4 font-normal">Folder</th>
          {/if}
          <th class={["py-1 font-normal", c.column !== "plays" && "pr-4", c.right && "text-right"]} aria-sort={ariaSort(c.column)}>
            <button
              type="button"
              class={["inline-flex items-center gap-1 rounded-sm hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring outline-none", sortedBy === c.column && "text-foreground"]}
              onclick={() => sortBy(c.column)}
            >
              {c.label}
              {#if sortedBy === c.column}
                {#if sort.desc}
                  <ArrowDownIcon class="size-3" aria-hidden="true" />
                {:else}
                  <ArrowUpIcon class="size-3" aria-hidden="true" />
                {/if}
              {/if}
            </button>
          </th>
        {/each}
        {#if hasMenu}
          <th class="w-8 py-1"><span class="sr-only">More</span></th>
        {/if}
      </tr>
    </thead>
    <tbody bind:this={body}>
      {#if first > 0}
        <tr aria-hidden="true" style:height="{first * rowHeight}px"></tr>
      {/if}
      {#each rows.slice(first, last) as row, n (rowKey(row))}
        {@const i = first + n}
        {#if row.kind === "new"}
          <tr class={rowClass} data-index={i}>
            {#if naming}{@render newFolderCells(naming)}{/if}
          </tr>
        {:else}
          {@const selected = isSelected(row)}
          <ContextMenu.Root>
            <ContextMenu.Trigger
              {...dropTarget(row)}
              class={[rowClass, selected && "bg-muted/70", rowFolder(row)?.id === dropFolder && "bg-primary/10 ring-2 ring-primary ring-inset"]}
              data-index={i}
              data-folder-id={rowFolder(row)?.id}
              tabindex={i === tabbable ? 0 : -1}
              onfocus={() => (active = i)}
              onclick={(e: MouseEvent) => onRowClick(e, i)}
              onmousedown={onRowMouseDown}
              ondblclick={(e: MouseEvent) => onRowDoubleClick(e, i, row)}
              onkeydown={(e: KeyboardEvent) => onRowKey(e, i, row)}
              draggable={draggable(row) ? "true" : undefined}
              ondragstart={(e: DragEvent) => onRowDragStart(e, row)}
              ondragend={() => drag?.end()}
            >
              {#snippet child({ props })}
                <tr {...props}>
                  {#if row.kind === "folder"}
                    {@render folderCells(row.folder, i, selected)}
                  {:else}
                    {@render trackCells(row.track, i, selected)}
                  {/if}
                </tr>
              {/snippet}
            </ContextMenu.Trigger>
            <ContextMenu.Content onCloseAutoFocus={onMenuClosed}>
              {#if row.kind === "folder"}
                <ContextMenu.Item onSelect={() => onOpenFolder(row.folder.id)}>Open</ContextMenu.Item>
                {#if folderMenu}
                  <ContextMenu.Separator />
                  {@render folderMenu(row.folder, ContextMenu.Item, ContextMenu.Separator)}
                {/if}
              {:else}
                {#if trackMenu}
                  {@render trackMenu(row.track, ContextMenu.Item, ContextMenu.Separator)}
                  <ContextMenu.Separator />
                {/if}
                <ContextMenu.Item onSelect={() => onCopyTitle(row.track)}>Copy title</ContextMenu.Item>
              {/if}
            </ContextMenu.Content>
          </ContextMenu.Root>
        {/if}
      {/each}
      {#if last < rows.length}
        <tr aria-hidden="true" style:height="{(rows.length - last) * rowHeight}px"></tr>
      {/if}
    </tbody>
  </table>
</div>
