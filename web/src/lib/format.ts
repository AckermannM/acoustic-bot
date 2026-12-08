/**
 * A moment as a date and a time of day, the one way the web UI writes
 * one: in the reader's locale and time zone unless told otherwise.
 */
export function formatWhen(at: string | Date, { locale, timeZone }: { locale?: string; timeZone?: string } = {}) {
  return new Date(at).toLocaleString(locale, { dateStyle: "medium", timeStyle: "short", timeZone });
}
