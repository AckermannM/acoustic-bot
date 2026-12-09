// The thin adapter between the plugin and the app that runs it (Elgato's
// Stream Deck app or OpenDeck). Everything the plugin does to a key or asks of
// the app goes through these interfaces, so that actions can be tested with a
// fake (test/fake-stream-deck.ts). elgato.ts implements them on Elgato's SDK.
//
// OpenDeck's quirks (docs/stream-deck/opendeck-findings.md) shape the
// contract: every call here may do nothing, willAppear may come twice, and
// settingsChanged also fires for the plugin's own reads. Callers must not
// depend on any of them having an effect.

export type JsonValue = string | number | boolean | null | JsonValue[] | { [key: string]: JsonValue };
export type JsonObject = { [key: string]: JsonValue };

/** One key on a device that holds one of the plugin's actions. */
export interface Key {
  /** The key's context: stable while the key shows the action. */
  readonly id: string;
  setTitle(title: string): Promise<void>;
  /** The app's brief "failed" overlay on the key. */
  showAlert(): Promise<void>;
  /** The app's brief "done" overlay on the key. */
  showOk(): Promise<void>;
  /** Picks the image of a two-state action. */
  setState(state: 0 | 1): Promise<void>;
  /** Stores the key's own settings. */
  setSettings(settings: JsonObject): Promise<void>;
  /**
   * Sends a message to the key's property inspector. The app drops it unless
   * that inspector is open.
   */
  sendToInspector(message: JsonValue): Promise<void>;
}

/** What a key action hears from the app. Each handler is optional. */
export interface KeyActionHandlers {
  /** The key appeared on a device, with its settings. May come twice. */
  willAppear?(key: Key, settings: JsonObject): void | Promise<void>;
  /** The key no longer shows the action. */
  willDisappear?(keyId: string): void | Promise<void>;
  keyDown?(key: Key, settings: JsonObject): void | Promise<void>;
  /** The key's settings, after the inspector changed them or a read. */
  settingsChanged?(key: Key, settings: JsonObject): void | Promise<void>;
  /** The User opened the key's property inspector. */
  inspectorOpened?(key: Key): void | Promise<void>;
  inspectorClosed?(key: Key): void | Promise<void>;
  /** A message the key's property inspector sent. */
  messageFromInspector?(key: Key, message: JsonValue): void | Promise<void>;
}

/** The app running the plugin. */
export interface StreamDeck {
  /** The plugin's own settings, shared by all its keys. */
  getGlobalSettings(): Promise<JsonObject>;
  setGlobalSettings(settings: JsonObject): Promise<void>;
  /** Asks the app to open the URL in the browser. It may do nothing. */
  openUrl(url: string): Promise<void>;
  /** Registers the handlers of the action with the manifest's UUID. */
  registerKeyAction(uuid: string, handlers: KeyActionHandlers): void;
}
