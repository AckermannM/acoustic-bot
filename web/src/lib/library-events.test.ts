// Which Library changes a Library view follows (library-events.ts).
import { describe, expect, it } from "vitest";
import { combine, touches } from "./library-events";

describe("touches", () => {
  it("is true for a change in the open folder", () => {
    expect(touches([4, 9], 9, [])).toBe(true);
    expect(touches([null], null, [])).toBe(true);
  });

  it("is true for a change to a folder the open one is in, whose name its path shows", () => {
    expect(touches([null, 2], 7, [2, 5])).toBe(true);
  });

  it("is false for changes elsewhere", () => {
    expect(touches([3], 7, [2, 5])).toBe(false);
    expect(touches([null], 7, [2])).toBe(false);
    expect(touches([7], null, [])).toBe(false);
  });

  it("is true when changes may have been missed", () => {
    expect(touches("all", 7, [2])).toBe(true);
  });
});

describe("combine", () => {
  it("gathers the folders of changes heard together", () => {
    expect(combine([1], [null, 2])).toStrictEqual([1, null, 2]);
  });

  it("keeps changes that may have been missed", () => {
    expect(combine("all", [1])).toBe("all");
    expect(combine([1], "all")).toBe("all");
  });
});
