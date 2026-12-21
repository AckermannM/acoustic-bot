import { describe, expect, it, vi } from "vitest";
import { RowActivation } from "./row-activation.svelte";

/** An element that is a row, or a control inside one. */
const row = { closest: () => null, contains: () => true };
const button = { closest: (s: string) => (s.includes("button") ? button : null) };

function key(k: string, more: Record<string, unknown> = {}) {
  return { key: k, repeat: false, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, target: row, currentTarget: row, preventDefault: vi.fn(), ...more } as unknown as KeyboardEvent;
}

function dblclick(target: unknown = row, more: Record<string, unknown> = {}) {
  return { target, currentTarget: row, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, preventDefault: vi.fn(), ...more } as unknown as MouseEvent;
}

describe("RowActivation", () => {
  it("runs a row's action on Enter", () => {
    const played: number[] = [];
    const rows = new RowActivation({ count: () => 3, action: (i) => () => played.push(i) });
    rows.row(1).onkeydown(key("Enter"));
    expect(played).toEqual([1]);
  });

  it("doesn't repeat while Enter is held", () => {
    const played: number[] = [];
    const rows = new RowActivation({ count: () => 3, action: (i) => () => played.push(i) });
    rows.row(0).onkeydown(key("Enter", { repeat: true }));
    expect(played).toEqual([]);
  });

  it("leaves Enter on a control inside the row to that control", () => {
    const played: number[] = [];
    const rows = new RowActivation({ count: () => 3, action: (i) => () => played.push(i) });
    const e = key("Enter", { target: button });
    rows.row(0).onkeydown(e);
    expect(played).toEqual([]);
    expect(e.preventDefault).not.toHaveBeenCalled();
  });

  it("does nothing on Enter when the row has no action", () => {
    const rows = new RowActivation({ count: () => 3, action: () => null });
    const e = key("Enter");
    rows.row(0).onkeydown(e);
    expect(e.preventDefault).not.toHaveBeenCalled();
  });

  it("asks for the action when the row is chosen, not before", () => {
    let connected = false;
    const played: number[] = [];
    const rows = new RowActivation({ count: () => 3, action: (i) => (connected ? () => played.push(i) : null) });
    const handlers = rows.row(2);
    handlers.onkeydown(key("Enter"));
    connected = true;
    handlers.onkeydown(key("Enter"));
    expect(played).toEqual([2]);
  });

  it("runs a row's action on double-click", () => {
    const played: number[] = [];
    const rows = new RowActivation({ count: () => 3, action: (i) => () => played.push(i) });
    rows.row(2).ondblclick(dblclick());
    expect(played).toEqual([2]);
  });

  it("leaves a double-click with Alt, Ctrl, ⌘ or Shift held alone", () => {
    const played: number[] = [];
    const rows = new RowActivation({ count: () => 3, action: (i) => () => played.push(i) });
    for (const k of ["altKey", "ctrlKey", "metaKey", "shiftKey"]) {
      const e = dblclick(row, { [k]: true });
      rows.row(1).ondblclick(e);
      expect(e.preventDefault).not.toHaveBeenCalled();
    }
    expect(played).toEqual([]);
  });

  it("leaves a double-click on a control inside the row to that control", () => {
    const played: number[] = [];
    const rows = new RowActivation({ count: () => 3, action: (i) => () => played.push(i) });
    rows.row(2).ondblclick(dblclick(button));
    expect(played).toEqual([]);
  });

  it("runs the action of a row that is itself a link, in place of following it", () => {
    const played: number[] = [];
    const link: { closest: (s: string) => unknown; contains: () => boolean } = {
      closest: (s) => (s.includes("a") ? link : null),
      contains: () => true,
    };
    const rows = new RowActivation({ count: () => 3, action: (i) => () => played.push(i) });
    const e = key("Enter", { target: link, currentTarget: link });
    rows.row(1).onkeydown(e);
    rows.row(1).ondblclick({ target: link, currentTarget: link, preventDefault: vi.fn() } as unknown as MouseEvent);
    expect(played).toEqual([1, 1]);
    expect(e.preventDefault).toHaveBeenCalled();
  });

  describe("keyboard focus", () => {
    const tabbable = (rows: RowActivation, n: number) =>
      Array.from({ length: n }, (_, i) => rows.row(i).tabindex).indexOf(0);

    /** A row in a list of n whose focus() calls are recorded in focused. */
    function rowIn(focused: number[]) {
      const list = {
        querySelector: (s: string) => {
          const m = /data-row="(\d+)"/.exec(s);
          return m ? { focus: () => focused.push(Number(m[1])) } : null;
        },
      };
      return { closest: () => null, contains: () => true, parentElement: list };
    }

    it("lets Tab into the list on its first row only", () => {
      const rows = new RowActivation({ count: () => 3, action: () => null });
      expect([0, 1, 2].map((i) => rows.row(i).tabindex)).toEqual([0, -1, -1]);
    });

    it("moves with ↑/↓ and jumps with Home/End, staying inside the list", () => {
      const focused: number[] = [];
      const rows = new RowActivation({ count: () => 4, action: () => null });
      const press = (i: number, k: string) => {
        const el = rowIn(focused);
        const e = key(k, { target: el, currentTarget: el });
        rows.row(i).onkeydown(e);
        return e;
      };
      expect(press(0, "ArrowDown").preventDefault).toHaveBeenCalled();
      press(1, "ArrowUp");
      press(0, "ArrowUp");
      press(0, "End");
      press(3, "ArrowDown");
      press(3, "Home");
      expect(focused).toEqual([1, 0, 0, 3, 3, 0]);
      expect(tabbable(rows, 4)).toBe(0);
    });

    it("moves between rows that each sit in an item of a list", () => {
      const focused: number[] = [];
      const rows = new RowActivation({ count: () => 3, action: () => null });
      const list = {
        querySelector: (s: string) => {
          const m = /^:scope > \* > \[data-row="(\d+)"\]$/.exec(s);
          return m ? { focus: () => focused.push(Number(m[1])) } : null;
        },
      };
      const item = { querySelector: () => null, parentElement: list };
      const el = { closest: () => null, contains: () => true, parentElement: item };
      rows.row(0).onkeydown(key("ArrowDown", { target: el, currentTarget: el }));
      rows.row(1).onkeydown(key("End", { target: el, currentTarget: el }));
      expect(focused).toEqual([1, 2]);
    });

    it("keeps the row last focused as the one Tab comes back to", () => {
      const rows = new RowActivation({ count: () => 3, action: () => null });
      rows.row(2).onfocus();
      expect(tabbable(rows, 3)).toBe(2);
    });

    it("falls back to the first row when the focused one is gone", () => {
      let n = 3;
      const rows = new RowActivation({ count: () => n, action: () => null });
      rows.row(2).onfocus();
      n = 2;
      expect(tabbable(rows, 2)).toBe(0);
    });

    it("leaves arrows with Alt or Ctrl, and arrows on a control, alone", () => {
      const focused: number[] = [];
      const rows = new RowActivation({ count: () => 3, action: () => null });
      const el = rowIn(focused);
      rows.row(0).onkeydown(key("ArrowDown", { target: el, currentTarget: el, altKey: true }));
      rows.row(0).onkeydown(key("ArrowDown", { target: el, currentTarget: el, ctrlKey: true }));
      rows.row(0).onkeydown(key("ArrowDown", { target: button, currentTarget: el }));
      expect(focused).toEqual([]);
    });
  });
});
