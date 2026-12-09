// The Stop Sounds key: stops the Sound that plays where the User is, or on a
// pinned Instance, whoever started it.
import type { KeyAction } from "../key-action";
import { pluginUuid } from "../plugin-uuid";
import { targetInspector, targetSettings, type TargetSettings } from "./target";

export const stopSoundsAction = `${pluginUuid}.stop-sounds`;

export const stopSounds: KeyAction<TargetSettings> = {
  uuid: stopSoundsAction,
  settings: targetSettings,
  title: () => "",
  async press({ settings, session }) {
    // The Host finds "where I am" itself here.
    await session.call((api) => api.stopSound(settings.instance));
  },
  inspector: targetInspector,
};
