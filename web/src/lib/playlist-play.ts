import type { Instance, Playlist } from "$lib/api";

/**
 * Whether a Playlist can be played from the start on the Instance picked
 * in the sidebar ("Play on ‹Instance›"): the User needs Control there, it
 * must be connected, and the Playlist must have Tracks.
 */
export function mayPlayPlaylist(
  instance: (Pick<Instance, "permissions"> & { status: Pick<Instance["status"], "state"> }) | null | undefined,
  playlist: Pick<Playlist, "length">,
): boolean {
  return (
    !!instance &&
    instance.permissions.includes("playback.control") &&
    instance.status.state === "connected" &&
    playlist.length > 0
  );
}
