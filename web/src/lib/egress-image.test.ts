// Which Egress image the Add egress command names (egress-image.ts).
import { describe, expect, it } from "vitest";
import { egressImage } from "./egress-image";

describe("egressImage", () => {
  it.each(["0.1.0-beta.1", "1.0.0", "1.2.3-beta.999"])("pins a release Host's version %j", (version) => {
    expect(egressImage(version)).toBe(`ghcr.io/ackermannm/acoustic-bot-egress:${version}`);
  });

  it.each(["dev", "sha-6f0576f1a2b3", "v0.1.0-beta.1", "0.1.0-rc.1", "0.1", "", undefined])(
    "falls back to main for %j",
    (version) => {
      expect(egressImage(version)).toBe("ghcr.io/ackermannm/acoustic-bot-egress:main");
    },
  );
});
