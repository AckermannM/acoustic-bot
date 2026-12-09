// What the Health card says about each Host problem (problems.ts).
import { describe, expect, it } from "vitest";
import type { HostProblem } from "./api";
import { problemLines } from "./problems";

const resetForced: HostProblem = {
  kind: "password-reset-forced-on",
  message: "Password reset by email is forced on by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED, but SMTP isn't set up.",
  card: "smtp",
};

describe("problemLines", () => {
  it("links each problem to the card that fixes it", () => {
    expect(problemLines([resetForced], true)).toEqual([
      { kind: resetForced.kind, message: resetForced.message, link: { card: "smtp", text: "Go to Email (SMTP)" } },
    ]);
  });

  it("says who fixes it when its card is only an Owner's", () => {
    expect(problemLines([resetForced], false)).toEqual([
      { kind: resetForced.kind, message: resetForced.message, link: null, note: "An Owner fixes this in Email (SMTP)." },
    ]);
  });

  it("links to the yt-dlp card", () => {
    expect(problemLines([{ ...resetForced, card: "ytdlp" }], true)[0].link).toEqual({
      card: "ytdlp",
      text: "Go to yt-dlp updates",
    });
  });
});
