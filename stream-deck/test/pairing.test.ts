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
  clock = new FakeClock();
});

afterEach(async () => {
  plugin?.stop();
  await host.close();
});

/** What the key's open property inspector was last told. */
function shown(key: FakeKey): InspectorState {
  return key.inspector as InspectorState;
}

/** The plugin, started, with a Play Sound key whose inspector is open. */
async function openInspector(): Promise<FakeKey> {
  plugin = await startPlugin(deck, { clock });
  const key = await deck.addKey(playSoundAction);
  await deck.openInspector(key);
  return key;
}

describe("pairing", () => {
  it("polls until the User approves, then stores the token", async () => {
    host.pendingPolls = 3;
    const key = await openInspector();

    await deck.fromInspector(key, { type: "pair", host: host.url });

    await vi.waitFor(() => expect(shown(key).pairing).toEqual({ state: "paired", host: host.url }));
    expect(deck.globalSettings).toEqual({ host: host.url, token: host.token });
    expect(host.requests("POST /api/v1/apps/device-codes").map((r) => r.body)).toEqual([
      { name: "Stream Deck", scopes: ["sounds:read", "sounds:play", "playback:read", "playback:control"] },
    ]);
    expect(host.requests("POST /api/v1/apps/device-codes/token")).toHaveLength(4);
  });

  it("shows the link and the code to copy, and asks the app to open the link", async () => {
    const key = await openInspector();

    await deck.fromInspector(key, { type: "pair", host: host.url });

    await vi.waitFor(() => expect(deck.globalSettings.token).toBe(host.token));
    expect(key.toInspector).toContainEqual(
      expect.objectContaining({
        pairing: { state: "waiting", host: host.url, userCode: host.userCode, verificationUrl: host.verificationUrl },
      }),
    );
    expect(deck.urlsOpened).toEqual([host.verificationUrl]);
  });

  it("still pairs when the app can't open the link", async () => {
    deck.openUrlWorks = false;
    const key = await openInspector();

    await deck.fromInspector(key, { type: "pair", host: host.url });

    await vi.waitFor(() => expect(shown(key).pairing.state).toBe("paired"));
    expect(deck.urlsOpened).toEqual([]);
    expect(deck.globalSettings).toEqual({ host: host.url, token: host.token });
  });

  it("waits the Host's interval before each poll, and longer when told to slow down", async () => {
    host.slowDowns = [10];
    host.pendingPolls = 1;
    const key = await openInspector();

    await deck.fromInspector(key, { type: "pair", host: host.url + "/" });

    await vi.waitFor(() => expect(shown(key).pairing.state).toBe("paired"));
    expect(clock.slept).toEqual([5000, 10000, 10000]);
    expect(deck.globalSettings.host).toBe(host.url);
  });

  it.each([
    ["denied", "Pairing was denied in the web UI."],
    ["expired", "The code expired before it was approved. Pair again."],
  ] as const)("says so when the pairing is %s, and stores no token", async (decision, reason) => {
    host.decision = decision;
    const key = await openInspector();

    await deck.fromInspector(key, { type: "pair", host: host.url });

    await vi.waitFor(() => expect(shown(key).pairing).toEqual({ state: "unpaired", host: host.url, reason }));
    expect(deck.globalSettings.token).toBeUndefined();
  });

  it("is asked for by a key pressed before it", async () => {
    plugin = await startPlugin(deck, { clock });
    const key = await deck.addKey(playSoundAction, { sound: { id: 1, name: "Airhorn" }, instance: null });
    await deck.openInspector(key);

    await deck.press(key);

    expect(host.asked).toEqual([]);
    expect(key.alerts).toBe(1);
    expect(key.title).toBe("Not\npaired");
    expect(shown(key)).toMatchObject({
      pairing: { state: "unpaired", host: "", reason: null },
      refusal: "Pair the plugin with your Host first: open any acoustic-bot key's settings.",
    });
    expect(shown(key).sounds).toBeUndefined();
  });

  it("refuses a Host URL that isn't one", async () => {
    const key = await openInspector();

    await deck.fromInspector(key, { type: "pair", host: "ftp://music.example.org" });

    await vi.waitFor(() => expect(shown(key).pairing.state).toBe("unpaired"));
    expect((shown(key).pairing as { reason: string }).reason).toMatch(/http:\/\/ or https:\/\//);
    expect(host.asked).toEqual([]);
  });
});
