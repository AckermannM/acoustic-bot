// The Library table's row order (sort.ts).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import type { Folder, Track } from "$lib/api";
import { sortRows, type Row } from "./sort.ts";

const folder = (id: number, name: string): Folder => ({ id, name, parentId: null, createdBy: null });
const track = (id: number, title: string): Track =>
  ({ id, title, artist: "", album: "", durationMs: 0, playCount: 0, addedBy: null }) as Track;

const names = (rows: Row[]) => rows.map((r) => (r.kind === "folder" ? `folder ${r.folder.name}` : r.track.title));

describe("sortRows", () => {
  it("puts folders above Tracks, each A–Z in natural order", () => {
    const rows = sortRows([folder(1, "b"), folder(2, "A")], [track(1, "Track 10"), track(2, "Track 2")], { column: "name", desc: false });
    assert.deepEqual(names(rows), ["folder A", "folder b", "Track 2", "Track 10"]);
  });

  it("keeps a search's folders and Tracks best first while sorted A–Z by name", () => {
    const rows = sortRows([folder(1, "Zeppelin"), folder(2, "Abba")], [track(1, "Zebra"), track(2, "Apple")], { column: "name", desc: false }, true);
    assert.deepEqual(names(rows), ["folder Zeppelin", "folder Abba", "Zebra", "Apple"]);
  });

  it("sorts a search's results by any other column, folders still on top", () => {
    const rows = sortRows([folder(1, "Zeppelin"), folder(2, "Abba")], [track(1, "Zebra"), track(2, "Apple")], { column: "name", desc: true }, true);
    assert.deepEqual(names(rows), ["folder Zeppelin", "folder Abba", "Zebra", "Apple"]);
  });
});
