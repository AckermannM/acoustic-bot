// What the playback keys share: their target, "where I am" or a pinned
// Instance, and an inspector that offers the Instances to pin.
import type { ApiClient, InstanceStatus, WhereIAmPurpose } from "../api";
import type { Choices } from "../inspector-protocol";
import type { KeyContext } from "../key-action";
import type { Live } from "../live";
import type { Session } from "../session";
import type { JsonObject } from "../streamdeck";

export type TargetSettings = {
  /** The pinned Instance's ID, or null for "where I am". */
  instance: number | null;
};

export function targetSettings(stored: JsonObject): TargetSettings {
  return { instance: typeof stored.instance === "number" ? stored.instance : null };
}

/**
 * The target Instance as it is now, for purpose: from the WebSocket while it
 * is open, else asked of the Host. "where I am" is always looked up afresh,
 * as the User may have moved, among the Instances the app may use for
 * purpose: a press that controls playback asks "control".
 */
export async function target(
  session: Session,
  live: Live,
  instance: number | null,
  purpose: WhereIAmPurpose,
): Promise<InstanceStatus> {
  if (instance === null) return live.lookUpWhereIAm(purpose);
  const known = live.connected ? live.instance(instance) : undefined;
  return known ?? live.update(await session.call((api) => api.instance(instance)));
}

/** The target Instance as last heard of, for a key's title or state. */
export function shownTarget(live: Live, instance: number | null): InstanceStatus | null | undefined {
  return instance === null ? live.whereIAm : live.instance(instance);
}

/** Keeps the target up to date for a key that shows it. */
export function watchTarget(live: Live, instance: number | null): () => void {
  return instance === null ? live.watchWhereIAm() : () => undefined;
}

/** The inspector of a playback key: the Instances to pin. */
export async function targetInspector<S extends TargetSettings & JsonObject>(ctx: KeyContext<S>) {
  return { instances: await choices(ctx.session, (api) => api.instances()) };
}

/** A list from the Host, or the reason it couldn't be had. */
export async function choices(
  session: Session,
  list: (api: ApiClient) => Promise<{ id: number; name: string }[]>,
): Promise<Choices> {
  try {
    return { items: await session.call(list), error: null };
  } catch (e) {
    return { items: [], error: e instanceof Error ? e.message : String(e) };
  }
}
