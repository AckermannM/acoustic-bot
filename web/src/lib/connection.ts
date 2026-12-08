import type { Instance, InstanceState } from "$lib/api";

/** Where an Instance's connection stands, in a word or two. */
export const stateLabel: Record<InstanceState, string> = {
  disconnected: "Disconnected",
  connecting: "Connecting…",
  connected: "Connected",
  reconnecting: "Reconnecting…",
};

/**
 * Where an Instance is, in a line: its channel while connected, otherwise
 * its state and, once an attempt failed or it gave up, why.
 */
export function whereNow(status: Pick<Instance["status"], "state" | "channel" | "error">): string {
  if (status.channel) return `in ${status.channel.path || status.channel.name}`;
  const label = stateLabel[status.state];
  if (!status.error) return label;
  return status.state === "disconnected" ? `${label}: ${status.error}` : `${label} ${status.error}`;
}
