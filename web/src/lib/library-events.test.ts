// Which Library changes a Library view follows (library-events.ts).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { combine, touches } from "./library-events.ts";

describe("touches", () => {
  it("is true for a change in the open folder", () => {
    assert.equal(touches([4, 9], 9, []), true);
    assert.equal(touches([null], null, []), true);
  });

  it("is true for a change to a folder the open one is in, whose name its path shows", () => {
    assert.equal(touches([null, 2], 7, [2, 5]), true);
  });

  it("is false for changes elsewhere", () => {
    assert.equal(touches([3], 7, [2, 5]), false);
    assert.equal(touches([null], 7, [2]), false);
    assert.equal(touches([7], null, []), false);
  });

  it("is true when changes may have been missed", () => {
    assert.equal(touches("all", 7, [2]), true);
  });
});

describe("combine", () => {
  it("gathers the folders of changes heard together", () => {
    assert.deepEqual(combine([1], [null, 2]), [1, null, 2]);
  });

  it("keeps changes that may have been missed", () => {
    assert.equal(combine("all", [1]), "all");
    assert.equal(combine([1], "all"), "all");
  });
});
