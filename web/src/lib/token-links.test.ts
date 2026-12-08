// The links the Host sends with a token in them (token-links.ts).
import { describe, expect, it } from "vitest";
import { tokenLink, tokenUrl } from "./token-links";

describe("tokenLink", () => {
  it("reads an invite, a password reset and an email confirmation", () => {
    expect(tokenLink("/invite", "#abc_-1")).toStrictEqual({ kind: "invite", token: "abc_-1" });
    expect(tokenLink("/reset-password", "#xyz")).toStrictEqual({ kind: "reset", token: "xyz" });
    expect(tokenLink("/confirm-email/", "#t")).toStrictEqual({ kind: "confirmEmail", token: "t" });
  });

  it("is null for other pages and for a link without its token", () => {
    expect(tokenLink("/library", "#abc")).toBeNull();
    expect(tokenLink("/invite", "")).toBeNull();
    expect(tokenLink("/invite", "#")).toBeNull();
    expect(tokenLink("/invite/more", "#abc")).toBeNull();
  });
});

describe("tokenUrl", () => {
  it("builds the link the Host would send, the token in the fragment", () => {
    expect(tokenUrl("https://music.example.org", "invite", "abc")).toBe("https://music.example.org/invite#abc");
    expect(tokenUrl("http://localhost:8080", "reset", "xyz")).toBe("http://localhost:8080/reset-password#xyz");
  });

  it("round-trips through tokenLink", () => {
    const u = new URL(tokenUrl("https://music.example.org", "confirmEmail", "t0k"));
    expect(tokenLink(u.pathname, u.hash)).toStrictEqual({ kind: "confirmEmail", token: "t0k" });
  });
});
