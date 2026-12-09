// The Now playing key: its title shows "Artist – Title" (or the title alone)
// of what plays where the User is, or on a pinned Instance, and follows it
// live. Nothing playing, or nowhere to look, shows no title. A press looks
// again, and says why when it can't.
import type { InstanceStatus } from "../api";
import type { KeyAction } from "../key-action";
import type { Live } from "../live";
import { pluginUuid } from "../plugin-uuid";
import { shownTarget, target, targetInspector, targetSettings, watchTarget, type TargetSettings } from "./target";

export const nowPlayingAction = `${pluginUuid}.now-playing`;

/** "Artist – Title", as the Host names a Track in chat, or the title alone. */
export function nowPlayingTitle(status: InstanceStatus | null | undefined): string {
  const p = status?.playing;
  if (!p) return "";
  return p.artist ? `${p.artist} – ${p.title}` : p.title;
}

export function nowPlaying(live: Live): KeyAction<TargetSettings> {
  return {
    uuid: nowPlayingAction,
    settings: targetSettings,
    title: (settings) => nowPlayingTitle(shownTarget(live, settings.instance)),
    watch: (settings) => watchTarget(live, settings.instance),
    async press({ settings, session }) {
      await target(session, live, settings.instance, "read");
    },
    inspector: targetInspector,
  };
}
