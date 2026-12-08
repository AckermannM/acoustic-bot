// The web UI's route, kept in the browser's URL and history through the
// History API: router.ts decides what a URL means and whether a change adds
// a history entry; this follows that and restores the route on Back and
// Forward.
import { defaultSort, format, historyMode, parse, type Change, type Route, type View } from "$lib/router";
import type { Page } from "$lib/pages";

const here = () => location.pathname + location.search;

/** The view a page opens on: the Library at its top, unsearched, A–Z; no Playlist open. */
export function pageView(p: Page): View {
  if (p === "library") return { page: "library", folder: null, query: "", sort: defaultSort };
  if (p === "playlists") return { page: "playlists", playlist: null };
  return { page: p };
}

/**
 * Runs go for a plain left click on a link, in place of following it; a
 * click with a modifier key opens the link as the browser would.
 */
export function follow(e: MouseEvent, go: () => void) {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  go();
}

export class Navigation {
  /** What the web UI shows. */
  route = $state<Route>(parse(here()));
  /**
   * The route of the current history entry as it was visited: keystrokes
   * of a search change the URL but not the place the entry stands for.
   */
  #entry: Route = parse(here());

  /** Follows Back and Forward; returns a function that stops. */
  listen() {
    const restore = () => {
      this.route = parse(here());
      this.#entry = this.route;
    };
    addEventListener("popstate", restore);
    return () => removeEventListener("popstate", restore);
  }

  /** Moves to next, for the reason change. */
  go(next: Route, change: Change) {
    const url = format(next);
    if (historyMode(this.#entry, next, change) === "push") {
      // The entry being left goes back to its own URL, without the search
      // typed since, so Back returns to the place it stands for.
      const own = format(this.#entry);
      if (own !== here()) history.replaceState(null, "", own);
      history.pushState(null, "", url);
    } else if (url !== here()) {
      history.replaceState(null, "", url);
    }
    const entry = this.#entry;
    if (change === "pick") this.#entry = { ...entry, instance: next.instance };
    else if (change === "sort") {
      // The entry keeps its own search but takes the new sort.
      if (entry.view.page === "library" && next.view.page === "library")
        this.#entry = { ...entry, view: { ...entry.view, sort: next.view.sort } };
    } else if (change !== "type") this.#entry = next;
    this.route = next;
  }

  /** Goes to view, keeping the picked Instance. */
  visit(view: View) {
    this.go({ view, instance: this.route.instance }, "visit");
  }

  /** The URL of view with the picked Instance, for a link's href. */
  href(view: View) {
    return format({ view, instance: this.route.instance });
  }
}
