// The Volume + and Volume − keys: turn the volume where the User is, or on a
// pinned Instance, up or down by the key's step (default 10), stopping at 0
// and 100.
import type { KeyAction } from "../key-action";
import type { Live } from "../live";
import { pluginUuid } from "../plugin-uuid";
import type { JsonObject } from "../streamdeck";
import { target, targetInspector, targetSettings, type TargetSettings } from "./target";

export const volumeUpAction = `${pluginUuid}.volume-up`;
export const volumeDownAction = `${pluginUuid}.volume-down`;

export const defaultVolumeStep = 10;

export type VolumeSettings = TargetSettings & {
  /** Percentage points per press, 1 to 100. */
  step: number;
};

function volumeSettings(stored: JsonObject): VolumeSettings {
  const step = typeof stored.step === "number" && Number.isFinite(stored.step) ? Math.round(stored.step) : defaultVolumeStep;
  return { ...targetSettings(stored), step: Math.min(100, Math.max(1, step)) };
}

function volume(live: Live, uuid: string, sign: 1 | -1): KeyAction<VolumeSettings> {
  return {
    uuid,
    settings: volumeSettings,
    title: () => "",
    async press({ settings, session }) {
      const now = await target(session, live, settings.instance, "control");
      const to = Math.min(100, Math.max(0, now.volume + sign * settings.step));
      live.update(await session.call((api) => api.setVolume(now.id, to)));
    },
    inspector: targetInspector,
  };
}

export const volumeUp = (live: Live) => volume(live, volumeUpAction, 1);
export const volumeDown = (live: Live) => volume(live, volumeDownAction, -1);
