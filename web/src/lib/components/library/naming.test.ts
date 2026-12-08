// Naming a new folder in place (naming.ts).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { freeName } from "./naming.ts";

describe("freeName", () => {
  it("names a new folder New folder when nothing beside it has that name", () => {
    assert.equal(freeName("New folder", []), "New folder");
    assert.equal(freeName("New folder", ["Rock", "Jazz"]), "New folder");
  });

  it("numbers it past the names taken beside it, ignoring case", () => {
    assert.equal(freeName("New folder", ["new folder"]), "New folder 2");
    assert.equal(freeName("New folder", ["New folder", "New Folder 2", "New folder 4"]), "New folder 3");
  });
});
