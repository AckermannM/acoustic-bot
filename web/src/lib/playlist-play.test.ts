import { describe, expect, it } from "vitest";
import { mayPlayPlaylist } from "./playlist-play";

describe("mayPlayPlaylist", () => {
  const lounge = { permissions: ["playback.control"], status: { state: "connected" as const } };
  const mix = { length: 3 };

  it("plays a Playlist with Tracks on a connected Instance the User controls", () => {
    expect(mayPlayPlaylist(lounge, mix)).toBe(true);
  });

  it("doesn't play without an Instance picked", () => {
    expect(mayPlayPlaylist(null, mix)).toBe(false);
  });

  it("doesn't play without Control on the Instance", () => {
    expect(mayPlayPlaylist({ ...lounge, permissions: ["playback.queue"] }, mix)).toBe(false);
  });

  it("doesn't play while the Instance isn't connected", () => {
    expect(mayPlayPlaylist({ ...lounge, status: { state: "disconnected" } }, mix)).toBe(false);
  });

  it("doesn't play an empty Playlist", () => {
    expect(mayPlayPlaylist(lounge, { length: 0 })).toBe(false);
  });
});
