// Dragging rows of the Library table onto folders: what a drag carries
// and which folders can take it.
import { itemKey, type Item } from "./selection";

/** Why a folder can't take a drop: a folder into itself or below it, or all already there. */
export type Refusal = "inside" | "here";

/**
 * Why target (null for the top) can't take items, or null if it can.
 * parentOf gives a folder's parent, undefined for one not known.
 */
export function refusal(
  items: Item[],
  target: number | null,
  parentOf: (id: number) => number | null | undefined,
): Refusal | null {
  const dragged = new Set(items.filter((it) => it.kind === "folder").map((it) => it.id));
  const seen = new Set<number>();
  for (let at: number | null | undefined = target; at != null && !seen.has(at); at = parentOf(at)) {
    if (dragged.has(at)) return "inside";
    seen.add(at);
  }
  const here = (it: Item) => (it.kind === "folder" ? it.parent : it.folder) === target;
  return items.every(here) ? "here" : null;
}

/**
 * What dragging item's row carries: the whole selection when the row is
 * selected, or else just the row.
 */
export function carried(item: Item, selection: ReadonlyMap<string, Item> | null): Item[] {
  return selection?.has(itemKey(item)) ? [...selection.values()] : [item];
}

/** What the drag shows under the pointer: the one item's name, or how many. */
export const dragLabel = (count: number, name: string) => (count === 1 ? name : `${count} items`);
