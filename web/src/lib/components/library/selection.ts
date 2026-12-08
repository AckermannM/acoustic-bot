// Selecting folders and Tracks in the Library table. The selection
// outlives the rows on screen (it survives opening folders and searching),
// so each item remembers the folder it is in, to tell when it is gone.
import type { Folder, LibraryItems, MovedItems, Track } from "$lib/api";
import type { Row } from "./sort";

/** A selected folder, with its parent, or Track, with its folder; null is the top. */
export type Item = { kind: "folder"; id: number; parent: number | null } | { kind: "track"; id: number; folder: number | null };

/** The key of an item, the same as its row's in the table. */
export const itemKey = (it: Item) => (it.kind === "folder" ? `f${it.id}` : `t${it.id}`);

/** The item a row shows. */
export const rowItem = (row: Row): Item =>
  row.kind === "folder"
    ? { kind: "folder", id: row.folder.id, parent: row.folder.parentId }
    : { kind: "track", id: row.track.id, folder: row.track.folderId };

/** The folder and Track IDs of items, as the Host's bulk endpoints take them. */
export function split(items: Iterable<Item>): LibraryItems {
  const out: LibraryItems = { folderIds: [], trackIds: [] };
  for (const it of items) (it.kind === "folder" ? out.folderIds : out.trackIds).push(it.id);
  return out;
}

/** What is known to exist after the Library was loaded afresh. */
export type Known = {
  /** Every folder in the Library. */
  folders: Folder[];
  /** A folder whose Tracks were all loaded, and those Tracks. */
  listed?: { folder: number | null; tracks: Track[] };
  /** Tracks loaded in any other way, such as a search's. */
  seen: Track[];
};

/**
 * The items that still exist, as far as known says: a folder that is gone
 * goes, and so does a Track whose folder is gone or whose folder was
 * listed without it. A Track seen elsewhere is remembered there.
 */
export function prune(items: Item[], known: Known): Item[] {
  const folders = new Set(known.folders.map((f) => f.id));
  const exists = (id: number | null) => id === null || folders.has(id);
  const where = new Map<number, number | null>();
  for (const t of known.listed?.tracks ?? []) where.set(t.id, t.folderId);
  for (const t of known.seen) where.set(t.id, t.folderId);
  const out: Item[] = [];
  for (const it of items) {
    if (it.kind === "folder") {
      if (folders.has(it.id)) out.push(it);
      continue;
    }
    const seen = where.get(it.id);
    if (seen !== undefined) out.push({ ...it, folder: seen });
    else if (exists(it.folder) && (known.listed === undefined || known.listed.folder !== it.folder)) out.push(it);
  }
  return out;
}

/** A bulk move: what goes where. */
export type Move = LibraryItems & { target: number | null };

/** The moves that put every moved item back in its own former folder. */
export function undoMoves(moved: MovedItems): Move[] {
  const groups = new Map<number | null, Required<Move>>();
  const group = (target: number | null) => {
    let g = groups.get(target);
    if (!g) groups.set(target, (g = { target, folderIds: [], trackIds: [], stationIds: [] }));
    return g;
  };
  for (const m of moved.folders) group(m.from).folderIds.push(m.id);
  for (const m of moved.tracks) group(m.from).trackIds.push(m.id);
  for (const m of moved.stations) group(m.from).stationIds.push(m.id);
  return [...groups.values()];
}
