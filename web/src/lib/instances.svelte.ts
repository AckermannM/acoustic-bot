// The Host's Instances as the web UI knows them, kept current through the
// Host's live events without polling, and the Instance the User picked in
// the sidebar: the one the page and the player bar show. The URL names the
// pick; the last pick is remembered only as the default for URLs without
// one.
import { listInstances, watchEvents, type Instance, type InstanceState } from "$lib/api";
import { libraryChanged } from "$lib/library-events";
import { linkJobChanged } from "$lib/link-jobs";
import { soundsChanged } from "$lib/sound-events";

/** The colour of the dot that shows an Instance's state. */
export const stateDot: Record<InstanceState, string> = {
  disconnected: "bg-muted-foreground",
  connecting: "bg-yellow-500",
  connected: "bg-green-500",
  reconnecting: "bg-yellow-500",
};

const selectedKey = "acoustic-bot.instance";

function loadSelected(): number | null {
  try {
    const v = Number(localStorage.getItem(selectedKey));
    return Number.isInteger(v) && v > 0 ? v : null;
  } catch {
    return null;
  }
}

export class Instances {
  /** Every Instance the User sees, by ID; null until loaded. */
  list = $state<Instance[] | null>(null);
  /** Whether live events arrive; without them the list may be out of date. */
  live = $state(true);
  error = $state<string | null>(null);
  /** Whether the form for a new Instance is open. */
  creating = $state(false);
  #remembered = $state<number | null>(loadSelected());
  #named: () => number | null;
  #onSelect: (id: number) => void;

  /**
   * named gives the Instance the URL names, if any; onSelect puts a new
   * pick in the URL.
   */
  constructor(named: () => number | null, onSelect: (id: number) => void) {
    this.#named = named;
    this.#onSelect = onSelect;
  }

  /**
   * The Instance the URL names, else the one picked last, else the first:
   * one that is gone counts as not named.
   */
  selected = $derived.by(() => {
    const find = (id: number | null) => this.list?.find((i) => i.id === id);
    return find(this.#named()) ?? find(this.#remembered) ?? this.list?.[0] ?? null;
  });

  /** The Permissions the User holds on at least one Instance, some more than once. */
  permissions = $derived((this.list ?? []).flatMap((i) => i.permissions));

  select(id: number) {
    this.#remembered = id;
    try {
      localStorage.setItem(selectedKey, String(id));
    } catch {
      // not kept: the first Instance is picked next time
    }
    this.#onSelect(id);
  }

  /** Puts i in the list, in place of the Instance it was. */
  replace(i: Instance) {
    const all = this.list ?? [];
    this.list = all.some((x) => x.id === i.id)
      ? all.map((x) => (x.id === i.id ? i : x))
      : [...all, i].sort((a, b) => a.id - b.id);
  }

  remove(id: number) {
    this.list = (this.list ?? []).filter((x) => x.id !== id);
  }

  /** Loads the Instances and follows the live events; returns a function that stops. */
  watch() {
    listInstances().then(
      (l) => (this.list = l),
      (e) => (this.error = e instanceof Error ? e.message : String(e)),
    );
    // Every connection but the first may follow Library and Sound changes
    // missed while it was down.
    let connected = false;
    const stop = watchEvents(
      (e) => {
        switch (e.type) {
          case "instances":
            this.list = e.instances;
            if (connected) {
              libraryChanged("all");
              soundsChanged();
            }
            connected = true;
            break;
          case "instance":
            this.replace(e.instance);
            break;
          case "instanceRemoved":
            this.remove(e.id);
            break;
          case "library":
            libraryChanged(e.folders);
            break;
          case "sounds":
            soundsChanged();
            break;
          case "linkJob":
            linkJobChanged(e.job);
            break;
          // Events a newer Host sends are left alone.
        }
      },
      (l) => (this.live = l),
    );
    return () => {
      stop();
      this.list = null;
      this.creating = false;
    };
  }
}
