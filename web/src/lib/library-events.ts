// Changes to the Library as the Host's live events tell of them. The one
// WebSocket belongs to Instances (instances.svelte.ts), which passes the
// Library's events on here for whoever shows the Library.

/**
 * The folders whose contents changed, null for the top of the Library; or
 * "all" when changes may have been missed, as while the live events were
 * down.
 */
export type LibraryChange = (number | null)[] | "all";

/** a and b heard together. */
export function combine(a: LibraryChange, b: LibraryChange): LibraryChange {
  return a === "all" || b === "all" ? "all" : [...a, ...b];
}

/**
 * Whether c changed what a view of the folder open shows: its contents,
 * or the path of the folders it is in, given top down as ancestors.
 */
export function touches(c: LibraryChange, open: number | null, ancestors: number[]) {
  return c === "all" || c.includes(open) || ancestors.some((id) => c.includes(id));
}

const listeners =new Set<(c: LibraryChange) => void>();

/** Calls f on every change to the Library; returns a function that stops. */
export function onLibraryChange(f: (c: LibraryChange) => void) {
  listeners.add(f);
  return () => {
    listeners.delete(f);
  };
}

/** Tells every listener of a change to the Library. */
export function libraryChanged(c: LibraryChange) {
  for (const f of listeners) f(c);
}
