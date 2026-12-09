import type { Instance } from "$lib/api";

/**
 * Why a Sound can't play on the Instance now, or null if it can: it must
 * be connected, and a Sound plays only where the User is, in its channel.
 */
export function whyNoSoundHere(
  instance: Pick<Instance, "name" | "youAreHere"> & { status: Pick<Instance["status"], "state"> },
): string | null {
  if (instance.status.state === "disconnected") return `${instance.name} isn't connected.`;
  if (!instance.youAreHere) return `Join ${instance.name}'s channel to play a Sound there.`;
  return null;
}
