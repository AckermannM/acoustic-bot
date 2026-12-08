import { describe, expect, it } from "vitest";
import { formatWhen } from "./format";

describe("formatWhen", () => {
  it("gives a date and a time of day, as the reader's locale writes them", () => {
    expect(formatWhen("2026-03-05T14:07:00Z", { locale: "en-US", timeZone: "UTC" })).toBe("Mar 5, 2026, 2:07 PM");
    expect(formatWhen("2026-03-05T14:07:00Z", { locale: "de-DE", timeZone: "Europe/Berlin" })).toBe(
      "05.03.2026, 15:07",
    );
  });
});
