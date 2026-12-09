// What every key action shares: tracking its keys and their settings,
// pressing, showing a refusal on the key and in its property inspector,
// keeping open inspectors up to date, and the pairing requests every
// inspector can make. An action supplies only a KeyAction: its settings,
// title, what a press does and what its inspector lists.
//
// OpenDeck's quirks are handled here once: willAppear may come twice (keys
// are tracked by id, so it only sets the title again), settingsChanged also
// fires for reads (it only stores settings and sets the title), and a
// refusal is shown in the title and the inspector as well as through the
// alert, which may do nothing.
//
// A key that shows live state (what plays, whether it is paused) gives
// title() and state() that read it, and watch() to keep it coming; the
// plugin calls refresh() when it changes.
import type { Clock } from "./clock";
import { isInspectorRequest, type InspectorState } from "./inspector-protocol";
import { refusalFor, type Refusal } from "./refusal";
import type { Session } from "./session";
import type { JsonObject, Key, KeyActionHandlers, StreamDeck } from "./streamdeck";

/** How long a refusal shows in a key's title before its own title returns. */
export const refusalTitleMs = 3000;

/** What a press or an inspector may use. */
export type KeyContext<S extends JsonObject> = {
  key: Key;
  settings: S;
  session: Session;
  /** Stores new settings for the key and shows its title for them. */
  setSettings(settings: S): Promise<void>;
};

export interface KeyAction<S extends JsonObject> {
  /** The action's UUID in the manifest. */
  uuid: string;
  /** The key's settings from what the app stored, with defaults filled in. */
  settings(stored: JsonObject): S;
  /** The title the key shows while no refusal does. */
  title(settings: S): string;
  /** The image of a two-state action: 0 or 1. */
  state?(settings: S): 0 | 1;
  /**
   * Starts keeping what title() and state() show up to date, while a key
   * shows the action with these settings. Returns how to stop.
   */
  watch?(settings: S): () => void;
  /** Does what a press does. Throwing refuses the press (see refusalFor). */
  press(ctx: KeyContext<S>): Promise<void>;
  /** What the inspector shows besides pairing and the refusal. */
  inspector?(ctx: KeyContext<S>): Promise<Partial<InspectorState>>;
}

/** What the plugin may do to an action's keys from outside a press. */
export type KeyActionKeys = {
  /** Shows each key's title and state again, where they changed. */
  refresh(): Promise<void>;
};

type Tracked<S> = {
  key: Key;
  settings: S;
  /** The reason the last press failed, for the inspector. */
  refusal: string | null;
  /** Ends the refusal title on show, if one is. */
  refusalTitle: AbortController | null;
  inspectorOpen: boolean;
  /** What the action's inspector() last gave. */
  extras: Partial<InspectorState>;
  /** The title and state last shown, so that a refresh sets only changes. */
  shown: { title: string | null; state: 0 | 1 | null };
  /** Stops what the action's watch() started for the key. */
  unwatch: (() => void) | null;
};

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Runs action on the app's keys, calling the Host through session. */
export function registerKeyAction<S extends JsonObject>(
  deck: StreamDeck,
  session: Session,
  clock: Clock,
  action: KeyAction<S>,
): KeyActionKeys {
  const keys = new Map<string, Tracked<S>>();

  /** Takes settings for the key, watching again only when they changed. */
  const settle = (t: Tracked<S>, settings: S) => {
    if (!t.unwatch || !same(settings, t.settings)) {
      t.unwatch?.();
      t.unwatch = action.watch?.(settings) ?? null;
    }
    t.settings = settings;
  };

  const track = (key: Key, stored: JsonObject): Tracked<S> => {
    let t = keys.get(key.id);
    const settings = action.settings(stored);
    if (!t) {
      t = {
        key,
        settings,
        refusal: null,
        refusalTitle: null,
        inspectorOpen: false,
        extras: {},
        shown: { title: null, state: null },
        unwatch: null,
      };
      keys.set(key.id, t);
    }
    t.key = key;
    settle(t, settings);
    return t;
  };

  const context = (t: Tracked<S>): KeyContext<S> => ({
    key: t.key,
    settings: t.settings,
    session,
    setSettings: async (settings) => {
      settle(t, settings);
      await quietly(t.key.setSettings(settings));
      await showTitle(t);
    },
  });

  /** Shows the key's title and state: always, or only where they changed. */
  const showTitle = async (t: Tracked<S>, always = true) => {
    const state = action.state?.(t.settings);
    if (state !== undefined && (always || state !== t.shown.state)) {
      t.shown.state = state;
      await quietly(t.key.setState(state));
    }
    if (t.refusalTitle) return;
    const title = action.title(t.settings);
    if (!always && title === t.shown.title) return;
    t.shown.title = title;
    await quietly(t.key.setTitle(title));
  };

  const sendState = async (t: Tracked<S>) => {
    if (!t.inspectorOpen) return;
    const state: InspectorState = { ...t.extras, type: "state", pairing: session.pairingView, refusal: t.refusal };
    await quietly(t.key.sendToInspector(state));
  };

  const refreshInspector = async (t: Tracked<S>) => {
    if (session.pairingView.state !== "paired") t.extras = {};
    await sendState(t);
    if (!action.inspector || session.pairingView.state !== "paired") return;
    try {
      t.extras = await action.inspector(context(t));
    } catch {
      return; // Keeps what it showed: an inspector() reports its own failures.
    }
    await sendState(t);
  };

  const refuse = async (t: Tracked<S>, refusal: Refusal) => {
    t.refusal = refusal.reason;
    t.refusalTitle?.abort();
    const shown = new AbortController();
    t.refusalTitle = shown;
    t.shown.title = null;
    await Promise.all([quietly(t.key.showAlert()), quietly(t.key.setTitle(refusal.title)), sendState(t)]);
    void clock.sleep(refusalTitleMs, shown.signal).then(() => {
      if (t.refusalTitle !== shown) return;
      t.refusalTitle = null;
      return showTitle(t);
    });
  };

  session.onChange(() => {
    for (const t of keys.values()) {
      if (t.inspectorOpen) void refreshInspector(t);
    }
  });

  const handlers: KeyActionHandlers = {
    async willAppear(key, stored) {
      await showTitle(track(key, stored));
    },
    willDisappear(keyId) {
      const t = keys.get(keyId);
      if (!t) return;
      t.refusalTitle?.abort();
      t.unwatch?.();
      keys.delete(keyId);
    },
    async settingsChanged(key, stored) {
      const t = track(key, stored);
      await showTitle(t);
      await sendState(t);
    },
    async keyDown(key, stored) {
      const t = track(key, stored);
      try {
        await action.press(context(t));
      } catch (e) {
        await refuse(t, refusalFor(e));
        return;
      }
      t.refusal = null;
      await Promise.all([quietly(t.key.showOk()), sendState(t), showTitle(t, false)]);
    },
    async inspectorOpened(key) {
      const t = keys.get(key.id);
      if (!t) return;
      t.inspectorOpen = true;
      await refreshInspector(t);
    },
    inspectorClosed(key) {
      const t = keys.get(key.id);
      if (t) t.inspectorOpen = false;
    },
    async messageFromInspector(key, message) {
      const t = keys.get(key.id);
      if (!t || !isInspectorRequest(message)) return;
      switch (message.type) {
        case "refresh":
          // OpenDeck connects inspectors before they show; answering is
          // harmless, as the app drops messages to a hidden one.
          await refreshInspector(t);
          return;
        case "pair":
          // Pairing takes minutes: the inspector hears of it through onChange.
          void session.pair(message.host);
          return;
        case "unpair":
          await session.forget();
          return;
      }
    },
  };
  deck.registerKeyAction(action.uuid, handlers);

  return {
    async refresh() {
      await Promise.all([...keys.values()].map((t) => showTitle(t, false)));
    },
  };
}

/** Waits for a call to the app, ignoring a failure: the app may not support it. */
async function quietly(p: Promise<void>) {
  try {
    await p;
  } catch {
    // Shown another way too: see the header comment.
  }
}
