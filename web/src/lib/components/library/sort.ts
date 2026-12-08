// The Library table's rows in order: folders above Tracks whatever the
// sort, each sorted by the column picked, names in natural order ("Track 2"
// before "Track 10"), ignoring case.
import type { Folder, Track } from "$lib/api";
import type { Sort, SortColumn } from "$lib/router";

/**
 * A folder row: a subfolder of the open folder, with its length, or a
 * search hit, with the letters of its name the Host matched.
 */
export type FolderItem = Folder & { durationMs?: number; matches?: { name: number[] } };
/** A Track row, with the letters the Host matched when it is a search hit. */
export type TrackItem = Track & { matches?: { title: number[]; artist: number[]; album: number[] } };

export type Row = { kind: "folder"; folder: FolderItem } | { kind: "track"; track: TrackItem };

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

/** Orders names the way people expect: ignoring case, numbers by value. */
export const naturalCompare = (a: string, b: string) => collator.compare(a, b);

type Compare<T> = (a: T, b: T) => number;

const byName: Compare<FolderItem> = (a, b) => naturalCompare(a.name, b.name);
const byTitle: Compare<Track> = (a, b) => naturalCompare(a.title, b.title);
const byNumber = <T>(f: (x: T) => number): Compare<T> => (a, b) => f(a) - f(b);
const byText = <T>(f: (x: T) => string): Compare<T> => (a, b) => naturalCompare(f(a), f(b));

// How each column orders folders and Tracks; a folder has no artist, album
// or plays, so those leave folders A–Z.
const folderOrder: Record<SortColumn, Compare<FolderItem> | null> = {
  name: byName,
  artist: null,
  album: null,
  added: byText((f) => f.createdBy?.username ?? ""),
  length: byNumber((f) => f.durationMs ?? 0),
  plays: null,
};
const trackOrder: Record<SortColumn, Compare<Track>> = {
  name: byTitle,
  artist: byText((t) => t.artist),
  album: byText((t) => t.album),
  added: byText((t) => t.addedBy?.username ?? ""),
  length: byNumber((t) => t.durationMs),
  plays: byNumber((t) => t.playCount),
};

/** Sorts by compare, reversed for desc, ties A–Z by tie. */
function sorted<T>(items: T[], compare: Compare<T> | null, desc: boolean, tie: Compare<T>) {
  const sign = desc ? -1 : 1;
  return [...items].sort((a, b) => (compare ? sign * compare(a, b) : 0) || tie(a, b));
}

/**
 * Whether a search's results stay in the Host's order, best first: under
 * the sort without one, A–Z by name, which no column then shows.
 */
export const bestFirst = (sort: Sort, ranked: boolean) => ranked && sort.column === "name" && !sort.desc;

/**
 * The rows of a folder: its folders, then its Tracks, each sorted by sort.
 * ranked keeps both in the order given (a search's best first) while the
 * sort is A–Z by name.
 */
export function sortRows(folders: FolderItem[], tracks: TrackItem[], sort: Sort, ranked = false): Row[] {
  const keep = bestFirst(sort, ranked);
  return [
    ...(keep ? folders : sorted(folders, folderOrder[sort.column], sort.desc, byName)).map((folder) => ({
      kind: "folder" as const,
      folder,
    })),
    ...(keep ? tracks : sorted(tracks, trackOrder[sort.column], sort.desc, byTitle)).map((track) => ({
      kind: "track" as const,
      track,
    })),
  ];
}
