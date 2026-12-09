/**
 * The seconds a Retry-After header asks to wait, from now, rounded up:
 * it gives either whole seconds or an HTTP date. null if it is missing or
 * neither; 0 if the moment has passed.
 */
export function retryAfterSeconds(value: string | null, now = Date.now()): number | null {
  if (value === null) return null;
  const v = value.trim();
  if (/^\d+$/.test(v)) return Number(v);
  if (!/[a-z]/i.test(v)) return null;
  const at = Date.parse(v);
  if (Number.isNaN(at)) return null;
  return secondsLeft(at, now);
}

/** The whole seconds left until the moment until, rounded up; 0 once it has passed. */
export function secondsLeft(until: number, now = Date.now()): number {
  return Math.max(0, Math.ceil((until - now) / 1000));
}
