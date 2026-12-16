// What the Queue page says of a Link job, and which job a request follows
// (link-jobs.ts).
import { describe, expect, it } from "vitest";
import type { LinkJob } from "./api";
import { offerText, phaseText, saveSummary, wholePlaylist, Follower } from "./link-jobs";

const job = (j: Partial<LinkJob>): LinkJob => ({
  id: 1,
  kind: "stream",
  link: "https://x/song",
  phase: "starting",
  ...j,
});

describe("phaseText", () => {
  it("says the link is read until something else is known", () => {
    expect(phaseText(null)).toBe("Reading the link…");
    expect(phaseText(job({ phase: "starting" }))).toBe("Reading the link…");
    expect(phaseText(job({ phase: "reading" }))).toBe("Reading the link…");
  });

  it("names the Egress waited for", () => {
    expect(phaseText(job({ phase: "waiting-for-egress", egress: "Home" }))).toBe("Waiting for Egress Home …");
  });

  it("names a playlist once read, with its item count", () => {
    expect(phaseText(job({ phase: "reading", playlist: "Chill", items: 87 }))).toBe(
      "Reading the playlist Chill (87 items)…",
    );
    expect(phaseText(job({ phase: "reading", playlist: "Chill", items: 1 }))).toBe(
      "Reading the playlist Chill (1 item)…",
    );
  });

  it("names the item fetched", () => {
    expect(phaseText(job({ phase: "fetching", item: "Song" }))).toBe("Fetching Song …");
    expect(phaseText(job({ phase: "fetching" }))).toBe("Fetching the first item…");
  });

  it("counts a save's items", () => {
    expect(phaseText(job({ phase: "saving", playlist: "Chill", saved: 12, total: 87 }))).toBe("Saving Chill: 12 of 87");
  });

  it("counts a save's failed items as done too", () => {
    expect(phaseText(job({ phase: "saving", playlist: "Chill", saved: 10, failed: 2, total: 87 }))).toBe(
      "Saving Chill: 12 of 87",
    );
  });
});

describe("saveSummary", () => {
  const ended = (j: Partial<LinkJob>) => job({ kind: "save", playlist: "Chill", total: 4, ...j });

  it("says what a save saved", () => {
    expect(saveSummary(ended({ phase: "done", saved: 4 }))).toEqual({
      tone: "success",
      text: "Saved the Playlist Chill to the Library",
    });
  });

  it("says what failed and what wasn't started, and why", () => {
    expect(
      saveSummary(ended({ phase: "done", saved: 1, failed: 1, stopped: 2, reason: "An Owner turned it off." })),
    ).toEqual({
      tone: "success",
      text: "Saved the Playlist Chill to the Library; 1 item couldn't be downloaded; 2 items weren't started. An Owner turned it off.",
    });
  });

  it("says why downloading links stopped it, even with nothing left unstarted", () => {
    expect(saveSummary(ended({ phase: "done", saved: 4, reason: "An Owner turned it off." }))).toEqual({
      tone: "success",
      text: "Saved the Playlist Chill to the Library. An Owner turned it off.",
    });
  });

  it("is an error when nothing was saved", () => {
    expect(saveSummary(ended({ phase: "done", saved: 0, failed: 4 }))).toEqual({
      tone: "error",
      text: "Nothing of Chill was saved; 4 items couldn't be downloaded",
    });
    expect(saveSummary(ended({ phase: "failed", error: "no Egress" }))).toEqual({
      tone: "error",
      text: "Can't save Chill: no Egress",
    });
  });

  it("says what a cancelled save kept", () => {
    expect(saveSummary(ended({ phase: "cancelled", saved: 2 }))).toEqual({
      tone: "info",
      text: "Stopped saving Chill: 2 items were saved",
    });
  });
});

describe("wholePlaylist", () => {
  it("asks to queue the rest of the playlist after Play or Queue", () => {
    expect(wholePlaylist("stream", "Song")).toEqual({
      title: "Song is part of a playlist",
      description: "Queue the rest of it?",
      action: "Queue playlist",
    });
  });

  it("asks to save the rest of the playlist after Play & save", () => {
    expect(wholePlaylist("save", "Song")).toEqual({
      title: "Song is part of a playlist",
      description: "Save the rest of it?",
      action: "Save playlist",
    });
  });

  it("names no URL", () => {
    expect(wholePlaylist("stream", "").title).toBe("This video is part of a playlist");
  });
});

describe("offerText", () => {
  const offer = { job: 1, kind: "stream" as const, link: "https://x/list", playlist: "Chill", items: 87, count: 87 };

  it("says all of a playlist will be queued when the cap allows", () => {
    expect(offerText(offer)).toBe("Chill has 87 items. All 87 will be queued. This may take a few minutes.");
  });

  it("says only the first will be queued when there are more", () => {
    expect(offerText({ ...offer, items: 250, count: 100 })).toBe(
      "Chill has 250 items. The first 100 will be queued. This may take a few minutes.",
    );
  });

  it("says the rest of a playlist will be queued when its video was left out", () => {
    expect(offerText({ ...offer, items: 3, count: 2, skipped: 1 })).toBe(
      "Chill has 3 items. The other 2 will be queued. This may take a few minutes.",
    );
    expect(offerText({ ...offer, items: 2, count: 1, skipped: 1 })).toBe(
      "Chill has 2 items. The other one will be queued. This may take a few minutes.",
    );
    expect(offerText({ ...offer, items: 250, count: 100, skipped: 1 })).toBe(
      "Chill has 250 items. The first 100 of the others will be queued. This may take a few minutes.",
    );
  });

  it("says a save's items will be saved to the Library and queued", () => {
    expect(offerText({ ...offer, kind: "save", items: 1, count: 1 })).toBe(
      "Chill has 1 item. It will be saved to the Library and queued. This may take a few minutes.",
    );
  });
});

describe("Follower", () => {
  it("follows the first running job of its kind for its link", () => {
    const f = new Follower("https://x/song", "stream");
    expect(f.hear(job({ id: 3, link: "https://x/other" }))).toBe(false);
    expect(f.hear(job({ id: 4, kind: "save" }))).toBe(false);
    expect(f.hear(job({ id: 5, phase: "done" }))).toBe(false);
    expect(f.hear(job({ id: 6 }))).toBe(true);
    expect(f.hear(job({ id: 7 }))).toBe(false);
    expect(f.hear(job({ id: 6, phase: "fetching", item: "Song" }))).toBe(true);
    expect(f.job).toMatchObject({ id: 6, phase: "fetching", item: "Song" });
  });

  it("follows a job by its ID once an offer names it", () => {
    const f = new Follower("https://x/list", "stream", new Set());
    expect(f.hear(job({ id: 6, link: "https://x/list", phase: "offered" }))).toBe(false);
    f.follow(6);
    expect(f.hear(job({ id: 7, link: "https://x/list" }))).toBe(false);
    expect(f.hear(job({ id: 6, link: "https://x/list", phase: "fetching", item: "One" }))).toBe(true);
    expect(f.job).toMatchObject({ id: 6, phase: "fetching" });
  });

  it("keeps to the job it found, by its ID", () => {
    const f = new Follower("https://x/song", "stream", new Set());
    expect(f.hear(job({ id: 6 }))).toBe(true);
    expect(f.hear(job({ id: 6, link: "https://x/other" }))).toBe(true);
    expect(f.hear(job({ id: 9 }))).toBe(false);
  });

  it("leaves jobs other followers follow alone", () => {
    const taken = new Set<number>();
    const a = new Follower("https://x/song", "stream", taken);
    const b = new Follower("https://x/song", "stream", taken);
    expect(a.hear(job({ id: 6 }))).toBe(true);
    expect(b.hear(job({ id: 6 }))).toBe(false);
    expect(b.hear(job({ id: 8 }))).toBe(true);
    a.stop();
    expect(taken.has(6)).toBe(false);
  });
});
