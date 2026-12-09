// The Pause/Resume key: pauses the music where the User is, or on a pinned
// Instance, or resumes it when it is paused. It is a two-state key whose
// state follows the live paused state: 0 shows Pause (it plays), 1 shows
// Resume (it is paused). OpenDeck honours states too
// (docs/stream-deck/opendeck-findings.md), so the title stays the User's.
import type { KeyAction } from "../key-action";
import type { Live } from "../live";
import { pluginUuid } from "../plugin-uuid";
import { shownTarget, target, targetInspector, targetSettings, watchTarget, type TargetSettings } from "./target";

export const pauseResumeAction = `${pluginUuid}.pause-resume`;

export function pauseResume(live: Live): KeyAction<TargetSettings> {
  return {
    uuid: pauseResumeAction,
    settings: targetSettings,
    title: () => "",
    state: (settings) => (shownTarget(live, settings.instance)?.paused ? 1 : 0),
    watch: (settings) => watchTarget(live, settings.instance),
    async press({ settings, session }) {
      const now = await target(session, live, settings.instance, "control");
      live.update(await session.call((api) => (now.paused ? api.resume(now.id) : api.pause(now.id))));
    },
    inspector: targetInspector,
  };
}
