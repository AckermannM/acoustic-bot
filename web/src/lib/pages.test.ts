// Which pages a User may open (pages.ts).
import { describe, expect, it } from "vitest";
import { mayOpen } from "./pages";
import type { Session } from "./api";

const session = (owner: boolean, permissions: string[] = []): Session => ({
  user: { id: 1, username: "alice", owner },
  permissions,
});

describe("mayOpen", () => {
  it("opens pages that need nothing to everyone", () => {
    expect(mayOpen(session(false), "queue")).toBe(true);
  });

  it("opens pages that need a Permission to those who hold it", () => {
    expect(mayOpen(session(false), "users")).toBe(false);
    expect(mayOpen(session(false, ["users.manage"]), "users")).toBe(true);
  });

  it("opens the SinusBot import report to Owners only, whatever their Permissions", () => {
    const all = ["users.manage", "roles.manage", "library.view"];
    expect(mayOpen(session(false, all), "import")).toBe(false);
    expect(mayOpen(session(true, all), "import")).toBe(true);
  });
});
