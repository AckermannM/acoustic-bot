// Which pages a User may open (pages.ts).
import { describe, expect, it } from "vitest";
import { mayOpen, pageInfo, type Page } from "./pages";

type Signed = Parameters<typeof mayOpen>[1];

const session = (owner: boolean, permissions: string[] = []): Signed => ({
  user: { owner },
  permissions,
});

const may = (s: Signed, p: Page) => mayOpen(pageInfo(p), s);

describe("mayOpen", () => {
  it("opens pages that need nothing to everyone", () => {
    expect(may(session(false), "queue")).toBe(true);
  });

  it("opens pages that need a Permission to those who hold it", () => {
    expect(may(session(false), "users")).toBe(false);
    expect(may(session(false, ["users.manage"]), "users")).toBe(true);
  });

  it("opens Host settings to those who may edit them, for the Features card", () => {
    expect(may(session(false, ["users.manage"]), "settings")).toBe(false);
    expect(may(session(false, ["host.settings"]), "settings")).toBe(true);
  });

  it("opens the SinusBot import report to Owners only, whatever their Permissions", () => {
    const all = ["users.manage", "roles.manage", "library.view"];
    expect(may(session(false, all), "import")).toBe(false);
    expect(may(session(true, all), "import")).toBe(true);
  });
});
