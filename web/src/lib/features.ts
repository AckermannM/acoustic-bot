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

