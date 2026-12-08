// Naming a new folder in place (naming.ts).
import { describe, expect, it } from "vitest";
import { freeName } from "./naming";

describe("freeName", () => {
  it("names a new folder New folder when nothing beside it has that name", () => {
    expect(freeName("New folder", [])).toBe("New folder");
    expect(freeName("New folder", ["Rock", "Jazz"])).toBe("New folder");
  });

  it("numbers it past the names taken beside it, ignoring case", () => {
    expect(freeName("New folder", ["new folder"])).toBe("New folder 2");
    expect(freeName("New folder", ["New folder", "New Folder 2", "New folder 4"])).toBe("New folder 3");
  });
});
