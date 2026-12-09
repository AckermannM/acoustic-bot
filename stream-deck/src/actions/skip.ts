// The Skip key: plays what comes next where the User is, or on a pinned
// Instance.
import type { KeyAction } from "../key-action";
import type { Live } from "../live";
import { pluginUuid } from "../plugin-uuid";
import { target, targetInspector, targetSettings, type TargetSettings } from "./target";

export const skipAction = `${pluginUuid}.skip`;

export function skip(live: Live): KeyAction<TargetSettings> {
  return {
    uuid: skipAction,
    settings: targetSettings,
    title: () => "",
    async press({ settings, session }) {
      const id = settings.instance ?? (await target(session, live, null, "control")).id;
      live.update(await session.call((api) => api.next(id)));
    },
    inspector: targetInspector,
  };
}
