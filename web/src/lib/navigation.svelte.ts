// The web UI's route, kept in the browser's URL and history through the
// History API: router.ts decides what a URL means and whether a change adds
// a history entry; this follows that and restores the route on Back and
// Forward.
import { defaultSort, format, parse, step, type Change, type Route, type View } from "$lib/router";
import type { Page } from "$lib/pages";

const here = () => location.pathname + location.search;

/** The view a page opens on: the Library at its top, unsearched, A–Z; no Playlist open. */
export function pageView(p: Page): View {
  if (p === "library") return { page: "library", folder: null, query: "", sort: defaultSort };
  if (p === "playlists") return { page: "playlists", playlist: null };
  if (p === "pair") return { page: "pair", code: "" };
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
  /** Whether a search is being typed in the current history entry. */
  #typing = false;

  /** Follows Back and Forward; returns a function that stops. */
  listen() {
    const restore = () => {
      this.route = parse(here());
      this.#typing = false;
    };
    addEventListener("popstate", restore);
    return () => removeEventListener("popstate", restore);
  }

  /**
   * Moves to next, for the reason change. The route is left as it is when
   * next is already shown, so nothing that follows it runs again.
   */
  go(next: Route, change: Change) {
    const { history: mode, entry } = step({ route: this.route, typing: this.#typing }, next, change);
    this.#typing = entry.typing;
    if (mode === "none") return;
    if (mode === "push") history.pushState(null, "", format(next));
    else history.replaceState(null, "", format(next));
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
