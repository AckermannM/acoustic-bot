import type { Channel, Instance, InstanceState } from "$lib/api";

/** Where an Instance's connection stands, in a word or two. */
export const stateLabel: Record<InstanceState, string> = {
  disconnected: "Disconnected",
  connecting: "Connecting…",
  connected: "Connected",
  reconnecting: "Reconnecting…",
};

/** Whether an Instance can be sent to a channel, as far as is known. */
export const canJoin = (ch: Channel): boolean => !ch.unavailable;

/** A channel in a list to pick from: its path, and what is wrong with it. */
export function channelLabel(ch: Channel): string {
  if (ch.unavailable) return `${ch.path} (unavailable: ${ch.unavailable})`;
  if (ch.silenced) return `${ch.path} (silent: ${ch.silenced})`;
  return ch.path;
}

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
