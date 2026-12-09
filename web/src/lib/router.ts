// The web UI's URLs: which view a URL shows, the URL of a view, and whether
// moving to a view adds a history entry or replaces the current one. Pure,
// so it is tested on its own; navigation.svelte.ts ties it to the History
// API.
//
// Paths: / (the remembered Instance) and /instances/{id}; /library and
// /library/folders/{id}, with ?q= for a search and ?sort=<column> plus
// desc for a sort other than A–Z by name; /playlists and
// /playlists/{id} for an open Playlist; /queue; /sounds; /users, /roles, /activity,
// /settings, /egresses, /import (the last SinusBot import's report),
// /account, /voice, /apps (My apps), /pair?code= (approving an app's pairing)
// and /about. ?instance= names the picked Instance
// anywhere but on the Instance page, whose path names it. Dialogs, the
// selection and selection mode are never in the URL.

/** The columns the Library can be sorted by: name is a Track's title. */
export const sortColumns = ["name", "artist", "album", "added", "length", "plays"] as const;
export type SortColumn = (typeof sortColumns)[number];
/** How the Library is sorted; folders stay above Tracks whatever it is. */
export type Sort = { column: SortColumn; desc: boolean };
/** The sort without one in the URL: A–Z by name. */
export const defaultSort: Sort = { column: "name", desc: false };

export type View =
  | { page: "instance" }
  /** folder null is the top of the Library; query "" means no search. */
  | { page: "library"; folder: number | null; query: string; sort: Sort }
  /** playlist is the open Playlist, if any. */
  | { page: "playlists"; playlist: number | null }
  /** code is the user code an app links to; "" for none. */
  | { page: "pair"; code: string }
  | {
      page:
        | "queue"
        | "sounds"
        | "users"
        | "roles"
        | "activity"
        | "settings"
        | "egresses"
        | "import"
        | "account"
        | "voice"
        | "apps"
        | "about";
    }
  /** A path the web UI doesn't know, kept as it was. */
  | { page: "notFound"; path: string };

export type Route = {
  view: View;
  /** The Instance the URL picks; null leaves it to the remembered one. */
  instance: number | null;
};

/**
 * Why the route changes: "visit" goes somewhere (a page, a folder, a
 * committed search), "type" is a keystroke of a search, "pick" picks an
 * Instance, "sort" sorts the Library, "redirect" leaves a dead link (a deleted folder, a missing
 * Instance) for the nearest place that exists.
 */
export type Change = "visit" | "type" | "pick" | "redirect" | "sort";

const simplePages = [
  "queue",
  "sounds",
  "users",
  "roles",
  "activity",
  "settings",
  "egresses",
  "import",
  "account",
  "voice",
  "apps",
  "about",
] as const;

/** A positive decimal ID as written in a URL, without leading zeros; else null. */
function id(s: string | null): number | null {
  if (s === null || !/^[1-9][0-9]*$/.test(s)) return null;
  const n = Number(s);
  return Number.isSafeInteger(n) ? n : null;
}

/** The route of a URL's path and query, such as "/library/folders/3?q=zep". */
export function parse(url: string): Route {
  const u = new URL(url, "http://x");
  const params = u.searchParams;
  const instance = id(params.get("instance"));
  const path = u.pathname;
  // "/library/folders/3/" → ["library", "folders", "3"]; "/" → [].
  const trimmed = path.replace(/\/$/, "");
  const parts = trimmed === "" ? [] : trimmed.slice(1).split("/");
  const route = (view: View): Route => ({ view, instance });
  const notFound = route({ page: "notFound", path });

  const [first, second = "", third = "", ...rest] = parts;
  if (parts.length === 0) return route({ page: "instance" });
  if (first === "instances") {
    if (parts.length !== 2) return notFound;
    const i = id(second);
    return i === null ? notFound : { view: { page: "instance" }, instance: i };
  }
  if (first === "library") {
    const query = params.get("q") ?? "";
    const column = sortColumns.find((c) => c === (params.get("sort") ?? "name"));
    const sort = column ? { column, desc: params.has("desc") } : defaultSort;
    if (parts.length === 1) return route({ page: "library", folder: null, query, sort });
    const folder = id(third);
    if (second !== "folders" || folder === null || rest.length > 0) return notFound;
    return route({ page: "library", folder, query, sort });
  }
  if (first === "playlists") {
    if (parts.length === 1) return route({ page: "playlists", playlist: null });
    const playlist = id(second);
    return parts.length !== 2 || playlist === null ? notFound : route({ page: "playlists", playlist });
  }
  if (first === "pair") {
    return parts.length === 1 ? route({ page: "pair", code: params.get("code") ?? "" }) : notFound;
  }
  const page = simplePages.find((p) => p === first);
  if (page && parts.length === 1) return route({ page });
  return notFound;
}

/** The URL of a route: its path and query. */
export function format(r: Route): string {
  const params = new URLSearchParams();
  let path: string;
  const v = r.view;
  switch (v.page) {
    case "instance":
      return r.instance === null ? "/" : `/instances/${r.instance}`;
    case "library":
      path = v.folder === null ? "/library" : `/library/folders/${v.folder}`;
      if (v.query !== "") params.set("q", v.query);
      if (v.sort.column !== defaultSort.column || v.sort.desc) params.set("sort", v.sort.column);
      if (v.sort.desc) params.set("desc", "");
      break;
    case "playlists":
      path = v.playlist === null ? "/playlists" : `/playlists/${v.playlist}`;
      break;
    case "pair":
      path = "/pair";
      if (v.code !== "") params.set("code", v.code);
      break;
    case "notFound":
      path = v.path;
      break;
    default:
      path = `/${v.page}`;
  }
  if (r.instance !== null) params.set("instance", String(r.instance));
  // desc is a flag: "desc", not "desc=".
  const q = params.toString().replace(/(^|&)desc=(?=&|$)/, "$1desc");
  return q ? `${path}?${q}` : path;
}

/**
 * The current history entry: the route its URL shows, and whether a search
 * is being typed in it (begun, not yet committed).
 */
export type Entry = { route: Route; typing: boolean };

/**
 * What moving from the current entry to next does to history: "push" adds
 * an entry, "replace" changes the current one's URL, and "none" leaves it
 * be, as next is already shown. Visiting somewhere else adds an entry, so
 * Back means the previous place. A search gets an entry of its own on its
 * first keystroke, which later keystrokes replace, so Back before the
 * search is committed still returns to the place searched from; committing
 * it ends the typing, and the next keystroke starts another entry.
 */
export function step(at: Entry, next: Route, change: Change): { history: "push" | "replace" | "none"; entry: Entry } {
  if (format(at.route) === format(next)) {
    return { history: "none", entry: change === "visit" ? { route: at.route, typing: false } : at };
  }
  const typing = change === "type" ? true : change === "visit" ? false : at.typing;
  const push = change === "visit" || (change === "type" && !at.typing);
  return { history: push ? "push" : "replace", entry: { route: next, typing } };
}
