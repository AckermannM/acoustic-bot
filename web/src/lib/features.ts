// What the Features card says under a Feature switch. Pure, so it is
// tested on its own.
import type { FeatureSwitch } from "./api";

/** The notes under a switch: which variable forces it, and why it can't work while on. */
export function featureNotes(f: Pick<FeatureSwitch, "on" | "forced" | "env" | "unusable">): string[] {
  const notes: string[] = [];
  if (f.forced) notes.push(`Set by ${f.env} on this Host.`);
  if (f.on && f.unusable) notes.push(`On, but ${f.unusable}.`);
  return notes;
}

/** The Feature switches whose features run yt-dlp, by key, with what each turns on. */
const ytdlpFeatures = [
  { key: "streaming", name: "streaming" },
  { key: "downloads", name: "downloading" },
];

/**
 * The note on the yt-dlp card while features that use yt-dlp are off, so it
 * can be set up first; null while none is. features says which switches are
 * on, by key; one not listed counts as on.
 */
export function ytdlpOffNote(features: Record<string, boolean>): string | null {
  const off = ytdlpFeatures.filter((f) => features[f.key] === false).map((f) => f.name);
  if (off.length === 0) return null;
  const what = off.join(" and ");
  const cap = what[0].toUpperCase() + what.slice(1);
  return off.length === 1
    ? `${cap} links is off in Features. yt-dlp can still be set up here for when it is back on.`
    : `${cap} links are off in Features. yt-dlp can still be set up here for when they are back on.`;
}
