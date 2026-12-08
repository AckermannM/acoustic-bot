// Dragging rows of the Library table onto folder rows, breadcrumb segments
// and the Up button, which moves them there. A drag of rows carries its own
// data type and never "Files", so the page's drop-to-upload leaves it alone,
// and these drop targets leave file drags alone.
import { carried, dragLabel, refusal } from "./drag";
import { split, type Item, type Move } from "./selection";

/** The data type that marks a drag of Library rows. */
export const rowDragType = "application/x-acoustic-bot-items";

/** How a drop target looks while rows are dragged over it: highlighted, or refusing. */
export const dropClass =
  "data-[drop=ok]:bg-primary/10 data-[drop=ok]:ring-2 data-[drop=ok]:ring-primary data-[drop=no]:cursor-no-drop data-[drop=no]:ring-2 data-[drop=no]:ring-destructive";

export class RowDrag {
  /** What is being dragged, while a drag of rows is under way. */
  items = $state<Item[] | null>(null);
  /** The drop target under the pointer, and whether it takes the drop. */
  over = $state<{ where: string; ok: boolean } | null>(null);

  constructor(
    /** A folder's parent, null for the top, undefined for one not known. */
    private parentOf: (id: number) => number | null | undefined,
    private onMove: (m: Move) => void,
  ) {}

  /**
   * Starts dragging item's row: the whole selection if the row is in it.
   * name is the row's, shown when it goes alone.
   */
  start(e: DragEvent, item: Item, name: string, selection: ReadonlyMap<string, Item> | null) {
    const dt = e.dataTransfer;
    if (!dt) return;
    const items = carried(item, selection);
    this.items = items;
    this.over = null;
    dt.effectAllowed = "move";
    dt.setData(rowDragType, JSON.stringify(split(items)));
    // A label by the pointer says what the drag carries.
    const label = document.createElement("div");
    label.textContent = dragLabel(items.length, name);
    label.className =
      "fixed -top-96 left-0 max-w-72 truncate rounded-md bg-primary px-3 py-1.5 text-sm font-medium text-primary-foreground shadow-lg";
    document.body.append(label);
    dt.setDragImage(label, -12, -12);
    setTimeout(() => label.remove());
  }

  end() {
    this.items = null;
    this.over = null;
  }

  private ours(e: DragEvent) {
    return this.items !== null && (e.dataTransfer?.types.includes(rowDragType) ?? false);
  }

  /**
   * Attributes and handlers for an element that takes drops into folder
   * (null for the top); where tells it apart from other targets.
   */
  target(folder: number | null, where: string) {
    const over = (e: DragEvent) => {
      if (!this.items || !this.ours(e)) return;
      const ok = refusal(this.items, folder, this.parentOf) === null;
      // Only a target that cancels dragover takes the drop.
      if (ok) e.preventDefault();
      if (e.dataTransfer) e.dataTransfer.dropEffect = ok ? "move" : "none";
      this.over = { where, ok };
    };
    return {
      "data-drop": this.over?.where === where ? (this.over.ok ? "ok" : "no") : undefined,
      ondragenter: over,
      ondragover: over,
      ondragleave: (e: DragEvent) => {
        // Leaving for one of the target's own children isn't leaving.
        const to = e.relatedTarget;
        if (to instanceof Node && (e.currentTarget as Node).contains(to)) return;
        if (this.over?.where === where) this.over = null;
      },
      ondrop: (e: DragEvent) => {
        const items = this.items;
        if (!items || !this.ours(e)) return;
        e.preventDefault();
        this.end();
        if (refusal(items, folder, this.parentOf) === null) this.onMove({ ...split(items), target: folder });
      },
    };
  }
}
