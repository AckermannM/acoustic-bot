// The property inspector's side of the app's WebSocket, as Elgato documents
// it and OpenDeck implements it: the app loads the inspector's page and calls
// window.connectElgatoStreamDeckSocket. OpenDeck may do so before the User
// opens the inspector, so nothing here assumes it is visible.
import type { InspectorRequest, InspectorState } from "../inspector-protocol";
import type { JsonObject } from "../streamdeck";

export type Inspector = {
  /** The key's settings as last known. */
  settings: JsonObject;
  /** Writes the key's settings; the plugin hears of it. */
  setSettings(settings: JsonObject): void;
  /** Asks the plugin to do something. */
  request(r: InspectorRequest): void;
  /**
   * Asks the app to open url in the browser. A plain link in the inspector
   * does nothing in OpenDeck, so links go through this.
   */
  openUrl(url: string): void;
};

type Handlers = {
  /** The plugin sent its state. */
  state(s: InspectorState, inspector: Inspector): void;
  /** The key's settings changed (or were first read). */
  settings(s: JsonObject, inspector: Inspector): void;
};

declare global {
  interface Window {
    connectElgatoStreamDeckSocket(port: string, uuid: string, registerEvent: string, info: string, actionInfo: string): void;
  }
}

/** Waits for the app to connect the inspector, then calls handlers. */
export function onConnect(handlers: Handlers) {
  window.connectElgatoStreamDeckSocket = (port, uuid, registerEvent, _info, actionInfo) => {
    const action = JSON.parse(actionInfo) as { action: string; payload?: { settings?: JsonObject } };
    const ws = new WebSocket(`ws://127.0.0.1:${port}`);
    const send = (message: object) => {
      if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(message));
    };
    const inspector: Inspector = {
      settings: action.payload?.settings ?? {},
      setSettings(settings) {
        inspector.settings = settings;
        send({ event: "setSettings", context: uuid, payload: settings });
      },
      request(r) {
        send({ event: "sendToPlugin", context: uuid, action: action.action, payload: r });
      },
      openUrl(url) {
        send({ event: "openUrl", payload: { url } });
      },
    };
    ws.onopen = () => {
      send({ event: registerEvent, uuid });
      handlers.settings(inspector.settings, inspector);
      inspector.request({ type: "refresh" });
    };
    ws.onmessage = (m) => {
      const ev = JSON.parse(String(m.data)) as { event: string; payload?: { settings?: JsonObject } & JsonObject };
      if (ev.event === "sendToPropertyInspector" && ev.payload?.type === "state") {
        handlers.state(ev.payload as unknown as InspectorState, inspector);
      } else if (ev.event === "didReceiveSettings" && ev.payload?.settings) {
        inspector.settings = ev.payload.settings;
        handlers.settings(inspector.settings, inspector);
      }
    };
  };
}
