import { describe, expect, it } from "vitest";
import { whatHappened } from "./activity";

const entry = (action: string, subject = "", instance = "") => ({ action, subject, instance });

describe("whatHappened", () => {
  it("says what was done to what", () => {
    expect(whatHappened(entry("session.signed_in"))).toBe("signed in");
    expect(whatHappened(entry("track.added", "Band – Song"))).toBe("added the Track Band – Song");
    expect(whatHappened(entry("library.deleted", "Old, c (1 folder, 1 Track)"))).toBe(
      "deleted Old, c (1 folder, 1 Track)",
    );
    expect(whatHappened(entry("station.added", "Jazz FM"))).toBe("added the Station Jazz FM");
    expect(whatHappened(entry("grant.created", "Curator to bob"))).toBe("granted Curator to bob");
    expect(whatHappened(entry("user.made_owner", "bob"))).toBe("made bob an Owner");
  });

  it("says what was done to an Egress", () => {
    expect(whatHappened(entry("egress.paired", "Home"))).toBe("paired the Egress Home");
    expect(whatHappened(entry("egress.paused", "Home"))).toBe("paused the Egress Home");
    expect(whatHappened(entry("egress.resumed", "Home"))).toBe("resumed the Egress Home");
    expect(whatHappened(entry("egress.removed", "Home"))).toBe("removed the Egress Home");
    expect(whatHappened(entry("egress.shared", "Home with bob"))).toBe("shared the Egress Home with bob");
    expect(whatHappened(entry("egress.share_edited", "Home with bob"))).toBe(
      "changed the quota of the Egress Home with bob",
    );
    expect(whatHappened(entry("egress.unshared", "Home with bob"))).toBe("stopped sharing the Egress Home with bob");
  });

  it("says which Feature switch was turned off or on", () => {
    expect(whatHappened(entry("feature.turned_off", "password reset by email"))).toBe(
      "turned off password reset by email",
    );
    expect(whatHappened(entry("feature.turned_on", "password reset by email"))).toBe(
      "turned on password reset by email",
    );
  });

  it("says what came from SinusBot", () => {
    expect(whatHappened(entry("track.imported", "Band – Song"))).toBe("imported the Track Band – Song from SinusBot");
    expect(whatHappened(entry("track.reimported", "Band – Song"))).toBe(
      "updated the Track Band – Song from SinusBot",
    );
    expect(whatHappened(entry("folder.imported", "Rock"))).toBe("imported the folder Rock from SinusBot");
    expect(whatHappened(entry("folder.reimported", "Rock"))).toBe("updated the folder Rock from SinusBot");
    expect(whatHappened(entry("station.imported", "Radio"))).toBe("imported the Station Radio from SinusBot");
    expect(whatHappened(entry("station.reimported", "Radio"))).toBe("updated the Station Radio from SinusBot");
    expect(whatHappened(entry("sound.imported", "Airhorn"))).toBe("imported the Sound Airhorn from SinusBot");
    expect(whatHappened(entry("sound.reimported", "Airhorn"))).toBe("updated the Sound Airhorn from SinusBot");
    expect(whatHappened(entry("playlist.imported", "Mix"))).toBe("imported the Playlist Mix from SinusBot");
    expect(whatHappened(entry("playlist.reimported", "Mix"))).toBe("updated the Playlist Mix from SinusBot");
  });

  it("says who added, edited and deleted a Sound", () => {
    expect(whatHappened(entry("sound.added", "Airhorn"))).toBe("added the Sound Airhorn");
    expect(whatHappened(entry("sound.edited", "Airhorn"))).toBe("edited the Sound Airhorn");
    expect(whatHappened(entry("sound.deleted", "Airhorn"))).toBe("deleted the Sound Airhorn");
  });

  it("names the Instance it was done on", () => {
    expect(whatHappened(entry("queue.skipped", "Band – Song", "Lounge"))).toBe("skipped Band – Song on Lounge");
    expect(whatHappened(entry("queue.cleared", "3 items", "Lounge"))).toBe("cleared 3 items from the Queue on Lounge");
  });

  it("shows an action it doesn't know as it is", () => {
    expect(whatHappened(entry("podcast.added", "Radio 1"))).toBe("podcast.added Radio 1");
  });
});
