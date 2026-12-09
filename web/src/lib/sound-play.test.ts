import { describe, expect, it } from "vitest";
import { whyNoSoundHere } from "./sound-play";

describe("whyNoSoundHere", () => {
  const lounge = { name: "Lounge", status: { state: "connected" as const }, youAreHere: true };

  it("lets a Sound play where the User is", () => {
    expect(whyNoSoundHere(lounge)).toBeNull();
  });

  it("says when the User isn't in the Instance's channel", () => {
    expect(whyNoSoundHere({ ...lounge, youAreHere: false })).toBe(
      "Join Lounge's channel to play a Sound there.",
    );
  });

  it("says first when the Instance isn't connected", () => {
    expect(whyNoSoundHere({ ...lounge, status: { state: "disconnected" }, youAreHere: false })).toBe(
      "Lounge isn't connected.",
    );
  });
});
