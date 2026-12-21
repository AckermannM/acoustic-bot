// Row activation, the behaviour a list's rows share when choosing a row
// does something (plays it, opens it): the Library's Track table has its
// own, richer copy with selecting, naming and dragging.
//
// - Keyboard: one row at a time is in the Tab order (the first, or the one
//   last focused), so Tab enters the list on it and leaves the list on the
//   next Tab. ↑/↓ move to the row above or below, Home/End to the first and
//   last row. Keys with Alt, Ctrl, ⌘ or Shift are left alone.
// - Enter or a double-click runs the row's action. A held Enter doesn't
//   repeat it. Double-clicks with Alt, Ctrl, ⌘ or Shift held are left
//   alone too: on a link row, Ctrl/⌘-clicks open it in a new tab.
// - Enter, arrows and double-clicks that land on a button, link or form
//   field inside the row are left to that control. The row element itself
//   may be a link: Enter then runs its action in place of following it,
//   and follows it as usual while the row has no action.
// - A row has no action while it can't do anything (it's off, or the User
//   lacks the Permission): then Enter and double-click do nothing, and
//   Enter keeps its usual meaning.
//
// A list makes one RowActivation and spreads row(i) onto each row element.
// The rows must be siblings under one parent, or each sit alone in sibling
// items under one parent (a <ul>'s <li>s, so links stay a list):
//
//   const rows = new RowActivation({
//     count: () => stations.length,
//     action: (i) => (connected && onPlay ? () => onPlay(stations[i]) : null),
//   });
//   {#each stations as s, i (s.id)}<tr {...rows.row(i)}>…</tr>{/each}

/** What inside a row keeps its own Enter, arrows and double-clicks. */
const controls = "button, a, input, select, textarea";

/** Whether e landed on a control inside the row: the row itself may be a link. */
function onControl(e: Event) {
  const control = (e.target as Element | null)?.closest(controls);
  const row = e.currentTarget as Element;
  return control != null && control !== row && row.contains(control);
}

const modified = (e: KeyboardEvent | MouseEvent) => e.altKey || e.ctrlKey || e.metaKey || e.shiftKey;

export class RowActivation {
  #count: () => number;
  #action: (i: number) => (() => void) | null | undefined;
  /** The row last focused. */
  #active = $state(0);

  /**
   * count says how many rows the list has; action(i) what choosing row i
   * does right now, or null when it does nothing. It is asked each time a
   * row is chosen.
   */
  constructor(opts: { count: () => number; action: (i: number) => (() => void) | null | undefined }) {
    this.#count = opts.count;
    this.#action = opts.action;
  }

  /** The row in the Tab order: the one last focused while it exists. */
  get #tabbable() {
    return this.#active < this.#count() ? this.#active : 0;
  }

  /** The attributes and handlers for row i's element. */
  row(i: number) {
    return {
      "data-row": i,
      tabindex: i === this.#tabbable ? 0 : -1,
      onfocus: () => {
        this.#active = i;
      },
      onkeydown: (e: KeyboardEvent) => {
        if (onControl(e) || modified(e)) return;
        const last = this.#count() - 1;
        const moves: Record<string, number> = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: last };
        if (e.key in moves) {
          e.preventDefault();
          this.#focus(e.currentTarget as Element, Math.max(0, Math.min(last, moves[e.key])));
        } else if (e.key === "Enter" && !e.repeat) {
          this.#activate(e, i);
        }
      },
      ondblclick: (e: MouseEvent) => {
        if (!onControl(e) && !modified(e)) this.#activate(e, i);
      },
    };
  }

  #focus(from: Element, i: number) {
    this.#active = i;
    const row = `[data-row="${i}"]`;
    const parent = from.parentElement;
    (
      parent?.querySelector<HTMLElement>(`:scope > ${row}`) ??
      parent?.parentElement?.querySelector<HTMLElement>(`:scope > * > ${row}`)
    )?.focus();
  }

  #activate(e: Event, i: number) {
    const run = this.#action(i);
    if (!run) return;
    e.preventDefault();
    run();
  }
}
