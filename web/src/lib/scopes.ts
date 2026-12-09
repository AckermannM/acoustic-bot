// The Companion App Scopes as the web UI offers them, in the PRD's order.
import type { Scope } from "./api";

export const scopeLabels: { scope: Scope; label: string }[] = [
  { scope: "sounds:read", label: "List the Sounds" },
  { scope: "sounds:play", label: "Play and stop Sounds" },
  { scope: "playback:read", label: "See the Instances, what plays and the Queue" },
  { scope: "playback:control", label: "Pause, skip, seek, set volume and queue Tracks" },
];
