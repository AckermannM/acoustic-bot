// A clock whose time moves only when a sleep asks it to (auto) or the test
// advances it (manual), so that waits of seconds take none.
import type { Clock } from "../src/clock";

type Sleeper = { until: number; wake: () => void };

export class FakeClock implements Clock {
  private time = 1_000_000;
  private sleepers: Sleeper[] = [];
  /** Every sleep asked for, in ms, oldest first. */
  readonly slept: number[] = [];

  /**
   * auto: each sleep jumps the time forward and ends on the next turn of the
   * event loop. manual: sleeps end only when advance() passes them.
   */
  constructor(private readonly auto = true) {}

  now() {
    return this.time;
  }

  sleep(ms: number, signal?: AbortSignal): Promise<void> {
    this.slept.push(ms);
    return new Promise((resolve) => {
      if (signal?.aborted) return resolve();
      signal?.addEventListener("abort", () => resolve(), { once: true });
      if (this.auto) {
        setImmediate(() => {
          this.time += ms;
          resolve();
        });
        return;
      }
      this.sleepers.push({ until: this.time + ms, wake: resolve });
    });
  }

  /** Moves the time on by ms, ending the sleeps it passes. */
  async advance(ms: number) {
    this.time += ms;
    const due = this.sleepers.filter((s) => s.until <= this.time);
    this.sleepers = this.sleepers.filter((s) => s.until > this.time);
    for (const s of due) s.wake();
    await new Promise((r) => setImmediate(r));
  }
}
