// Splitting a search hit's text at the letters the Host matched (highlight.ts).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { highlight } from "./highlight.ts";

describe("highlight", () => {
  it("marks the matched letters, joining neighbours into one run", () => {
    assert.deepEqual(highlight("Black Dog", [0, 1, 6]), [
      { text: "Bl", matched: true },
      { text: "ack ", matched: false },
      { text: "D", matched: true },
      { text: "og", matched: false },
    ]);
  });

  it("leaves text with no matches whole", () => {
    assert.deepEqual(highlight("Kashmir", []), [{ text: "Kashmir", matched: false }]);
    assert.deepEqual(highlight("", []), []);
  });

  it("counts positions in code points, not UTF-16 units", () => {
    // 🎸 is two UTF-16 units but one code point: position 1 is "R".
    assert.deepEqual(highlight("🎸Rock", [0, 1]), [
      { text: "🎸R", matched: true },
      { text: "ock", matched: false },
    ]);
  });

  it("ignores positions past the end and repeats, in any order", () => {
    assert.deepEqual(highlight("abc", [9, 2, 2]), [
      { text: "ab", matched: false },
      { text: "c", matched: true },
    ]);
  });
});
