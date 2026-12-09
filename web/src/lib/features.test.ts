// What the Features card says under a switch (features.ts).
import { describe, expect, it } from "vitest";
import { featureNotes, ytdlpOffNote } from "./features";

const sw = (over: Partial<Parameters<typeof featureNotes>[0]>) => ({
  on: true,
  forced: false,
  env: "ACOUSTIC_BOT_PASSWORD_RESET_ENABLED",
  unusable: "",
  ...over,
});

describe("featureNotes", () => {
  it("says nothing about a switch that works as set", () => {
    expect(featureNotes(sw({}))).toEqual([]);
    expect(featureNotes(sw({ on: false }))).toEqual([]);
  });

  it("names the variable that forces a switch", () => {
    expect(featureNotes(sw({ forced: true, on: false }))).toEqual([
      "Set by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED on this Host.",
    ]);
  });

  it("says why a switch that is on can't work", () => {
    expect(featureNotes(sw({ unusable: "SMTP isn't set up" }))).toEqual(["On, but SMTP isn't set up."]);
    expect(featureNotes(sw({ on: false, unusable: "SMTP isn't set up" }))).toEqual([]);
    expect(featureNotes(sw({ forced: true, unusable: "SMTP isn't set up" }))).toEqual([
      "Set by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED on this Host.",
      "On, but SMTP isn't set up.",
    ]);
  });
});

describe("ytdlpOffNote", () => {
  it("says nothing while the features that use yt-dlp are on", () => {
    expect(ytdlpOffNote({})).toBeNull();
    expect(ytdlpOffNote({ streaming: true, downloads: true })).toBeNull();
  });

  it("says streaming is off, so yt-dlp can be set up first", () => {
    expect(ytdlpOffNote({ streaming: false })).toBe(
      "Streaming links is off in Features. yt-dlp can still be set up here for when it is back on.",
    );
  });

  it("says both are off when downloading is off too", () => {
    expect(ytdlpOffNote({ streaming: false, downloads: false })).toBe(
      "Streaming and downloading links are off in Features. yt-dlp can still be set up here for when they are back on.",
    );
  });
});
