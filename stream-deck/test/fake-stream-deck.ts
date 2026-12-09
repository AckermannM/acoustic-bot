// A fake of the app that runs the plugin: it records what the plugin does to
// keys and global settings, and lets a test play the User (put an action on
// a key, press it, open its property inspector, send inspector messages).
import type { JsonObject, JsonValue, Key, KeyActionHandlers, StreamDeck } from "../src/streamdeck";

export class FakeKey implements Key {
  /** Every title set, oldest first. */
  readonly titles: string[] = [];
  alerts = 0;
  oks = 0;
  state: 0 | 1 = 0;
  settings: JsonObject;
  inspectorOpen = false;
  /** Messages the inspector received while open, oldest first. */
  readonly toInspector: JsonValue[] = [];

  constructor(
    private readonly deck: FakeStreamDeck,
    readonly id: string,
    readonly action: string,
    settings: JsonObject,
  ) {
    this.settings = settings;
  }

  /** The title the key shows now. */
  get title(): string {
    return this.titles.at(-1) ?? "";
  }

  /** The last message its inspector got, or undefined. */
  get inspector(): JsonValue | undefined {
    return this.toInspector.at(-1);
  }

  async setTitle(title: string) {
    this.titles.push(title);
  }

  async showAlert() {
    if (!this.deck.alertsWork) throw new Error("showAlert isn't supported");
    this.alerts++;
  }

  async showOk() {
    this.oks++;
  }

  async setState(state: 0 | 1) {
    this.state = state;
  }

  async setSettings(settings: JsonObject) {
    this.settings = structuredClone(settings);
  }

  async sendToInspector(message: JsonValue) {
    if (this.inspectorOpen) this.toInspector.push(structuredClone(message));
  }
}

export class FakeStreamDeck implements StreamDeck {
  globalSettings: JsonObject = {};
  /** URLs the plugin asked to open, whether or not that worked. */
  readonly urlsAsked: string[] = [];
  /** False makes openUrl a silent no-op, as on a host that can't open a browser. */
  openUrlWorks = true;
  readonly urlsOpened: string[] = [];
  /** False makes showAlert fail, as on a host without alerts. */
  alertsWork = true;

  private readonly actions = new Map<string, KeyActionHandlers>();
  private nextKey = 1;

  async getGlobalSettings() {
    return structuredClone(this.globalSettings);
  }

  async setGlobalSettings(settings: JsonObject) {
    this.globalSettings = structuredClone(settings);
  }

  async openUrl(url: string) {
    this.urlsAsked.push(url);
    if (this.openUrlWorks) this.urlsOpened.push(url);
  }

  registerKeyAction(uuid: string, handlers: KeyActionHandlers) {
    this.actions.set(uuid, handlers);
  }

  private handlers(key: FakeKey): KeyActionHandlers {
    const h = this.actions.get(key.action);
    if (!h) throw new Error(`no action ${key.action} is registered`);
    return h;
  }

  /** Puts the action on a new key, as dragging it onto the device does. */
  async addKey(action: string, settings: JsonObject = {}): Promise<FakeKey> {
    const key = new FakeKey(this, `key-${this.nextKey++}`, action, settings);
    await this.handlers(key).willAppear?.(key, structuredClone(settings));
    return key;
  }

  /** Sends willAppear for a key again, as OpenDeck does at start. */
  async appearAgain(key: FakeKey) {
    await this.handlers(key).willAppear?.(key, structuredClone(key.settings));
  }

  async press(key: FakeKey) {
    await this.handlers(key).keyDown?.(key, structuredClone(key.settings));
  }

  async openInspector(key: FakeKey) {
    key.inspectorOpen = true;
    await this.handlers(key).inspectorOpened?.(key);
  }

  async closeInspector(key: FakeKey) {
    key.inspectorOpen = false;
    await this.handlers(key).inspectorClosed?.(key);
  }

  /** The inspector sends the plugin a message. */
  async fromInspector(key: FakeKey, message: JsonValue) {
    await this.handlers(key).messageFromInspector?.(key, message);
  }

  /** The inspector writes the key's settings, and the app tells the plugin. */
  async inspectorSetsSettings(key: FakeKey, settings: JsonObject) {
    key.settings = structuredClone(settings);
    await this.handlers(key).settingsChanged?.(key, structuredClone(settings));
  }
}
