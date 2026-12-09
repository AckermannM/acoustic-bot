// Which pages a User may open (pages.ts).
import { describe, expect, it } from "vitest";
import { mayOpen, pageInfo, profilePages, type Page } from "./pages";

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

  it("opens no page of a feature switched off, Owners included", () => {
    const owner = session(true, ["egress.pair"]);
    const egress = (on: boolean) => ({ egress: { on, name: "Egresses", reason: "", forced: false } });
    expect(mayOpen(pageInfo("egresses"), owner, egress(true))).toBe(true);
    expect(mayOpen(pageInfo("egresses"), owner, egress(false))).toBe(false);
    expect(mayOpen(pageInfo("egresses"), session(false), egress(true))).toBe(false);
  });

  it("opens the Sounds to those who may play a Sound on the Host or any Instance, or manage them", () => {
    const sounds = pageInfo("sounds");
    expect(mayOpen(sounds, session(false))).toBe(false);
    expect(mayOpen(sounds, session(false, ["library.view"]), {}, ["playback.control"])).toBe(false);
    expect(mayOpen(sounds, session(false, ["sounds.play"]))).toBe(true);
    expect(mayOpen(sounds, session(false, ["sounds.manage"]))).toBe(true);
    expect(mayOpen(sounds, session(false), {}, ["sounds.play"])).toBe(true);
  });

  it("counts Permissions held on an Instance only for pages that say so", () => {
    expect(mayOpen(pageInfo("users"), session(false), {}, ["users.manage"])).toBe(false);
  });

  it("hides the Sounds while the soundboard is off", () => {
    const off = { soundboard: { on: false, name: "the soundboard", reason: "", forced: false } };
    expect(mayOpen(pageInfo("sounds"), session(true), off)).toBe(false);
  });

  it("opens the pair page as My apps, outside the User's menu", () => {
    expect(may(session(false), "pair")).toBe(false);
    expect(may(session(false, ["companion.authorise"]), "pair")).toBe(true);
    expect(profilePages.map((p) => p.page)).not.toContain("pair");
  });

  it("opens My apps to those who may authorise their own, while Companion Apps are on", () => {
    expect(may(session(false), "apps")).toBe(false);
    expect(may(session(false, ["companion.authorise"]), "apps")).toBe(true);
    const off = { "companion-apps": { on: false, name: "Companion Apps", reason: "", forced: false } };
    expect(mayOpen(pageInfo("apps"), session(true), off)).toBe(false);
  });

  it("opens the SinusBot import report to Owners only, whatever their Permissions", () => {
    const all = ["users.manage", "roles.manage", "library.view"];
    expect(may(session(false, all), "import")).toBe(false);
    expect(may(session(true, all), "import")).toBe(true);
  });
});
