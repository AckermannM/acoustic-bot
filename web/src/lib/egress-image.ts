// The Egress image the Add egress command names. An Egress runs the same
// version as its Host (docs/egress.md), so a released Host names its own
// version's tag; a development build (dev, sha-<commit>) names main.

// A release version as scripts/release.mjs defines it: X.Y.Z or
// X.Y.Z-beta.N, N from 1 to 999.
const RELEASE = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-beta\.[1-9]\d{0,2})?$/;

/** The Egress image for a Host of this version, as /about reports it. */
export function egressImage(hostVersion: string | undefined): string {
  const tag = hostVersion && RELEASE.test(hostVersion) ? hostVersion : "main";
  return `ghcr.io/ackermannm/acoustic-bot-egress:${tag}`;
}
