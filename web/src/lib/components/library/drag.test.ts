// Dragging rows of the Library table onto folders (drag.ts).
import { describe, expect, it } from "vitest";
import { carried, dragLabel, refusal } from "./drag";
import type { Item } from "./selection";

const f = (id: number, parent: number | null = null): Item => ({ kind: "folder", id, parent });
const t = (id: number, folder: number | null = null): Item => ({ kind: "track", id, folder });

// The tree: 1 holds 2, which holds 3; 4 is at the top too.
const parents = new Map<number, number | null>([
  [1, null],
  [2, 1],
  [3, 2],
  [4, null],
]);
const parentOf = (id: number) => parents.get(id);

describe("refusal", () => {
  it("takes items into another folder or the top", () => {
    expect(refusal([t(9, 1), f(2, 1)], 4, parentOf)).toBeNull();
    expect(refusal([t(9, 1)], null, parentOf)).toBeNull();
  });

  it("refuses a folder into itself", () => {
    expect(refusal([f(2, 1)], 2, parentOf)).toBe("inside");
  });

  it("refuses a folder into its own subfolder, however deep", () => {
    expect(refusal([t(9, 4), f(1)], 3, parentOf)).toBe("inside");
  });

  it("refuses when everything is already there", () => {
    expect(refusal([t(9, 1), f(2, 1)], 1, parentOf)).toBe("here");
    expect(refusal([t(9, null)], null, parentOf)).toBe("here");
  });
});

describe("carried", () => {
  const selection = new Map([
    ["f2", f(2, 1)],
    ["t9", t(9, 1)],
  ]);

  it("carries the whole selection when a selected row is dragged", () => {
    expect(carried(t(9, 1), selection)).toEqual([f(2, 1), t(9, 1)]);
  });

  it("carries only the row when it isn't selected, or nothing is being selected", () => {
    expect(carried(t(8, 1), selection)).toEqual([t(8, 1)]);
    expect(carried(f(2, 1), null)).toEqual([f(2, 1)]);
  });
});

describe("dragLabel", () => {
  it("names one item, and counts several", () => {
    expect(dragLabel(1, "Song")).toBe("Song");
    expect(dragLabel(3, "Song")).toBe("3 items");
  });
});
