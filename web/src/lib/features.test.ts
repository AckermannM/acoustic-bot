// What the Features card says under a switch (features.ts).
import { describe, expect, it } from "vitest";
import { featureNotes } from "./features";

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
