import { describe, expect, it } from "vitest";
import { canJoin, channelLabel, whereNow } from "./connection";

const music = { id: "1", name: "Music", path: "Lounge/Music" };

describe("a channel to pick", () => {
  it("goes by its path", () => {
    expect(channelLabel(music)).toBe("Lounge/Music");
    expect(canJoin(music)).toBe(true);
  });

  it("says why the Instance can't join it", () => {
    const direct = { ...music, unavailable: "bots can't take part in peer-to-peer calls" };
    expect(channelLabel(direct)).toBe("Lounge/Music (unavailable: bots can't take part in peer-to-peer calls)");
    expect(canJoin(direct)).toBe(false);
  });

  it("says why nobody would hear the Instance, which can join all the same", () => {
    const talk = { ...music, silenced: "the bot account isn't allowed to speak there" };
    expect(channelLabel(talk)).toBe("Lounge/Music (silent: the bot account isn't allowed to speak there)");
    expect(canJoin(talk)).toBe(true);
  });
});

describe("whereNow", () => {
  it("names the channel of a connected Instance", () => {
    expect(whereNow({ state: "connected", channel: music })).toBe("in Lounge/Music");
  });

  it("says it is on its way while there is no reason yet", () => {
    expect(whereNow({ state: "connecting", channel: null })).toBe("Connecting…");
  });

  it("gives the reason the last attempt failed", () => {
    expect(
      whereNow({ state: "reconnecting", channel: null, error: "the Voice server didn't answer in time" }),
    ).toBe("Reconnecting… the Voice server didn't answer in time");
  });

  it("gives the reason it gave up", () => {
    expect(whereNow({ state: "disconnected", channel: null, error: "the Voice server banned it" })).toBe(
      "Disconnected: the Voice server banned it",
    );
    expect(whereNow({ state: "disconnected", channel: null })).toBe("Disconnected");
  });
});
