// How the activity log says what someone did. Pure, so it is tested on its
// own. The actions are internal/activity's.

/** What each action did, with {s} standing for its subject. */
const phrases: Record<string, string> = {
  "session.signed_in": "signed in",
  "track.added": "added the Track {s}",
  "track.edited": "edited the Track {s}",
  "track.deleted": "deleted the Track {s}",
  "station.added": "added the Station {s}",
  "station.edited": "edited the Station {s}",
  "station.deleted": "deleted the Station {s}",
  "sound.added": "added the Sound {s}",
  "sound.edited": "edited the Sound {s}",
  "sound.deleted": "deleted the Sound {s}",
  "folder.created": "created the folder {s}",
  "folder.edited": "edited the folder {s}",
  "folder.deleted": "deleted the folder {s}",
  "track.imported": "imported the Track {s} from SinusBot",
  "track.reimported": "updated the Track {s} from SinusBot",
  "folder.imported": "imported the folder {s} from SinusBot",
  "folder.reimported": "updated the folder {s} from SinusBot",
  "station.imported": "imported the Station {s} from SinusBot",
  "station.reimported": "updated the Station {s} from SinusBot",
  "sound.imported": "imported the Sound {s} from SinusBot",
  "sound.reimported": "updated the Sound {s} from SinusBot",
  "playlist.imported": "imported the Playlist {s} from SinusBot",
  "playlist.reimported": "updated the Playlist {s} from SinusBot",
  "library.moved": "moved {s}",
  "library.deleted": "deleted {s}",
  "playlist.created": "created the Playlist {s}",
  "playlist.edited": "edited the Playlist {s}",
  "playlist.deleted": "deleted the Playlist {s}",
  "queue.skipped": "skipped {s}",
  "queue.removed": "removed {s} from the Queue",
  "queue.cleared": "cleared {s} from the Queue",
  "role.created": "created the Role {s}",
  "role.edited": "edited the Role {s}",
  "role.deleted": "deleted the Role {s}",
  "grant.created": "granted {s}",
  "grant.deleted": "removed the Grant of {s}",
  "user.made_owner": "made {s} an Owner",
  "user.unmade_owner": "made {s} no longer an Owner",
  "egress.paired": "paired the Egress {s}",
  "egress.paused": "paused the Egress {s}",
  "egress.resumed": "resumed the Egress {s}",
  "egress.removed": "removed the Egress {s}",
  "egress.shared": "shared the Egress {s}",
  "egress.share_edited": "changed the quota of the Egress {s}",
  "egress.unshared": "stopped sharing the Egress {s}",
  "feature.turned_on": "turned on {s}",
  "feature.turned_off": "turned off {s}",
  "app.authorised": "authorised the app {s}",
  "app.revoked": "revoked the app {s}",
};

/**
 * What an entry says was done, after who did it: "skipped Band – Song on
 * Lounge". An action this UI doesn't know yet shows as it is.
 */
export function whatHappened(e: { action: string; subject: string; instance: string }): string {
  const phrase = phrases[e.action];
  let s = phrase ? phrase.replace("{s}", e.subject) : [e.action, e.subject].filter(Boolean).join(" ");
  if (e.instance) s += ` on ${e.instance}`;
  return s;
}
