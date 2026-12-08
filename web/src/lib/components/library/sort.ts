// The Library table's rows in order: folders above Tracks whatever the
// sort, each sorted by the column picked, names in natural order ("Track 2"
// before "Track 10"), ignoring case.
import type { Subfolder, Track } from "$lib/api";
import type { Sort, SortColumn } from "$lib/router";

export type Row = { kind: "folder"; folder: Subfolder } | { kind: "track"; track: Track };

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

/** Orders names the way people expect: ignoring case, numbers by value. */
export const naturalCompare = (a: string, b: string) => collator.compare(a, b);

type Compare<T> = (a: T, b: T) => number;

const byName: Compare<Subfolder> = (a, b) => naturalCompare(a.name, b.name);
const byTitle: Compare<Track> = (a, b) => naturalCompare(a.title, b.title);
const byNumber = <T>(f: (x: T) => number): Compare<T> => (a, b) => f(a) - f(b);
const byText = <T>(f: (x: T) => string): Compare<T> => (a, b) => naturalCompare(f(a), f(b));

// How each column orders folders and Tracks; a folder has no artist, album
// or plays, so those leave folders A–Z.
const folderOrder: Record<SortColumn, Compare<Subfolder> | null> = {
  name: byName,
  artist: null,
  album: null,
  added: byText((f) => f.createdBy?.username ?? ""),
  length: byNumber((f) => f.durationMs),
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
 * The rows of a folder: its folders, then its Tracks, each sorted by sort.
 * ranked keeps the Tracks in the order given (a search's best first) while
 * the sort is A–Z by name.
 */
export function sortRows(folders: Subfolder[], tracks: Track[], sort: Sort, ranked = false): Row[] {
  const keep = ranked && sort.column === "name" && !sort.desc;
  return [
    ...sorted(folders, folderOrder[sort.column], sort.desc, byName).map((folder) => ({ kind: "folder" as const, folder })),
    ...(keep ? tracks : sorted(tracks, trackOrder[sort.column], sort.desc, byTitle)).map((track) => ({
      kind: "track" as const,
      track,
    })),
  ];
}
