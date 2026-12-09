// The StreamDeck adapter on Elgato's SDK (@elgato/streamdeck), which both
// Elgato's Stream Deck app and OpenDeck speak. Only this file and main.ts
// import the SDK; nothing here decides anything, so it has no tests of its
// own: the README's smoke test covers it.
import streamDeck, {
  SingletonAction,
  type DidReceiveSettingsEvent,
  type KeyAction,
  type KeyDownEvent,
  type PropertyInspectorDidAppearEvent,
  type PropertyInspectorDidDisappearEvent,
  type SendToPluginEvent,
  type WillAppearEvent,
  type WillDisappearEvent,
} from "@elgato/streamdeck";
import type { JsonObject, JsonValue, Key, KeyActionHandlers, StreamDeck } from "./streamdeck";

type SdkAction = { id: string; isKey(): boolean };

/** A Key on the SDK's KeyAction. */
function keyOf(action: KeyAction<JsonObject>): Key {
  return {
    id: action.id,
    setTitle: (title) => action.setTitle(title),
    showAlert: () => action.showAlert(),
    showOk: () => action.showOk(),
    setState: (state) => action.setState(state),
    setSettings: (settings) => action.setSettings(settings),
    async sendToInspector(message: JsonValue) {
      // The SDK sends to whichever inspector is open; only send to this key's.
      if (streamDeck.ui.action?.id === action.id) await streamDeck.ui.sendToPropertyInspector(message);
    },
  };
}

/** Calls fn with the event's key, ignoring dials and other controllers. */
function onKey(action: SdkAction, fn: (key: Key) => void | Promise<void>) {
  if (action.isKey()) return fn(keyOf(action as KeyAction<JsonObject>));
}

/** The SDK's action class for one of the plugin's key actions. */
class Forwarder extends SingletonAction<JsonObject> {
  constructor(
    readonly manifestId: string,
    private readonly h: KeyActionHandlers,
  ) {
    super();
  }

  override onWillAppear(ev: WillAppearEvent<JsonObject>) {
    return onKey(ev.action, (key) => this.h.willAppear?.(key, ev.payload.settings));
  }

  override onWillDisappear(ev: WillDisappearEvent<JsonObject>) {
    return this.h.willDisappear?.(ev.action.id);
  }

  override onKeyDown(ev: KeyDownEvent<JsonObject>) {
    return this.h.keyDown?.(keyOf(ev.action), ev.payload.settings);
  }

  override onDidReceiveSettings(ev: DidReceiveSettingsEvent<JsonObject>) {
    return onKey(ev.action, (key) => this.h.settingsChanged?.(key, ev.payload.settings));
  }

  override onPropertyInspectorDidAppear(ev: PropertyInspectorDidAppearEvent<JsonObject>) {
    return onKey(ev.action, (key) => this.h.inspectorOpened?.(key));
  }

  override onPropertyInspectorDidDisappear(ev: PropertyInspectorDidDisappearEvent<JsonObject>) {
    return onKey(ev.action, (key) => this.h.inspectorClosed?.(key));
  }

  override onSendToPlugin(ev: SendToPluginEvent<JsonValue, JsonObject>) {
    return onKey(ev.action, (key) => this.h.messageFromInspector?.(key, ev.payload));
  }
}

export const elgatoStreamDeck: StreamDeck = {
  getGlobalSettings: () => streamDeck.settings.getGlobalSettings<JsonObject>(),
  setGlobalSettings: (settings) => streamDeck.settings.setGlobalSettings(settings),
  openUrl: (url) => streamDeck.system.openUrl(url),
  registerKeyAction(uuid, handlers) {
    streamDeck.actions.registerAction(new Forwarder(uuid, handlers));
  },
};

/** Connects to the app; call once the actions are registered. */
export function connect(): Promise<void> {
  return streamDeck.connect();
}
