// How a User's Voice identities are shown.
import type { VoiceIdentity } from "./api";
import { platforms } from "./instance-settings";

/**
 * Where a Voice identity counts: its Voice platform and, where each
 * installation has accounts of its own, the installation. Only an
 * installation without https shows its scheme.
 */
export function whereItCounts(v: Pick<VoiceIdentity, "platform" | "installation">): string {
  // A newer Host may know a platform this page doesn't.
  const name = platforms[v.platform]?.name ?? v.platform;
  return v.installation === "" ? name : `${name} at ${v.installation.replace(/^https:\/\//, "")}`;
}
