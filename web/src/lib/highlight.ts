// A search hit's text split into runs at the letters the Host matched, for
// showing them bold. The Host does the matching; the browser only marks
// the positions it returns.

/** A run of text, matched or not. */
export type Run = { text: string; matched: boolean };

/**
 * Splits text into runs, marking the letters at positions: code point
 * indexes (as in Array.from(text)), the way the Host counts them.
 */
export function highlight(text: string, positions: readonly number[]): Run[] {
  const marked = new Set(positions);
  const runs: Run[] = [];
  Array.from(text).forEach((c, i) => {
    const matched = marked.has(i);
    const last = runs.at(-1);
    if (last && last.matched === matched) last.text += c;
    else runs.push({ text: c, matched });
  });
  return runs;
}
