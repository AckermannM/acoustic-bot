// Splitting a search hit's text at the letters the Host matched (highlight.ts).
import { describe, expect, it } from "vitest";
import { highlight } from "./highlight";

describe("highlight", () => {
  it("marks the matched letters, joining neighbours into one run", () => {
    expect(highlight("Black Dog", [0, 1, 6])).toStrictEqual([
      { text: "Bl", matched: true },
      { text: "ack ", matched: false },
      { text: "D", matched: true },
      { text: "og", matched: false },
    ]);
  });

  it("leaves text with no matches whole", () => {
    expect(highlight("Kashmir", [])).toStrictEqual([{ text: "Kashmir", matched: false }]);
    expect(highlight("", [])).toStrictEqual([]);
  });

  it("counts positions in code points, not UTF-16 units", () => {
    // 🎸 is two UTF-16 units but one code point: position 1 is "R".
    expect(highlight("🎸Rock", [0, 1])).toStrictEqual([
      { text: "🎸R", matched: true },
      { text: "ock", matched: false },
    ]);
  });

  it("ignores positions past the end and repeats, in any order", () => {
    expect(highlight("abc", [9, 2, 2])).toStrictEqual([
      { text: "ab", matched: false },
      { text: "c", matched: true },
    ]);
  });
});
