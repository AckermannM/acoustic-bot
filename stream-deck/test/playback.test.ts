import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nowPlayingAction } from "../src/actions/now-playing";
import { pauseResumeAction } from "../src/actions/pause-resume";
import { skipAction } from "../src/actions/skip";
import { stopSoundsAction } from "../src/actions/stop-sounds";
import { volumeDownAction, volumeUpAction } from "../src/actions/volume";
import type { InspectorState } from "../src/inspector-protocol";
import { hereRefreshMs, reconnectDelaysMs } from "../src/live";
import { startPlugin, type Plugin } from "../src/plugin";
import { FakeClock } from "./fake-clock";
import { FakeHost } from "./fake-host";
import { FakeStreamDeck, type FakeKey } from "./fake-stream-deck";

let host: FakeHost;
let deck: FakeStreamDeck;
let clock: FakeClock;
let plugin: Plugin;

beforeEach(async () => {
  host = await FakeHost.start();
  deck = new FakeStreamDeck();
  deck.globalSettings = { host: host.url, token: host.token };
  clock = new FakeClock(false);
  plugin = await startPlugin(deck, { clock });
});

afterEach(async () => {
  plugin.stop();
  await host.close();
});

const whereIAm = { instance: null };
const pinned = (id: number) => ({ instance: id });

/** The bodies of the requests to a route, oldest first. */
const bodies = (route: string) => host.requests(route).map((r) => r.body);
/** The routes the plugin called besides listing Instances, oldest first. */
const calls = () => host.asked.map((r) => `${r.method} ${r.path}`);
/** What each "where I am" lookup was for, oldest first. */
const whereIAmPurposes = () => host.requests("GET /api/v1/instances/where-i-am").map((r) => r.query);

function shown(key: FakeKey): InspectorState {
  return key.inspector as InspectorState;
}

/** Waits until the plugin has its WebSocket open and has heard the snapshot. */
async function listening() {
  await vi.waitFor(() => expect(plugin.live.connected).toBe(true));
}

describe("a Stop Sounds key", () => {
  it("stops the Sound where the User is", async () => {
    const key = await deck.addKey(stopSoundsAction, whereIAm);

    await deck.press(key);

    expect(bodies("POST /api/v1/sounds/stop")).toEqual([{ instance: null }]);
    expect(key.oks).toBe(1);
  });

  it("stops the Sound on its pinned Instance", async () => {
    const key = await deck.addKey(stopSoundsAction, pinned(2));

    await deck.press(key);

    expect(bodies("POST /api/v1/sounds/stop")).toEqual([{ instance: 2 }]);
  });
});

describe("a Skip key", () => {
  it("skips where the User is", async () => {
    const key = await deck.addKey(skipAction, whereIAm);

    await deck.press(key);

    expect(calls()).toEqual(["GET /api/v1/instances/where-i-am", "POST /api/v1/instances/1/next"]);
    expect(whereIAmPurposes()).toEqual(["for=control"]);
    expect(key.oks).toBe(1);
  });

  it("skips where the User may control playback", async () => {
    host.controlWhereIAm = 2;
    const key = await deck.addKey(skipAction, whereIAm);

    await deck.press(key);

    expect(host.requests("POST /api/v1/instances/2/next")).toHaveLength(1);
  });

  it("skips on its pinned Instance", async () => {
    const key = await deck.addKey(skipAction, pinned(2));

    await deck.press(key);

    expect(calls()).toEqual(["POST /api/v1/instances/2/next"]);
  });

  it("says so when the User isn't in a channel with an Instance, and skips nothing", async () => {
    host.whereIAm = null;
    const key = await deck.addKey(skipAction, whereIAm);
    await deck.openInspector(key);

    await deck.press(key);

    expect(host.requests("POST /api/v1/instances/1/next")).toEqual([]);
    expect(key.alerts).toBe(1);
    expect(key.title).toBe("Not in a\nchannel");
    expect(shown(key).refusal).toBe("You aren't in a channel with an Instance you may use.");
  });

  it("shows a refusal as the Play Sound key does", async () => {
    host.refuse.set("POST /api/v1/instances/{id}/next", { status: 403, error: "The app lacks the scope playback:control." });
    const key = await deck.addKey(skipAction, pinned(1));
    await deck.openInspector(key);

    await deck.press(key);

    expect(key.alerts).toBe(1);
    expect(key.title).toBe("Not\nallowed");
    expect(shown(key).refusal).toBe("The app lacks the scope playback:control.");
    await clock.advance(3000);
    expect(key.title).toBe("");
  });

  it("asks to pair again when the token was revoked", async () => {
    const key = await deck.addKey(skipAction, pinned(1));
    host.token = "acb_another-token";

    await deck.press(key);

    expect(key.title).toBe("Pair\nagain");
    expect(deck.globalSettings).toEqual({ host: host.url });
  });
});

describe("a Pause/Resume key", () => {
  it("pauses where the User is, then resumes", async () => {
    const key = await deck.addKey(pauseResumeAction, whereIAm);

    await deck.press(key);
    expect(host.requests("POST /api/v1/instances/1/pause")).toHaveLength(1);
    expect(key.state).toBe(1);

    await deck.press(key);
    expect(host.requests("POST /api/v1/instances/1/resume")).toHaveLength(1);
    expect(key.state).toBe(0);
  });

  it("shows the state where the User may read it, and presses where they may control it", async () => {
    host.instances[1].playing = { title: "Tune", artist: "" };
    host.controlWhereIAm = 2;
    const key = await deck.addKey(pauseResumeAction, whereIAm);
    await vi.waitFor(() => expect(whereIAmPurposes()).toEqual(["for=read"]));

    await deck.press(key);

    expect(whereIAmPurposes()).toEqual(["for=read", "for=control"]);
    expect(host.requests("POST /api/v1/instances/2/pause")).toHaveLength(1);
    expect(host.requests("POST /api/v1/instances/1/pause")).toEqual([]);
  });

  it("pauses on its pinned Instance", async () => {
    host.instances[1].playing = { title: "Tune", artist: "" };
    const key = await deck.addKey(pauseResumeAction, pinned(2));

    await deck.press(key);

    expect(calls()).toContain("POST /api/v1/instances/2/pause");
    expect(calls()).not.toContain("GET /api/v1/instances/where-i-am");
  });

  it("resumes an Instance paused elsewhere", async () => {
    host.instances[0].paused = true;
    const key = await deck.addKey(pauseResumeAction, pinned(1));
    await listening();

    await deck.press(key);

    expect(host.requests("POST /api/v1/instances/1/resume")).toHaveLength(1);
  });

  it("follows the paused state from the WebSocket", async () => {
    const key = await deck.addKey(pauseResumeAction, pinned(1));
    await listening();
    expect(key.state).toBe(0);

    host.instances[0].paused = true;
    host.changed(host.instances[0]);

    await vi.waitFor(() => expect(key.state).toBe(1));
  });

  it("follows the User into another channel", async () => {
    host.instances[1].paused = true;
    host.instances[1].playing = { title: "Tune", artist: "" };
    const key = await deck.addKey(pauseResumeAction, whereIAm);
    await vi.waitFor(() => expect(host.requests("GET /api/v1/instances/where-i-am")).toHaveLength(1));
    expect(key.state).toBe(0);

    host.whereIAm = 2;
    await clock.advance(hereRefreshMs);

    await vi.waitFor(() => expect(key.state).toBe(1));
  });
});

describe("a Now playing key", () => {
  it("shows what its pinned Instance plays, and follows the WebSocket", async () => {
    const key = await deck.addKey(nowPlayingAction, pinned(1));
    await vi.waitFor(() => expect(key.title).toBe("Band – Song"));

    host.instances[0].playing = { title: "Other Song", artist: "Other Band" };
    host.changed(host.instances[0]);
    await vi.waitFor(() => expect(key.title).toBe("Other Band – Other Song"));

    host.instances[0].playing = { title: "Radio One", artist: "" };
    host.changed(host.instances[0]);
    await vi.waitFor(() => expect(key.title).toBe("Radio One"));

    host.instances[0].playing = null;
    host.changed(host.instances[0]);
    await vi.waitFor(() => expect(key.title).toBe(""));
  });

  it("shows what plays where the User is", async () => {
    host.instances[1].playing = { title: "Tune", artist: "Gamer" };
    host.whereIAm = 2;
    const key = await deck.addKey(nowPlayingAction, whereIAm);

    await vi.waitFor(() => expect(key.title).toBe("Gamer – Tune"));
    await deck.press(key);
    expect(whereIAmPurposes()).toEqual(["for=read", "for=read"]);
  });

  it("shows nothing when the User isn't in a channel with an Instance", async () => {
    host.whereIAm = null;
    const key = await deck.addKey(nowPlayingAction, whereIAm);
    await vi.waitFor(() => expect(host.requests("GET /api/v1/instances/where-i-am")).toHaveLength(1));
    await listening();

    expect(key.title).toBe("");
  });

  it("follows a change to its settings", async () => {
    host.instances[1].playing = { title: "Tune", artist: "Gamer" };
    const key = await deck.addKey(nowPlayingAction, pinned(1));
    await vi.waitFor(() => expect(key.title).toBe("Band – Song"));

    await deck.inspectorSetsSettings(key, pinned(2));

    await vi.waitFor(() => expect(key.title).toBe("Gamer – Tune"));
  });
});

describe("a Volume key", () => {
  it("turns the volume up where the User is by 10, unless set otherwise", async () => {
    const up = await deck.addKey(volumeUpAction, whereIAm);
    const down = await deck.addKey(volumeDownAction, { instance: null, step: 25 });

    await deck.press(up);
    await deck.press(down);

    expect(bodies("POST /api/v1/instances/1/volume")).toEqual([{ volume: 60 }, { volume: 35 }]);
    expect(whereIAmPurposes()).toEqual(["for=control", "for=control"]);
    expect(up.oks).toBe(1);
  });

  it("turns the volume on its pinned Instance", async () => {
    const key = await deck.addKey(volumeDownAction, pinned(2));

    await deck.press(key);

    expect(bodies("POST /api/v1/instances/2/volume")).toEqual([{ volume: 20 }]);
  });

  it("stops at 100", async () => {
    host.instances[0].volume = 95;
    const key = await deck.addKey(volumeUpAction, whereIAm);

    await deck.press(key);
    await deck.press(key);

    expect(bodies("POST /api/v1/instances/1/volume")).toEqual([{ volume: 100 }, { volume: 100 }]);
  });

  it("stops at 0", async () => {
    host.instances[1].volume = 5;
    const key = await deck.addKey(volumeDownAction, pinned(2));

    await deck.press(key);
    await deck.press(key);

    expect(bodies("POST /api/v1/instances/2/volume")).toEqual([{ volume: 0 }, { volume: 0 }]);
  });

  it("steps from the volume set elsewhere", async () => {
    const key = await deck.addKey(volumeUpAction, pinned(1));
    await listening();
    host.instances[0].volume = 70;
    host.changed(host.instances[0]);
    await vi.waitFor(() => expect(plugin.live.instance(1)?.volume).toBe(70));

    await deck.press(key);

    expect(bodies("POST /api/v1/instances/1/volume")).toEqual([{ volume: 80 }]);
  });
});

describe("the playback keys' inspector", () => {
  it("lists the Instances to pin", async () => {
    const key = await deck.addKey(skipAction, whereIAm);

    await deck.openInspector(key);

    await vi.waitFor(() =>
      expect(shown(key)).toMatchObject({
        pairing: { state: "paired", host: host.url },
        instances: { items: [{ id: 1, name: "Lounge" }, { id: 2, name: "Gaming" }], error: null },
      }),
    );
  });
});

describe("the WebSocket", () => {
  it("is one for every key, however often they appear", async () => {
    const keys = [
      await deck.addKey(nowPlayingAction, pinned(1)),
      await deck.addKey(pauseResumeAction, pinned(1)),
      await deck.addKey(nowPlayingAction, whereIAm),
    ];
    for (const key of keys) await deck.appearAgain(key);
    await listening();

    host.instances[0].paused = true;
    host.instances[0].playing = { title: "Next", artist: "Band" };
    host.changed(host.instances[0]);

    await vi.waitFor(() => expect(keys.map((k) => k.title)).toEqual(["Band – Next", "", "Band – Next"]));
    expect(keys[1].state).toBe(1);
    expect(host.eventsOpened).toBe(1);
    expect(host.sockets).toHaveLength(1);
  });

  it("reconnects after a drop, waiting longer each time", async () => {
    const key = await deck.addKey(nowPlayingAction, pinned(1));
    await listening();

    host.dropEvents();
    await vi.waitFor(() => expect(plugin.live.connected).toBe(false));
    host.instances[0].playing = { title: "Missed", artist: "Band" };
    await clock.advance(reconnectDelaysMs[0]);

    await vi.waitFor(() => expect(key.title).toBe("Band – Missed"));
    expect(host.eventsOpened).toBe(2);

    host.refuseEvents = { status: 503, error: "Restarting." };
    host.dropEvents(1001);
    await vi.waitFor(() => expect(plugin.live.connected).toBe(false));
    await clock.advance(reconnectDelaysMs[0]);
    await vi.waitFor(() => expect(clock.slept.filter((ms) => ms === reconnectDelaysMs[1])).toHaveLength(1));
    host.refuseEvents = null;
    await clock.advance(reconnectDelaysMs[1]);

    await vi.waitFor(() => expect(plugin.live.connected).toBe(true));
    expect(host.eventsOpened).toBe(3);
  });

  it("forgets the token when the Host closes it as revoked", async () => {
    const key = await deck.addKey(skipAction, pinned(1));
    await listening();
    await deck.openInspector(key);

    host.dropEvents(4401, "The token is unknown or was revoked. Authorise the app again.");

    await vi.waitFor(() => expect(deck.globalSettings).toEqual({ host: host.url }));
    expect(shown(key).pairing).toEqual({
      state: "unpaired",
      host: host.url,
      reason: "The Host no longer accepts this plugin's token. Pair again.",
    });
  });

  it("forgets the token when its upgrade is refused with 401", async () => {
    plugin.stop();
    host.token = "acb_another-token";
    plugin = await startPlugin(deck, { clock });

    await vi.waitFor(() => expect(deck.globalSettings).toEqual({ host: host.url }));
  });

  it("keeps the token when Companion Apps are switched off, and comes back", async () => {
    await listening();

    host.refuseEvents = { status: 409, error: "An Owner turned off Companion Apps in Host settings." };
    host.dropEvents(4409, "An Owner turned off Companion Apps in Host settings.");
    await vi.waitFor(() => expect(plugin.live.connected).toBe(false));
    await clock.advance(reconnectDelaysMs[0]);
    await vi.waitFor(() => expect(clock.slept).toContain(reconnectDelaysMs[1]));
    host.refuseEvents = null;
    await clock.advance(reconnectDelaysMs[1]);

    await vi.waitFor(() => expect(plugin.live.connected).toBe(true));
    expect(deck.globalSettings).toEqual({ host: host.url, token: host.token });
  });

  it("closes when the User unpairs", async () => {
    const key = await deck.addKey(skipAction, pinned(1));
    await listening();

    await deck.fromInspector(key, { type: "unpair" });

    await vi.waitFor(() => expect(host.sockets).toHaveLength(0));
    expect(plugin.live.connected).toBe(false);
  });
});
