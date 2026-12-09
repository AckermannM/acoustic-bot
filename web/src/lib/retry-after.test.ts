import { describe, expect, it } from "vitest";
import { retryAfterSeconds, secondsLeft } from "./retry-after";

describe("retryAfterSeconds", () => {
  const now = Date.parse("2026-03-05T14:07:00Z");

  it("reads whole seconds", () => {
    expect(retryAfterSeconds("3", now)).toBe(3);
    expect(retryAfterSeconds(" 0 ", now)).toBe(0);
  });

  it("reads an HTTP date as the seconds until it, rounded up", () => {
    expect(retryAfterSeconds("Thu, 05 Mar 2026 14:07:05 GMT", now)).toBe(5);
    expect(retryAfterSeconds("Thu, 05 Mar 2026 14:07:05 GMT", now + 4500)).toBe(1);
    expect(retryAfterSeconds("Thu, 05 Mar 2026 14:06:00 GMT", now)).toBe(0);
  });

  it("gives null for a missing or unreadable header", () => {
    expect(retryAfterSeconds(null, now)).toBeNull();
    expect(retryAfterSeconds("", now)).toBeNull();
    expect(retryAfterSeconds("soon", now)).toBeNull();
    expect(retryAfterSeconds("-2", now)).toBeNull();
    expect(retryAfterSeconds("1.5", now)).toBeNull();
  });
});

describe("secondsLeft", () => {
  it("counts down whole seconds, rounded up, and stops at 0", () => {
    expect(secondsLeft(10_000, 7_000)).toBe(3);
    expect(secondsLeft(10_000, 7_001)).toBe(3);
    expect(secondsLeft(10_000, 9_999)).toBe(1);
    expect(secondsLeft(10_000, 10_000)).toBe(0);
    expect(secondsLeft(10_000, 12_000)).toBe(0);
  });
});
