// The URL ↔ view-state mapping of the web UI (router.ts).
import { describe, expect, it } from "vitest";
import { format, parse, step, type Route, type Sort } from "./router";

const byName: Sort = { column: "name", desc: false };

const library = (
  folder: number | null = null,
  query = "",
  instance: number | null = null,
  sort: Sort = byName,
): Route => ({
  view: { page: "library", folder, query, sort },
  instance,
});

describe("parse", () => {
  it("reads the Instance page from / and /instances/{id}", () => {
    expect(parse("/")).toStrictEqual({ view: { page: "instance" }, instance: null });
    expect(parse("/instances/7")).toStrictEqual({ view: { page: "instance" }, instance: 7 });
  });

  it("reads the Library, its folders and a search", () => {
    expect(parse("/library")).toStrictEqual(library());
    expect(parse("/library/folders/12")).toStrictEqual(library(12));
    expect(parse("/library?q=black+dog")).toStrictEqual(library(null, "black dog"));
    expect(parse("/library/folders/3?q=led%20zep&instance=2")).toStrictEqual(library(3, "led zep", 2));
  });

  it("reads the Library's sort, A–Z by name without one", () => {
    expect(parse("/library?sort=length&desc")).toStrictEqual(library(null, "", null, { column: "length", desc: true }));
    expect(parse("/library/folders/3?sort=plays")).toStrictEqual(library(3, "", null, { column: "plays", desc: false }));
    expect(parse("/library?sort=name&desc")).toStrictEqual(library(null, "", null, { column: "name", desc: true }));
    expect(parse("/library?q=zep&sort=artist")).toStrictEqual(library(null, "zep", null, { column: "artist", desc: false }));
  });

  it("drops a sort it doesn't know", () => {
    expect(parse("/library?sort=colour")).toStrictEqual(library());
    expect(parse("/library?sort=colour&desc")).toStrictEqual(library());
  });

  it("reads the Playlists and an open Playlist", () => {
    expect(parse("/playlists")).toStrictEqual({ view: { page: "playlists", playlist: null }, instance: null });
    expect(parse("/playlists/6?instance=2")).toStrictEqual({ view: { page: "playlists", playlist: 6 }, instance: 2 });
  });

  it("reads the other pages, with ?instance= anywhere", () => {
    for (const page of ["queue", "sounds", "users", "roles", "activity", "settings", "egresses", "import", "account", "voice", "apps", "about"] as const) {
      expect(parse(`/${page}`)).toStrictEqual({ view: { page }, instance: null });
    }
    expect(parse("/users?instance=4")).toStrictEqual({ view: { page: "users" }, instance: 4 });
  });

  it("reads the pair page with the code an app links to", () => {
    expect(parse("/pair?code=BCDF-GHJK")).toStrictEqual({ view: { page: "pair", code: "BCDF-GHJK" }, instance: null });
    expect(parse("/pair")).toStrictEqual({ view: { page: "pair", code: "" }, instance: null });
  });

  it("tolerates a trailing slash", () => {
    expect(parse("/library/")).toStrictEqual(library());
    expect(parse("/library/folders/5/")).toStrictEqual(library(5));
  });

  it("ignores ?q= outside the Library", () => {
    expect(parse("/roles?q=x")).toStrictEqual({ view: { page: "roles" }, instance: null });
  });

  it("drops a bad ?instance= but keeps the page", () => {
    for (const bad of ["abc", "0", "-1", "1.5", "", "07", "1e3"]) {
      expect(parse(`/library?instance=${bad}`), bad).toStrictEqual(library());
    }
  });

  it("answers Not found for unknown paths and bad IDs in the path", () => {
    for (const path of [
      "/nope",
      "/library/folders",
      "/library/folders/abc",
      "/library/folders/0",
      "/library/folders/-3",
      "/library/folders/1/2",
      "/instances",
      "/instances/x",
      "/instances/9007199254740993",
      "/users/1",
      "/playlists/x",
      "/playlists/1/2",
    ]) {
      expect(parse(path), path).toStrictEqual({ view: { page: "notFound", path }, instance: null });
    }
  });

  it("keeps ?instance= on Not found", () => {
    expect(parse("/nope?instance=3")).toStrictEqual({ view: { page: "notFound", path: "/nope" }, instance: 3 });
  });
});

describe("format", () => {
  it("writes each view as its path", () => {
    expect(format({ view: { page: "instance" }, instance: null })).toBe("/");
    expect(format({ view: { page: "instance" }, instance: 7 })).toBe("/instances/7");
    expect(format(library())).toBe("/library");
    expect(format(library(12))).toBe("/library/folders/12");
    expect(format({ view: { page: "voice" }, instance: null })).toBe("/voice");
    expect(format({ view: { page: "egresses" }, instance: null })).toBe("/egresses");
    expect(format({ view: { page: "sounds" }, instance: 2 })).toBe("/sounds?instance=2");
    expect(format({ view: { page: "queue" }, instance: 3 })).toBe("/queue?instance=3");
    expect(format({ view: { page: "playlists", playlist: null }, instance: null })).toBe("/playlists");
    expect(format({ view: { page: "playlists", playlist: 6 }, instance: null })).toBe("/playlists/6");
    expect(format({ view: { page: "pair", code: "BCDF-GHJK" }, instance: null })).toBe("/pair?code=BCDF-GHJK");
    expect(format({ view: { page: "pair", code: "" }, instance: null })).toBe("/pair");
  });

  it("adds the search and the picked Instance as parameters", () => {
    expect(format(library(null, "black dog"))).toBe("/library?q=black+dog");
    expect(format(library(3, "zep", 2))).toBe("/library/folders/3?q=zep&instance=2");
    expect(format({ view: { page: "account" }, instance: 5 })).toBe("/account?instance=5");
  });

  it("adds the sort unless it is A–Z by name", () => {
    expect(format(library(null, "", null, { column: "length", desc: true }))).toBe("/library?sort=length&desc");
    expect(format(library(3, "zep", 2, { column: "album", desc: false }))).toBe("/library/folders/3?q=zep&sort=album&instance=2");
    expect(format(library(null, "", null, { column: "name", desc: true }))).toBe("/library?sort=name&desc");
    expect(format(library(null, "", null, byName))).toBe("/library");
  });

  it("keeps the path of a Not found page", () => {
    expect(format({ view: { page: "notFound", path: "/nope" }, instance: 1 })).toBe("/nope?instance=1");
  });

  it("round-trips every kind of route", () => {
    const routes: Route[] = [
      { view: { page: "instance" }, instance: null },
      { view: { page: "instance" }, instance: 3 },
      library(),
      library(9),
      library(null, "  spaces & ünïcode?/#  "),
      library(4, "q", 8),
      library(4, "desc", 8, { column: "plays", desc: true }),
      library(null, "", null, { column: "added", desc: false }),
      { view: { page: "users" }, instance: null },
      { view: { page: "roles" }, instance: 2 },
      { view: { page: "playlists", playlist: 5 }, instance: 1 },
      { view: { page: "notFound", path: "/what/ever" }, instance: null },
    ];
    for (const r of routes) expect(parse(format(r)), format(r)).toStrictEqual(r);
  });
});

describe("step", () => {
  const at = library(3, "", 1);
  const visited = { route: at, typing: false };
  const typing = (query: string) => ({ route: library(3, query, 1), typing: true });

  it("adds a history entry for a new page or folder", () => {
    for (const next of [{ view: { page: "users" as const }, instance: 1 }, library(4, "", 1), library(null, "", 1)]) {
      expect(step(visited, next, "visit")).toStrictEqual({ history: "push", entry: { route: next, typing: false } });
    }
  });

  it("gives a search an entry of its own from its first keystroke, so Back before the commit returns to the place searched from", () => {
    expect(step(visited, library(3, "d", 1), "type")).toStrictEqual({ history: "push", entry: typing("d") });
  });

  it("replaces the URL for each further keystroke of a search", () => {
    expect(step(typing("d"), library(3, "do", 1), "type")).toStrictEqual({ history: "replace", entry: typing("do") });
    expect(step(typing("do"), library(3, "", 1), "type")).toStrictEqual({ history: "replace", entry: typing("") });
  });

  it("commits a search in its own entry, so the next keystrokes start another", () => {
    const committed = { route: library(3, "dog", 1), typing: false };
    expect(step(typing("dog"), library(3, "dog", 1), "visit")).toStrictEqual({ history: "none", entry: committed });
    expect(step(committed, library(3, "dogs", 1), "type")).toStrictEqual({
      history: "push",
      entry: { route: library(3, "dogs", 1), typing: true },
    });
  });

  it("adds a history entry for a search committed at once, with Enter", () => {
    expect(step(visited, library(3, "black dog", 1), "visit")).toStrictEqual({
      history: "push",
      entry: { route: library(3, "black dog", 1), typing: false },
    });
  });

  it("changes nothing for a route that is already shown, such as committing an unchanged search", () => {
    for (const change of ["visit", "type", "pick", "sort", "redirect"] as const) {
      expect(step(visited, library(3, "", 1), change), change).toStrictEqual({ history: "none", entry: visited });
    }
    expect(step(typing("dog"), library(3, "dog", 1), "type")).toStrictEqual({ history: "none", entry: typing("dog") });
  });

  it("replaces the URL when an Instance is picked, the Library is sorted or a dead link is redirected", () => {
    expect(step(visited, library(3, "", 2), "pick")).toStrictEqual({ history: "replace", entry: { route: library(3, "", 2), typing: false } });
    const sorted = library(3, "", 1, { column: "length", desc: false });
    expect(step(visited, sorted, "sort")).toStrictEqual({ history: "replace", entry: { route: sorted, typing: false } });
    expect(step({ route: library(99, "", 1), typing: false }, library(null, "", 1), "redirect")).toStrictEqual({
      history: "replace",
      entry: { route: library(null, "", 1), typing: false },
    });
  });

  it("keeps typing into the same entry across a sort or a pick", () => {
    const sorted = library(3, "do", 1, { column: "length", desc: false });
    expect(step(typing("do"), sorted, "sort")).toStrictEqual({ history: "replace", entry: { route: sorted, typing: true } });
  });
});
