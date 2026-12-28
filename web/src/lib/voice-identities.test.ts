import { describe, expect, it } from "vitest";
import { whereItCounts } from "./voice-identities";

describe("whereItCounts", () => {
  it("names the platform of a TeamSpeak identity", () => {
    expect(whereItCounts({ platform: "teamspeak3", installation: "" })).toBe("TeamSpeak 3");
  });
  it("names the installation of a Fluxer account", () => {
    expect(whereItCounts({ platform: "fluxer", installation: "https://fluxer.example.org" })).toBe(
      "Fluxer at fluxer.example.org",
    );
  });
  it("tells an installation without https apart", () => {
    expect(whereItCounts({ platform: "fluxer", installation: "http://fluxer.example.org:8080" })).toBe(
      "Fluxer at http://fluxer.example.org:8080",
    );
  });
});
