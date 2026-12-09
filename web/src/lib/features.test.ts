// The Feature switches as the web UI knows them (features.ts).
import { describe, expect, it } from "vitest";
import { isOn, offNames, type Features } from "./features";

const off = (name: string) => ({
  on: false,
  name,
  reason: `An Owner turned off ${name} in Host settings.`,
  forced: false,
});

const features: Features = {
  streaming: off("streaming links"),
  downloads: { on: true, name: "downloading links", reason: "", forced: false },
};

describe("isOn", () => {
  it("tells a switch off from one on", () => {
    expect(isOn(features, "streaming")).toBe(false);
    expect(isOn(features, "downloads")).toBe(true);
  });

  it("counts a switch it wasn't told of as on", () => {
    expect(isOn(features, "egress")).toBe(true);
    expect(isOn({}, "streaming")).toBe(true);
  });
});

describe("offNames", () => {
  it("names the switches off among those asked for, in order", () => {
    expect(offNames(features, ["streaming", "downloads"])).toEqual([
      "streaming links",
    ]);
    expect(
      offNames({ ...features, downloads: off("downloading links") }, [
        "downloads",
        "streaming",
      ]),
    ).toEqual(["downloading links", "streaming links"]);
    expect(offNames({}, ["streaming", "downloads"])).toEqual([]);
  });
});
