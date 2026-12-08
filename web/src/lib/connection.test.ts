import { describe, expect, it } from "vitest";
import { whereNow } from "./connection";

const music = { id: "1", name: "Music", path: "Lounge/Music" };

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
