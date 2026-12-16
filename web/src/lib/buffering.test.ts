import { describe, expect, it } from "vitest";
import { bufferingText } from "./buffering";

describe("bufferingText", () => {
  it("names the item while its audio is fetched or downloaded", () => {
    expect(bufferingText({ reason: "fetching" }, "Blue Monday")).toBe("Fetching Blue Monday …");
    expect(bufferingText({ reason: "downloading" }, "Blue Monday")).toBe("Downloading Blue Monday …");
  });

  it("names the Egress it waits for", () => {
    expect(bufferingText({ reason: "waiting-for-egress", egress: "Home PC" }, "Blue Monday")).toBe(
      "Waiting for Egress Home PC …",
    );
  });
});
