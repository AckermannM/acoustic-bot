// Selecting folders and Tracks in the Library table (selection.ts).
import { describe, expect, it } from "vitest";
import type { Folder, Track } from "$lib/api";
import { itemKey, prune, rowItem, split, undoMoves, type Item } from "./selection";
import type { Row } from "./sort";

const folder = (id: number, parentId: number | null = null): Folder => ({ id, name: `f${id}`, parentId, createdBy: null });
const track = (id: number, folderId: number | null = null): Track => ({ id, title: `t${id}`, folderId }) as Track;
const f = (id: number, parent: number | null = null): Item => ({ kind: "folder", id, parent });
const t = (id: number, folder: number | null = null): Item => ({ kind: "track", id, folder });
const keys = (items: Item[]) => items.map(itemKey);

describe("rowItem", () => {
  it("remembers where a row's folder or Track is", () => {
    const rows: Row[] = [{ kind: "folder", folder: folder(1, 7) }, { kind: "track", track: track(2, 7) }];
    expect(rows.map(rowItem)).toEqual([f(1, 7), t(2, 7)]);
  });
});

describe("split", () => {
  it("lists folder and Track IDs apart, for the Host", () => {
    expect(split([f(1), t(2), f(3), t(4)])).toEqual({ folderIds: [1, 3], trackIds: [2, 4] });
  });
});

describe("prune", () => {
  it("drops folders that are gone", () => {
    expect(keys(prune([f(1), f(2)], { folders: [folder(1)], seen: [] }))).toEqual(["f1"]);
  });

  it("drops a Track missing from its own folder's fresh listing, or whose folder is gone", () => {
    const kept = prune([t(1, 5), t(2, 5), t(3, 6), t(4, 9)], {
      folders: [folder(5), folder(6)],
      listed: { folder: 5, tracks: [track(1, 5)] },
      seen: [],
    });
    expect(keys(kept)).toEqual(["t1", "t3"]);
  });

  it("follows a Track seen in another folder than remembered", () => {
    const kept = prune([t(1, 5)], { folders: [folder(5)], listed: { folder: 5, tracks: [] }, seen: [track(1, null)] });
    expect(kept).toEqual([t(1, null)]);
  });
});

describe("undoMoves", () => {
  it("groups moved items by the folder each came from", () => {
    const groups = undoMoves({
      folders: [{ id: 1, from: null }, { id: 2, from: 9 }],
      tracks: [{ id: 3, from: 9 }, { id: 4, from: null }],
      stations: [{ id: 5, from: 9 }],
    });
    expect(groups).toEqual([
      { target: null, folderIds: [1], trackIds: [4], stationIds: [] },
      { target: 9, folderIds: [2], trackIds: [3], stationIds: [5] },
    ]);
  });
});
