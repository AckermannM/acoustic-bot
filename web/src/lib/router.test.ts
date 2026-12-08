// The URL ↔ view-state mapping of the web UI (router.ts).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { format, historyMode, parse, type Route, type Sort } from "./router.ts";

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
    assert.deepEqual(parse("/"), { view: { page: "instance" }, instance: null });
    assert.deepEqual(parse("/instances/7"), { view: { page: "instance" }, instance: 7 });
  });

  it("reads the Library, its folders and a search", () => {
    assert.deepEqual(parse("/library"), library());
    assert.deepEqual(parse("/library/folders/12"), library(12));
    assert.deepEqual(parse("/library?q=black+dog"), library(null, "black dog"));
    assert.deepEqual(parse("/library/folders/3?q=led%20zep&instance=2"), library(3, "led zep", 2));
  });

  it("reads the Library's sort, A–Z by name without one", () => {
    assert.deepEqual(parse("/library?sort=length&desc"), library(null, "", null, { column: "length", desc: true }));
    assert.deepEqual(parse("/library/folders/3?sort=plays"), library(3, "", null, { column: "plays", desc: false }));
    assert.deepEqual(parse("/library?sort=name&desc"), library(null, "", null, { column: "name", desc: true }));
    assert.deepEqual(parse("/library?q=zep&sort=artist"), library(null, "zep", null, { column: "artist", desc: false }));
  });

  it("drops a sort it doesn't know", () => {
    assert.deepEqual(parse("/library?sort=colour"), library());
    assert.deepEqual(parse("/library?sort=colour&desc"), library());
  });

  it("reads the Playlists and an open Playlist", () => {
    assert.deepEqual(parse("/playlists"), { view: { page: "playlists", playlist: null }, instance: null });
    assert.deepEqual(parse("/playlists/6?instance=2"), { view: { page: "playlists", playlist: 6 }, instance: 2 });
  });

  it("reads the other pages, with ?instance= anywhere", () => {
    for (const page of ["users", "roles", "account", "voice"] as const) {
      assert.deepEqual(parse(`/${page}`), { view: { page }, instance: null });
    }
    assert.deepEqual(parse("/users?instance=4"), { view: { page: "users" }, instance: 4 });
  });

  it("tolerates a trailing slash", () => {
    assert.deepEqual(parse("/library/"), library());
    assert.deepEqual(parse("/library/folders/5/"), library(5));
  });

  it("ignores ?q= outside the Library", () => {
    assert.deepEqual(parse("/roles?q=x"), { view: { page: "roles" }, instance: null });
  });

  it("drops a bad ?instance= but keeps the page", () => {
    for (const bad of ["abc", "0", "-1", "1.5", "", "07", "1e3"]) {
      assert.deepEqual(parse(`/library?instance=${bad}`), library(), bad);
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
      assert.deepEqual(parse(path), { view: { page: "notFound", path }, instance: null }, path);
    }
  });

  it("keeps ?instance= on Not found", () => {
    assert.deepEqual(parse("/nope?instance=3"), { view: { page: "notFound", path: "/nope" }, instance: 3 });
  });
});

describe("format", () => {
  it("writes each view as its path", () => {
    assert.strictEqual(format({ view: { page: "instance" }, instance: null }), "/");
    assert.strictEqual(format({ view: { page: "instance" }, instance: 7 }), "/instances/7");
    assert.strictEqual(format(library()), "/library");
    assert.strictEqual(format(library(12)), "/library/folders/12");
    assert.strictEqual(format({ view: { page: "voice" }, instance: null }), "/voice");
    assert.strictEqual(format({ view: { page: "playlists", playlist: null }, instance: null }), "/playlists");
    assert.strictEqual(format({ view: { page: "playlists", playlist: 6 }, instance: null }), "/playlists/6");
  });

  it("adds the search and the picked Instance as parameters", () => {
    assert.strictEqual(format(library(null, "black dog")), "/library?q=black+dog");
    assert.strictEqual(format(library(3, "zep", 2)), "/library/folders/3?q=zep&instance=2");
    assert.strictEqual(format({ view: { page: "account" }, instance: 5 }), "/account?instance=5");
  });

  it("adds the sort unless it is A–Z by name", () => {
    assert.strictEqual(format(library(null, "", null, { column: "length", desc: true })), "/library?sort=length&desc");
    assert.strictEqual(format(library(3, "zep", 2, { column: "album", desc: false })), "/library/folders/3?q=zep&sort=album&instance=2");
    assert.strictEqual(format(library(null, "", null, { column: "name", desc: true })), "/library?sort=name&desc");
    assert.strictEqual(format(library(null, "", null, byName)), "/library");
  });

  it("keeps the path of a Not found page", () => {
    assert.strictEqual(format({ view: { page: "notFound", path: "/nope" }, instance: 1 }), "/nope?instance=1");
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
    for (const r of routes) assert.deepEqual(parse(format(r)), r, format(r));
  });
});

describe("historyMode", () => {
  const at = library(3, "", 1);

  it("adds a history entry for a new page or folder", () => {
    assert.strictEqual(historyMode(at, { view: { page: "users" }, instance: 1 }, "visit"), "push");
    assert.strictEqual(historyMode(at, library(4, "", 1), "visit"), "push");
    assert.strictEqual(historyMode(at, library(null, "", 1), "visit"), "push");
  });

  it("adds a history entry for a committed search", () => {
    assert.strictEqual(historyMode(at, library(3, "black dog", 1), "visit"), "push");
  });

  it("replaces the URL for each keystroke of a search", () => {
    assert.strictEqual(historyMode(at, library(3, "b", 1), "type"), "replace");
    assert.strictEqual(historyMode(library(3, "b", 1), library(3, "bl", 1), "type"), "replace");
  });

  it("replaces the URL when an Instance is picked", () => {
    assert.strictEqual(historyMode(at, library(3, "", 2), "pick"), "replace");
    assert.strictEqual(
      historyMode({ view: { page: "instance" }, instance: 1 }, { view: { page: "instance" }, instance: 2 }, "pick"),
      "replace",
    );
  });

  it("replaces the URL when the Library is sorted", () => {
    assert.strictEqual(historyMode(at, library(3, "", 1, { column: "length", desc: false }), "sort"), "replace");
  });

  it("replaces the URL when a dead link is redirected", () => {
    assert.strictEqual(historyMode(library(99, "", 1), library(null, "", 1), "redirect"), "replace");
  });

  it("adds no entry for a visit to where the User already is", () => {
    assert.strictEqual(historyMode(at, library(3, "", 1), "visit"), "replace");
  });
});
