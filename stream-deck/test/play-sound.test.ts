import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { playSoundAction } from "../src/actions/play-sound";
import type { InspectorState } from "../src/inspector-protocol";
import { startPlugin, type Plugin } from "../src/plugin";
import { FakeClock } from "./fake-clock";
import { FakeHost } from "./fake-host";
import { FakeStreamDeck, type FakeKey } from "./fake-stream-deck";

let host: FakeHost;
let deck: FakeStreamDeck;
let clock: FakeClock;
let plugin: Plugin | undefined;

beforeEach(async () => {
  host = await FakeHost.start();
  deck = new FakeStreamDeck();
  deck.globalSettings = { host: host.url, token: host.token };
  clock = new FakeClock(false);
  plugin = await startPlugin(deck, { clock });
});

afterEach(async () => {
  plugin?.stop();
  await host.close();
});

const airhorn = { sound: { id: 1, name: "Airhorn" }, instance: null };

function shown(key: FakeKey): InspectorState {
  return key.inspector as InspectorState;
}

const plays = () => host.requests("POST /api/v1/sounds/1/play");

describe("a Play Sound key", () => {
  it("shows the Sound's name as its title", async () => {
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.appearAgain(key);

    expect(key.title).toBe("Airhorn");
  });

  it("plays the Sound where the User is", async () => {
    const key = await deck.addKey(playSoundAction, airhorn);

    await deck.press(key);

    expect(plays()).toEqual([
      { method: "POST", path: "/api/v1/sounds/1/play", query: "", token: host.token, body: { instance: null } },
    ]);
    expect(key.oks).toBe(1);
    expect(key.alerts).toBe(0);
  });

  it("plays the Sound on its pinned Instance", async () => {
    const key = await deck.addKey(playSoundAction, { ...airhorn, instance: 2 });

    await deck.press(key);

    expect(plays().map((r) => r.body)).toEqual([{ instance: 2 }]);
  });

  it("asks for a Sound before one is picked", async () => {
    const key = await deck.addKey(playSoundAction);
    await deck.openInspector(key);

    await deck.press(key);

    expect(host.asked.filter((r) => r.method === "POST")).toEqual([]);
    expect(key.alerts).toBe(1);
    expect(key.title).toBe("Pick a\nSound");
    expect(shown(key).refusal).toBe("Pick the Sound this key plays in its settings.");
  });

  it("follows the inspector's choice of Sound into its title", async () => {
    const key = await deck.addKey(playSoundAction);

    await deck.inspectorSetsSettings(key, { sound: { id: 2, name: "Rimshot" }, instance: 1 });
    await deck.press(key);

    expect(key.title).toBe("Rimshot");
    expect(host.requests("POST /api/v1/sounds/2/play").map((r) => r.body)).toEqual([{ instance: 1 }]);
  });
});

describe("a refused Play Sound press", () => {
  it.each([
    ["not in a channel with an Instance", 409, "not-where-i-am", "You aren't in a channel with an Instance you may use.", undefined, "Not in a\nchannel"],
    ["in its cooldown", 429, "sound-cooldown", "Wait 2 s before your next Sound.", 2, "Wait\n2 s"],
    ["without the Permission", 403, undefined, "You lack the Permission sounds.play on the Instance.", undefined, "Not\nallowed"],
    ["on an Instance that is offline", 409, "instance-offline", "The Instance isn't connected.", undefined, "Offline"],
    ["with the soundboard off", 409, "feature-off", "An Owner turned off the soundboard in Host settings.", undefined, "Off"],
    ["with Companion Apps forced off", 409, "feature-off", "ACOUSTIC_BOT_COMPANION_APPS_ENABLED turns off Companion Apps on this Host.", undefined, "Off"],
    ["for a reason it has no code for", 409, "something-new", "The Instance isn't connected.", undefined, "Refused"],
    ["for a reason without a code", 409, undefined, "The Instance isn't connected.", undefined, "Refused"],
  ])("%s shows the alert, the reason briefly in the title and in the inspector", async (_, status, code, error, retryAfter, title) => {
    host.refuse.set("POST /api/v1/sounds/{id}/play", { status, code, error, retryAfter });
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.openInspector(key);

    await deck.press(key);

    expect(key.alerts).toBe(1);
    expect(key.title).toBe(title);
    expect(shown(key).refusal).toBe(error);

    await clock.advance(3000);
    expect(key.title).toBe("Airhorn");
    expect(shown(key).refusal).toBe(error);
  });

  it("pinned to an Instance whose channel the User isn't in, says it isn't in its channel", async () => {
    const error = "You must be in that Instance's channel to play a Sound there.";
    host.refuse.set("POST /api/v1/sounds/{id}/play", { status: 409, code: "not-in-that-channel", error });
    const key = await deck.addKey(playSoundAction, { ...airhorn, instance: 2 });
    await deck.openInspector(key);

    await deck.press(key);

    expect(key.alerts).toBe(1);
    expect(key.title).toBe("Not in\nits\nchannel");
    expect(shown(key).refusal).toBe(error);
  });

  it("still shows in the title and the inspector when the app has no alert", async () => {
    deck.alertsWork = false;
    host.refuse.set("POST /api/v1/sounds/{id}/play", { status: 409, code: "instance-offline", error: "The Instance isn't connected." });
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.openInspector(key);

    await deck.press(key);

    expect(key.title).toBe("Offline");
    expect(shown(key).refusal).toBe("The Instance isn't connected.");
  });

  it("shows in an inspector opened after it", async () => {
    host.refuse.set("POST /api/v1/sounds/{id}/play", { status: 409, code: "instance-offline", error: "The Instance isn't connected." });
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.press(key);

    await deck.openInspector(key);

    expect(shown(key).refusal).toBe("The Instance isn't connected.");
  });

  it("is cleared from the inspector by a press that plays", async () => {
    host.refuse.set("POST /api/v1/sounds/{id}/play", { status: 409, code: "instance-offline", error: "The Instance isn't connected." });
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.openInspector(key);
    await deck.press(key);

    host.refuse.clear();
    await deck.press(key);

    expect(shown(key).refusal).toBeNull();
    expect(key.oks).toBe(1);
  });

  it("says the Host can't be reached when it is away", async () => {
    await host.close();
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.openInspector(key);

    await deck.press(key);

    expect(key.title).toBe("No\nHost");
    expect(shown(key).refusal).toBe(`Can't reach the Host at ${host.url}.`);
  });
});

describe("a revoked token", () => {
  it("is forgotten, and the User is asked to pair again", async () => {
    host.token = "acb_another-token";
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.openInspector(key);

    await deck.press(key);

    expect(deck.globalSettings).toEqual({ host: host.url });
    expect(key.alerts).toBe(1);
    expect(key.title).toBe("Pair\nagain");
    expect(shown(key).pairing).toEqual({
      state: "unpaired",
      host: host.url,
      reason: "The Host no longer accepts this plugin's token. Pair again.",
    });
  });

  it("isn't sent again: the next press asks to pair without calling the Host", async () => {
    host.token = "acb_another-token";
    const key = await deck.addKey(playSoundAction, airhorn);
    await deck.press(key);
    const asked = host.asked.length;

    await deck.press(key);

    expect(host.asked).toHaveLength(asked);
    expect(key.alerts).toBe(2);
  });
});

describe("a Play Sound key's inspector", () => {
  it("lists the Host's Sounds and the Instances to pin", async () => {
    const key = await deck.addKey(playSoundAction, airhorn);

    await deck.openInspector(key);

    await vi.waitFor(() =>
      expect(shown(key)).toMatchObject({
        pairing: { state: "paired", host: host.url },
        sounds: { items: [{ id: 1, name: "Airhorn" }, { id: 2, name: "Rimshot" }], error: null },
        instances: { items: [{ id: 1, name: "Lounge" }, { id: 2, name: "Gaming" }], error: null },
      }),
    );
  });

  it("says why it can't list the Instances, as for a token without playback:read", async () => {
    host.refuse.set("GET /api/v1/instances", { status: 403, error: "The app lacks the scope playback:read." });
    const key = await deck.addKey(playSoundAction, airhorn);

    await deck.openInspector(key);

    await vi.waitFor(() =>
      expect(shown(key).instances).toEqual({ items: [], error: "The app lacks the scope playback:read." }),
    );
  });

  it("follows a Sound renamed on the Host into the key's title", async () => {
    host.sounds = [{ id: 1, name: "Air horn" }];
    const key = await deck.addKey(playSoundAction, airhorn);

    await deck.openInspector(key);

    await vi.waitFor(() => expect(key.title).toBe("Air horn"));
    expect(key.settings).toEqual({ sound: { id: 1, name: "Air horn" }, instance: null });
  });
});
